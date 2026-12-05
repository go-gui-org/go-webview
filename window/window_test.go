package window

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-gui-org/go-gui/gui"
	webview "github.com/go-gui-org/go-webview"
	"github.com/go-gui-org/go-webview/internal/wire"
)

// fakeHelper plays the helper process over in-memory pipes.
type fakeHelper struct {
	t       *testing.T
	in      chan wire.Msg // what the app sends; closed at stdin EOF
	out     *wire.Writer  // what the helper sends
	outPipe *io.PipeWriter
	killed  chan struct{}
	exit    chan error // the helper's exit status, sent by the test
}

func newFake(t *testing.T) (*fakeHelper, func() (*proc, error)) {
	appToHelperR, appToHelperW := io.Pipe()
	helperToAppR, helperToAppW := io.Pipe()
	f := &fakeHelper{
		t:       t,
		in:      make(chan wire.Msg, 64),
		out:     wire.NewWriter(helperToAppW),
		outPipe: helperToAppW,
		killed:  make(chan struct{}),
		exit:    make(chan error, 1),
	}
	// Read at once, as a helper does: io.Pipe has no buffer, and the app
	// writes before the test reads.
	go func() {
		in := wire.NewReader(appToHelperR)
		for {
			m, err := in.Next()
			if err != nil {
				close(f.in)
				return
			}
			f.in <- m
		}
	}()
	var killOnce sync.Once
	start := func() (*proc, error) {
		return &proc{
			stdin:  appToHelperW,
			stdout: helperToAppR,
			wait:   func() error { return <-f.exit },
			kill: func() {
				killOnce.Do(func() { close(f.killed) })
			},
		}, nil
	}
	t.Cleanup(func() {
		_ = appToHelperR.Close()
		_ = helperToAppW.Close()
	})
	return f, start
}

// next returns the next message from the app, failing on a timeout.
func (f *fakeHelper) next() wire.Msg {
	f.t.Helper()
	select {
	case m, ok := <-f.in:
		if !ok {
			f.t.Fatal("the app closed the helper's stdin")
		}
		return m
	case <-time.After(5 * time.Second):
		f.t.Fatal("no message from the app")
	}
	return wire.Msg{}
}

func (f *fakeHelper) send(m wire.Msg) {
	f.t.Helper()
	if err := f.out.Send(m); err != nil {
		f.t.Fatalf("send %s: %v", m.Op, err)
	}
}

// exitWith ends the fake helper: stdout closes, then wait returns err.
func (f *fakeHelper) exitWith(err error) {
	f.exit <- err
	_ = f.outPipe.Close()
}

// frames runs go-gui frames until cond holds: queued commands run on the
// frame, as on a real main thread.
func frames(t *testing.T, w *gui.Window, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met")
		}
		w.FrameFn()
		time.Sleep(time.Millisecond)
	}
}

func newGUIWindow() *gui.Window {
	return gui.NewWindow(gui.WindowCfg{Width: 200, Height: 100})
}

func openFake(t *testing.T, cfg Cfg) (*Window, *fakeHelper, *gui.Window) {
	t.Helper()
	f, start := newFake(t)
	gw := newGUIWindow()
	ww, err := open(gw, context.Background(), cfg, start)
	if err != nil {
		t.Fatal(err)
	}
	if m := f.next(); m.Op != wire.OpInit {
		t.Fatalf("first message %q, want init", m.Op)
	}
	return ww, f, gw
}

func TestOpenSendsInit(t *testing.T) {
	cases := []struct {
		name string
		cfg  Cfg
		want wire.Config
	}{
		{"defaults", Cfg{}, wire.Config{URL: DefaultURL, Width: 800, Height: 600, Bridge: true}},
		{"app page", Cfg{URL: "app://local/docs/", Title: "Docs", Width: 300, Height: 200, Debug: true},
			wire.Config{URL: "app://local/docs/", Title: "Docs", Width: 300, Height: 200, Bridge: true, Debug: true}},
		{"remote page", Cfg{URL: "https://example.com/", MacAccessory: true},
			wire.Config{URL: "https://example.com/", Width: 800, Height: 600, Accessory: true}},
		{"placed", Cfg{Position: gui.Some(image.Pt(-40, 120))},
			wire.Config{URL: DefaultURL, Width: 800, Height: 600, Bridge: true, Position: &wire.Point{X: -40, Y: 120}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, start := newFake(t)
			if _, err := open(newGUIWindow(), context.Background(), c.cfg, start); err != nil {
				t.Fatal(err)
			}
			m := f.next()
			if m.Op != wire.OpInit || m.Config == nil || !reflect.DeepEqual(*m.Config, c.want) {
				t.Fatalf("got %+v %+v, want init %+v", m, m.Config, c.want)
			}
		})
	}
}

func TestServeRequests(t *testing.T) {
	files := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><p>hi</p>")},
		"app.js":     {Data: []byte("console.log(1)")},
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(files)))
	mux.HandleFunc("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	_, f, _ := openFake(t, Cfg{Handler: mux})

	cases := []struct {
		url, mime string
		status    int
		body      string
	}{
		{"app://local/", "text/html", 200, "<!doctype html><p>hi</p>"},
		// The type for .js comes from the system's table, which differs
		// between machines (application/ or text/javascript).
		{"app://local/app.js", "javascript", 200, "console.log(1)"},
		{"app://local/missing.css", "text/plain", 404, "404 page not found\n"},
		{"app://local/boom", "", 500, ""},
	}
	for i, c := range cases {
		id := string(rune('a' + i))
		f.send(wire.Msg{Op: wire.OpRequest, ID: id, URL: c.url})
		m := f.next()
		mimeOK := strings.Contains(m.MIME, c.mime) && (c.mime == "") == (m.MIME == "")
		if m.Op != wire.OpResponse || m.ID != id || m.Status != c.status || !mimeOK || string(m.Body) != c.body {
			t.Errorf("%s: got %s %s %d %q %q", c.url, m.Op, m.ID, m.Status, m.MIME, m.Body)
		}
	}
}

func TestServeWithoutHandler(t *testing.T) {
	_, f, _ := openFake(t, Cfg{})
	f.send(wire.Msg{Op: wire.OpRequest, ID: "r1", URL: "app://local/"})
	if m := f.next(); m.Status != http.StatusNotFound {
		t.Fatalf("status %d, want 404", m.Status)
	}
}

func TestCallsRunOnMainThread(t *testing.T) {
	var b webview.Bridge
	ran := false
	b.Handle("greet", func(args json.RawMessage) (any, error) {
		ran = true
		var name string
		_ = json.Unmarshal(args, &name)
		return map[string]string{"hello": name}, nil
	})
	b.Handle("fail", func(json.RawMessage) (any, error) { return nil, errors.New("no disk") })
	b.Handle("bad", func(json.RawMessage) (any, error) { return func() {}, nil })
	_, f, gw := openFake(t, Cfg{Bridge: &b})

	f.send(wire.Msg{Op: wire.OpCall, ID: "p-1", Name: "greet", Data: json.RawMessage(`"Ada"`)})
	time.Sleep(20 * time.Millisecond)
	if ran {
		t.Fatal("handler ran before a frame: not on the main thread")
	}
	gw.FrameFn()
	if m := f.next(); m.Op != wire.OpReply || m.ID != "p-1" || m.Err != "" || string(m.Data) != `{"hello":"Ada"}` {
		t.Fatalf("got %+v", m)
	}

	for _, c := range []struct{ name, err string }{
		{"fail", "no disk"},
		{"bad", "result is not JSON"},
		{"missing", `no handler for "missing"`},
	} {
		f.send(wire.Msg{Op: wire.OpCall, ID: c.name, Name: c.name})
		var m wire.Msg
		done := make(chan struct{})
		go func() { m = f.next(); close(done) }()
		frames(t, gw, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		if m.Op != wire.OpReply || m.ID != c.name || !strings.Contains(m.Err, c.err) || m.Data != nil {
			t.Errorf("%s: got %+v", c.name, m)
		}
	}
}

func TestAsyncCallRepliesFromGoroutine(t *testing.T) {
	var b webview.Bridge
	b.HandleAsync("slow", func(_ json.RawMessage, reply func(any, error)) {
		go reply(7, nil)
	})
	_, f, gw := openFake(t, Cfg{Bridge: &b})
	f.send(wire.Msg{Op: wire.OpCall, ID: "p-1", Name: "slow"})
	got := make(chan wire.Msg, 1)
	go func() { got <- f.next() }()
	var m wire.Msg
	frames(t, gw, func() bool {
		select {
		case m = <-got:
			return true
		default:
			return false
		}
	})
	if m.Op != wire.OpReply || string(m.Data) != "7" {
		t.Fatalf("got %+v", m)
	}
}

func TestEmit(t *testing.T) {
	ww, f, _ := openFake(t, Cfg{})
	if err := ww.Emit("progress", map[string]int{"done": 3}); err != nil {
		t.Fatal(err)
	}
	if m := f.next(); m.Op != wire.OpEmit || m.Name != "progress" || string(m.Data) != `{"done":3}` {
		t.Fatalf("got %+v", m)
	}
	if err := ww.Emit("", 1); err == nil {
		t.Fatal("empty name accepted")
	}
	if err := ww.Emit("x", func() {}); err == nil {
		t.Fatal("value that is not JSON accepted")
	}
}

func TestEval(t *testing.T) {
	ww, f, gw := openFake(t, Cfg{})
	var got json.RawMessage
	var gotErr error
	calls := 0
	ww.Eval("document.title", func(r json.RawMessage, err error) {
		got, gotErr = r, err
		calls++
	})
	m := f.next()
	if m.Op != wire.OpEval || m.ID == "" || m.JS != "document.title" {
		t.Fatalf("got %+v", m)
	}
	f.send(wire.Msg{Op: wire.OpEvalResult, ID: m.ID, Data: json.RawMessage(`"Docs"`)})
	frames(t, gw, func() bool { return calls == 1 })
	if string(got) != `"Docs"` || gotErr != nil {
		t.Fatalf("got %s, %v", got, gotErr)
	}

	ww.Eval("throw 1", func(_ json.RawMessage, err error) { gotErr = err; calls++ })
	m = f.next()
	f.send(wire.Msg{Op: wire.OpEvalResult, ID: m.ID, Err: "1"})
	frames(t, gw, func() bool { return calls == 2 })
	if gotErr == nil || gotErr.Error() != "1" {
		t.Fatalf("err = %v", gotErr)
	}

	ww.Eval("fire()", nil)
	if m = f.next(); m.Op != wire.OpEval || m.ID != "" {
		t.Fatalf("eval without a callback wants no result: %+v", m)
	}
}

func TestEvalWithoutBridge(t *testing.T) {
	ww, f, gw := openFake(t, Cfg{URL: "https://example.com/"})
	var gotErr error
	ww.Eval("document.title", func(_ json.RawMessage, err error) { gotErr = err })
	if m := f.next(); m.Op != wire.OpEval || m.ID != "" {
		t.Fatalf("got %+v; the script should still run, without an ID", m)
	}
	frames(t, gw, func() bool { return gotErr != nil })
	if !errors.Is(gotErr, webview.ErrNoBridge) {
		t.Fatalf("err = %v", gotErr)
	}
}

func TestCloseEndsWindow(t *testing.T) {
	var closeErr error
	closed := 0
	ww, f, gw := openFake(t, Cfg{OnClose: func(_ *gui.Window, err error) {
		closeErr = err
		closed++
	}})
	var evalErr error
	ww.Eval("pending()", func(_ json.RawMessage, err error) { evalErr = err })
	f.next()

	ww.Close()
	ww.Close() // twice is fine
	if m := f.next(); m.Op != wire.OpClose {
		t.Fatalf("got %q, want close", m.Op)
	}
	select {
	case m, ok := <-f.in:
		if ok {
			t.Fatalf("got %q after close, want stdin EOF", m.Op)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stdin not closed")
	}
	f.exitWith(errors.New("signal: killed")) // ignored: the app asked to close
	frames(t, gw, func() bool { return closed == 1 })
	if closeErr != nil {
		t.Fatalf("OnClose err = %v, want nil after Close", closeErr)
	}
	if !errors.Is(evalErr, webview.ErrClosed) {
		t.Fatalf("pending eval got %v, want ErrClosed", evalErr)
	}
	if err := ww.Emit("x", 1); !errors.Is(err, webview.ErrClosed) {
		t.Fatalf("Emit after close: %v", err)
	}
}

func TestUserClosesWindow(t *testing.T) {
	var closeErr = errors.New("not called")
	_, f, gw := openFake(t, Cfg{OnClose: func(_ *gui.Window, err error) { closeErr = err }})
	f.send(wire.Msg{Op: wire.OpClosed})
	f.exitWith(nil)
	frames(t, gw, func() bool { return closeErr == nil })
}

func TestHelperFailures(t *testing.T) {
	cases := []struct {
		name string
		run  func(f *fakeHelper)
		want string
	}{
		{"engine missing", func(f *fakeHelper) {
			f.send(wire.Msg{Op: wire.OpError, Err: "webkit2gtk not found"})
			f.exitWith(errors.New("exit status 1"))
		}, "webkit2gtk not found"},
		{"crash", func(f *fakeHelper) {
			f.exitWith(errors.New("signal: segmentation fault"))
		}, "helper exited: signal: segmentation fault"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var closeErr error
			_, f, gw := openFake(t, Cfg{OnClose: func(_ *gui.Window, err error) { closeErr = err }})
			c.run(f)
			frames(t, gw, func() bool { return closeErr != nil })
			if !strings.Contains(closeErr.Error(), c.want) {
				t.Fatalf("err = %v, want %q", closeErr, c.want)
			}
		})
	}
}

func TestContextCancelCloses(t *testing.T) {
	f, start := newFake(t)
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := open(newGUIWindow(), ctx, Cfg{}, start); err != nil {
		t.Fatal(err)
	}
	f.next() // init
	cancel()
	if m := f.next(); m.Op != wire.OpClose {
		t.Fatalf("got %q, want close when the go-gui window goes", m.Op)
	}
}

func TestStartFailure(t *testing.T) {
	want := errors.New("no such file")
	_, err := open(newGUIWindow(), context.Background(), Cfg{}, func() (*proc, error) { return nil, want })
	if !errors.Is(err, want) {
		t.Fatalf("err = %v", err)
	}
}
