package window

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-gui-org/go-webview/internal/script"
	"github.com/go-gui-org/go-webview/internal/wire"
)

// fakeEngine records what the helper asks of the web engine. Dispatch runs
// at once, as if the UI thread were idle.
type fakeEngine struct {
	mu         sync.Mutex
	evals      []string
	navigated  []string
	raised     int
	terminated int
}

func (e *fakeEngine) Dispatch(f func()) { f() }
func (e *fakeEngine) Eval(js string) {
	e.mu.Lock()
	e.evals = append(e.evals, js)
	e.mu.Unlock()
}
func (e *fakeEngine) Navigate(url string) {
	e.mu.Lock()
	e.navigated = append(e.navigated, url)
	e.mu.Unlock()
}
func (e *fakeEngine) Raise() { e.mu.Lock(); e.raised++; e.mu.Unlock() }
func (e *fakeEngine) Terminate() {
	e.mu.Lock()
	e.terminated++
	e.mu.Unlock()
}

// engineState is a copy of what a fakeEngine recorded.
type engineState struct {
	evals      []string
	navigated  []string
	raised     int
	terminated int
}

func (e *fakeEngine) snapshot() engineState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return engineState{
		evals:      append([]string(nil), e.evals...),
		navigated:  append([]string(nil), e.navigated...),
		raised:     e.raised,
		terminated: e.terminated,
	}
}

// childRig is a child with its pipe to the app.
type childRig struct {
	c       *child
	eng     *fakeEngine
	fromApp *io.PipeWriter // the app's end: write messages for the child
	toApp   chan wire.Msg  // the child's messages, read as they come
	appOut  *wire.Writer
	exited  chan int
}

func newChildRig(t *testing.T, cfg wire.Config) *childRig {
	toAppR, toAppW := io.Pipe()
	fromAppR, fromAppW := io.Pipe()
	r := &childRig{
		eng:     &fakeEngine{},
		fromApp: fromAppW,
		toApp:   make(chan wire.Msg, 64),
		appOut:  wire.NewWriter(fromAppW),
		exited:  make(chan int, 1),
	}
	r.c = newChild(wire.NewWriter(toAppW), cfg)
	r.c.eng = r.eng
	r.c.exit = func(code int) { r.exited <- code }
	r.c.exitAfter = 10 * time.Millisecond
	go r.c.readParent(wire.NewReader(fromAppR))
	// Read at once, as the app does, so the child never blocks on a send.
	go func() {
		in := wire.NewReader(toAppR)
		for {
			m, err := in.Next()
			if err != nil {
				close(r.toApp)
				return
			}
			r.toApp <- m
		}
	}()
	t.Cleanup(func() {
		_ = fromAppW.Close()
		_ = toAppR.Close()
	})
	return r
}

func (r *childRig) next(t *testing.T) wire.Msg {
	t.Helper()
	select {
	case m, ok := <-r.toApp:
		if !ok {
			t.Fatal("the child's pipe closed")
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message from the child")
	}
	return wire.Msg{}
}

func (r *childRig) send(t *testing.T, m wire.Msg) {
	t.Helper()
	if err := r.appOut.Send(m); err != nil {
		t.Fatal(err)
	}
}

// waitEvals waits until the engine has evaluated n scripts.
func (r *childRig) waitEvals(t *testing.T, n int) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := r.eng.snapshot()
		if len(s.evals) >= n {
			return s.evals
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %d scripts, want %d: %q", len(s.evals), n, s.evals)
		}
		time.Sleep(time.Millisecond)
	}
}

var appCfg = wire.Config{URL: "app://local/", Bridge: true}

// post hands the child a message as the page script sends it: carrying the
// window's token.
func (r *childRig) post(msg string) {
	r.c.fromPage(strings.Replace(msg, "{", `{"key":"`+r.c.key+`",`, 1))
}

func TestChildRequest(t *testing.T) {
	r := newChildRig(t, appCfg)
	type res struct {
		status int
		mime   string
		body   string
	}
	got := make(chan res, 1)
	go func() {
		s, m, b := r.c.request("app://local/index.html")
		got <- res{s, m, string(b)}
	}()
	m := r.next(t)
	if m.Op != wire.OpRequest || m.URL != "app://local/index.html" {
		t.Fatalf("got %+v", m)
	}
	r.send(t, wire.Msg{Op: wire.OpResponse, ID: m.ID, Status: 200, MIME: "text/html", Body: []byte("<p>hi")})
	if g := <-got; g != (res{200, "text/html", "<p>hi"}) {
		t.Fatalf("got %+v", g)
	}
}

func TestChildRequestFailsWhenAppGone(t *testing.T) {
	r := newChildRig(t, appCfg)
	got := make(chan int, 1)
	go func() {
		s, _, _ := r.c.request("app://local/")
		got <- s
	}()
	r.next(t) // the request reached the app, which then dies
	_ = r.fromApp.Close()
	if s := <-got; s != http.StatusBadGateway {
		t.Fatalf("status %d, want 502", s)
	}
	if s, _, _ := r.c.request("app://local/"); s != http.StatusBadGateway {
		t.Fatalf("request after the app is gone: %d", s)
	}
	if code := <-r.exited; code != 2 {
		t.Fatalf("exit code %d", code)
	}
	if r.eng.snapshot().terminated == 0 {
		t.Fatal("window not closed when the app went away")
	}
}

func TestChildForwardsCalls(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"call","id":"x-1","name":"greet","data":{"name":"Ada"}}`)
	m := r.next(t)
	if m.Op != wire.OpCall || m.ID != "x-1" || m.Name != "greet" || string(m.Data) != `{"name":"Ada"}` {
		t.Fatalf("got %+v", m)
	}
	r.send(t, wire.Msg{Op: wire.OpReply, ID: "x-1", Data: json.RawMessage(`"hi"`)})
	if got := r.waitEvals(t, 1)[0]; got != script.Settle("x-1", json.RawMessage(`"hi"`), "") {
		t.Fatalf("settle script %s", got)
	}
}

func TestChildEvalResult(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"evalResult","id":"e1","data":[1,2]}`)
	if m := r.next(t); m.Op != wire.OpEvalResult || m.ID != "e1" || string(m.Data) != "[1,2]" || m.Err != "" {
		t.Fatalf("got %+v", m)
	}
	r.post(`{"op":"evalResult","id":"e2","err":""}`)
	if m := r.next(t); m.Err != "error" || m.Data != nil {
		t.Fatalf("an empty error text must still be an error: %+v", m)
	}
}

func TestChildRefusesPostsOffApp(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.c.urlChanged("https://example.com/")
	r.post(`{"op":"call","id":"x-1","name":"greet"}`)
	r.c.urlChanged("app://local/again")
	r.post(`{"op":"call","id":"x-2","name":"greet"}`)
	if m := r.next(t); m.ID != "x-2" {
		t.Fatalf("got %+v: the call from the remote page went through", m)
	}
}

func TestChildHoldsScriptsUntilReady(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "a", Data: json.RawMessage("1")})
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "x"})
	r.send(t, wire.Msg{Op: wire.OpRaise})
	deadline := time.Now().Add(5 * time.Second)
	for r.eng.snapshot().raised == 0 {
		if time.Now().After(deadline) {
			t.Fatal("raise not handled")
		}
		time.Sleep(time.Millisecond)
	}
	if n := len(r.eng.snapshot().evals); n != 0 {
		t.Fatalf("%d scripts ran before the page was ready", n)
	}
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "b", Data: json.RawMessage("2")})
	got := r.waitEvals(t, 3)
	want := []string{
		script.Emit("a", json.RawMessage("1")),
		script.Eval("e1", "x", "d1"),
		script.Emit("b", json.RawMessage("2")),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("order:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestChildWithoutBridge(t *testing.T) {
	r := newChildRig(t, wire.Config{URL: "https://example.com/"})
	r.post(`{"op":"ready"}`)
	r.post(`{"op":"call","id":"x","name":"y"}`)
	r.send(t, wire.Msg{Op: wire.OpEval, JS: "document.title = 'x'"})
	if got := r.waitEvals(t, 1); got[0] != "document.title = 'x'" {
		t.Fatalf("got %q", got)
	}
	r.send(t, wire.Msg{Op: wire.OpClose})
	_ = r.fromApp.Close()
	<-r.exited
	// Nothing was forwarded.
	select {
	case m := <-r.toApp:
		t.Fatalf("a page without the bridge reached the app: %+v", m)
	default:
	}
}

func TestChildNavigateAndClose(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/two"})
	r.send(t, wire.Msg{Op: wire.OpClose})
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := r.eng.snapshot()
		if s.terminated > 0 && len(s.navigated) == 1 {
			if s.navigated[0] != "app://local/two" {
				t.Fatalf("navigated to %q", s.navigated[0])
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %+v", s)
		}
		time.Sleep(time.Millisecond)
	}
}

// A remote page or iframe can call the native post function, but never
// gets the page script and its token.
func TestChildDropsPostsWithoutToken(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.c.fromPage(`{"op":"call","id":"x-1","name":"greet"}`)
	r.c.fromPage(`{"op":"call","id":"x-2","name":"greet","key":"guess"}`)
	r.c.fromPage(`{"op":"call","id":"x-3","name":"greet","key":""}`)
	r.post(`{"op":"call","id":"x-4","name":"greet"}`)
	if m := r.next(t); m.ID != "x-4" {
		t.Fatalf("got %+v: a call without the token went through", m)
	}
	if other := newChild(nil, appCfg); other.key == r.c.key || len(r.c.key) < 20 {
		t.Fatalf("keys %q and %q: each window needs its own long token", r.c.key, other.key)
	}
}

// In a window with the bridge, an Eval without a result runs only on an
// app:// page; in a window without it, as given.
func TestChildGuardsPlainEval(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready"}`)
	r.send(t, wire.Msg{Op: wire.OpEval, JS: "document.title"})
	if got := r.waitEvals(t, 1)[0]; got != script.Guard("document.title") {
		t.Fatalf("got %s", got)
	}
}
