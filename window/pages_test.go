package window

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-gui-org/go-webview/internal/script"
	"github.com/go-gui-org/go-webview/internal/wire"
)

// waitNoEvals checks that no script ran within a short while.
func (r *childRig) waitNoEvals(t *testing.T, n int) {
	t.Helper()
	time.Sleep(50 * time.Millisecond)
	if got := r.eng.snapshot().evals; len(got) != n {
		t.Fatalf("%d scripts ran, want %d: %q", len(got), n, got)
	}
}

// Scripts sent after a Navigate wait for the new page's ready, so an Emit
// right after Navigate is not lost on the page being left.
func TestChildHoldsScriptsAcrossNavigate(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/two"})
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "hello", Data: json.RawMessage("1")})
	r.waitNoEvals(t, 0)
	r.post(`{"op":"ready","doc":"d2"}`)
	if got := r.waitEvals(t, 1)[0]; got != script.Emit("hello", json.RawMessage("1")) {
		t.Fatalf("got %s", got)
	}
}

// A jump to a fragment keeps the document: nothing waits for a ready that
// never comes.
func TestChildFragmentNavigateHoldsNothing(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/#faq"})
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "hello"})
	r.waitEvals(t, 1)
}

// A Navigate whose page never reports ready (cancelled, or slower than
// navHold) holds scripts only for navHold, then drops them: run on the page
// shown, they could reach the page being left.
func TestChildNavigateHoldEnds(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.c.navHold = 20 * time.Millisecond
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/slow"})
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "hello"})
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "1"})
	if m := r.next(t); m.ID != "e1" || m.Code != wire.CodeNoBridge {
		t.Fatalf("got %+v", m)
	}
	// Later scripts go to the page shown again.
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "later"})
	if got := r.waitEvals(t, 1)[0]; got != script.Emit("later", nil) {
		t.Fatalf("got %s: a held script ran", got)
	}
}

// Where the engine reports that a Navigate went to a page that is not
// app:// (macOS, Linux), what was held for it is dropped at once.
func TestChildNavigateOffAppDropsHeld(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "https://example.com/"})
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "1"})
	time.Sleep(20 * time.Millisecond)
	r.c.urlChanged("https://example.com/")
	if m := r.next(t); m.ID != "e1" || m.Code != wire.CodeNoBridge {
		t.Fatalf("got %+v", m)
	}
	r.waitNoEvals(t, 0)
}

// An eval sent to a page that is then replaced ends with "page changed"
// when the new page reports ready, instead of waiting until close.
func TestChildEndsEvalsOnNewPage(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "new Promise(() => {})"})
	r.waitEvals(t, 1)
	r.post(`{"op":"ready","doc":"d2"}`)
	if m := r.next(t); m.Op != wire.OpEvalResult || m.ID != "e1" || m.Code != wire.CodePageChanged {
		t.Fatalf("got %+v", m)
	}
	// An eval that reached a document it was not meant for says so too.
	r.post(`{"op":"evalResult","id":"e2","changed":true}`)
	if m := r.next(t); m.ID != "e2" || m.Code != wire.CodePageChanged || m.Data != nil {
		t.Fatalf("got %+v", m)
	}
}

// Where the engine reports that the page left app:// (macOS, Linux), evals
// on record end at once, and new ones are answered without running.
func TestChildEvalsOffApp(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "1"})
	r.waitEvals(t, 1)
	r.c.urlChanged("https://example.com/")
	if m := r.next(t); m.ID != "e1" || m.Code != wire.CodePageChanged {
		t.Fatalf("got %+v", m)
	}
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e2", JS: "1"})
	if m := r.next(t); m.ID != "e2" || m.Code != wire.CodeNoBridge {
		t.Fatalf("got %+v", m)
	}
	r.waitNoEvals(t, 1)
}

// Scripts held for a page that never gets ready are capped.
func TestChildCapsHeldScripts(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.c.maxHeld = evalCost + 5
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "12345"})
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e2", JS: "123456"})
	if m := r.next(t); m.ID != "e2" || !strings.Contains(m.Err, "too many") {
		t.Fatalf("got %+v", m)
	}
	r.post(`{"op":"ready","doc":"d1"}`)
	if got := r.waitEvals(t, 1)[0]; got != script.Eval("e1", "12345", "d1") {
		t.Fatalf("got %s", got)
	}
}

// Scripts sent between two Navigates are for the first one's page. The
// second Navigate drops them: they neither reach the page being left nor
// the second one's page.
func TestChildSecondNavigateDropsHeld(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/two"})
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "for-two"})
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "1"})
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/three"})
	if m := r.next(t); m.ID != "e1" || m.Code != wire.CodePageChanged {
		t.Fatalf("got %+v", m)
	}
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "for-three"})
	r.post(`{"op":"ready","doc":"d3"}`)
	if got := r.waitEvals(t, 1)[0]; got != script.Emit("for-three", nil) {
		t.Fatalf("got %s", got)
	}
	r.waitNoEvals(t, 1)
}

// An empty eval still counts, and so does the number of scripts.
func TestChildCapsHeldCount(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.c.maxHeldN = 2
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "a"})
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1"})
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e2"})
	if m := r.next(t); m.ID != "e2" || !strings.Contains(m.Err, "too many") {
		t.Fatalf("got %+v", m)
	}
	if n := len(r.c.held); n != 2 {
		t.Fatalf("%d held, want 2", n)
	}
}

// A page that leaves says gone: its evals end, and evals sent while no
// app:// page is shown are answered at once, on every system. A page back
// from the back/forward cache says ready again with the same id.
func TestChildPageGone(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "1"})
	r.waitEvals(t, 1)
	r.post(`{"op":"gone","doc":"old"}`) // not the page shown: ignored
	r.post(`{"op":"gone","doc":"d1"}`)
	if m := r.next(t); m.ID != "e1" || m.Code != wire.CodePageChanged {
		t.Fatalf("got %+v", m)
	}
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e2", JS: "1"})
	if m := r.next(t); m.ID != "e2" || m.Code != wire.CodeNoBridge {
		t.Fatalf("got %+v", m)
	}
	r.post(`{"op":"ready","doc":"d1"}`)
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e3", JS: "1"})
	if got := r.waitEvals(t, 2)[1]; got != script.Eval("e3", "1", "d1") {
		t.Fatalf("got %s", got)
	}
}

// Navigate(A) then Navigate(B): a late ready from A's page must not get
// what waits for B's. A page that redirects while loading still ends the
// wait.
func TestChildLateReadyFromReplacedNavigate(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.post(`{"op":"ready","doc":"d1","url":"app://local/"}`)
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/a"})
	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/b"})
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "for-b"})
	r.post(`{"op":"ready","doc":"dA","url":"app://local/a#top"}`)
	r.waitNoEvals(t, 0)
	r.post(`{"op":"ready","doc":"dB","url":"app://local/b"}`)
	if got := r.waitEvals(t, 1)[0]; got != script.Emit("for-b", nil) {
		t.Fatalf("got %s", got)
	}

	r.send(t, wire.Msg{Op: wire.OpNavigate, URL: "app://local/c"})
	r.send(t, wire.Msg{Op: wire.OpEmit, Name: "for-c"})
	r.post(`{"op":"ready","doc":"dC","url":"app://local/c-moved"}`)
	if got := r.waitEvals(t, 2)[1]; got != script.Emit("for-c", nil) {
		t.Fatalf("got %s", got)
	}
}

// A first page that never reports ready holds scripts only for navHold.
func TestChildFirstPageNeverReady(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.c.mu.Lock()
	r.c.navHold = 20 * time.Millisecond
	r.c.startWaitLocked(appCfg.URL)
	r.c.mu.Unlock()
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "1"})
	if m := r.next(t); m.ID != "e1" || m.Code != wire.CodeNoBridge {
		t.Fatalf("got %+v", m)
	}
}

// A first page the engine reports as not app:// ends the wait at once.
func TestChildFirstPageOffApp(t *testing.T) {
	r := newChildRig(t, appCfg)
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e1", JS: "1"})
	time.Sleep(20 * time.Millisecond)
	r.c.urlChanged("https://example.com/")
	if m := r.next(t); m.ID != "e1" || m.Code != wire.CodeNoBridge {
		t.Fatalf("got %+v", m)
	}
	r.send(t, wire.Msg{Op: wire.OpEval, ID: "e2", JS: "1"})
	if m := r.next(t); m.ID != "e2" || m.Code != wire.CodeNoBridge {
		t.Fatalf("got %+v", m)
	}
}

func TestNormURL(t *testing.T) {
	for _, pair := range [][2]string{
		{"app://local", "app://local/"},
		{"app://LOCAL/a#x", "app://local/a"},
		{"app://local/a b", "app://local/a%20b"},
	} {
		if normURL(pair[0]) != normURL(pair[1]) {
			t.Errorf("%q and %q differ: %q, %q", pair[0], pair[1], normURL(pair[0]), normURL(pair[1]))
		}
	}
}

func TestSameDocument(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{"app://local/", "app://local/#faq", true},
		{"app://local/#a", "app://local/#b", true},
		{"app://local/", "app://local/", false}, // a reload
		{"app://local/", "app://local/two#x", false},
		{"app://local/#a", "app://local/", false},
	}
	for _, c := range cases {
		if got := sameDocument(c.from, c.to); got != c.want {
			t.Errorf("sameDocument(%q, %q) = %v", c.from, c.to, got)
		}
	}
}
