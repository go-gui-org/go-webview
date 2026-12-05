package window

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	webview "github.com/go-gui-org/go-webview"
	"github.com/go-gui-org/go-webview/internal/wire"
)

// stuckStdin takes the first write (the init message) and then blocks, like
// a pipe whose reader stopped reading, until the helper is killed.
type stuckStdin struct {
	mu     sync.Mutex
	writes int
	killed chan struct{}
}

func (s *stuckStdin) Write(p []byte) (int, error) {
	s.mu.Lock()
	s.writes++
	n := s.writes
	s.mu.Unlock()
	if n > 1 {
		<-s.killed
		return 0, io.ErrClosedPipe
	}
	return len(p), nil
}

func (s *stuckStdin) Close() error { return nil }

// Close neither blocks its caller nor waits for ever on a helper that
// stopped reading: the kill timer runs apart from the write.
func TestCloseKillsStuckHelper(t *testing.T) {
	old := killAfter
	killAfter = 20 * time.Millisecond
	t.Cleanup(func() { killAfter = old })

	killed := make(chan struct{})
	stdin := &stuckStdin{killed: killed}
	outR, outW := io.Pipe()
	var once sync.Once
	start := func() (*proc, error) {
		return &proc{
			stdin:  stdin,
			stdout: outR,
			wait:   func() error { <-killed; return errors.New("killed") },
			kill: func() {
				once.Do(func() {
					close(killed)
					_ = outW.Close()
				})
			},
		}, nil
	}
	ww, err := open(newGUIWindow(), context.Background(), Cfg{}, start)
	if err != nil {
		t.Fatal(err)
	}
	// A send that blocks on the stuck pipe, as an Emit would.
	go func() { _ = ww.Emit("fill", 1) }()
	time.Sleep(20 * time.Millisecond)
	returned := make(chan struct{})
	go func() {
		ww.Close()
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("Close blocked on a stuck helper")
	}
	select {
	case <-killed:
	case <-time.After(5 * time.Second):
		t.Fatal("stuck helper not killed")
	}
}

// A handler that waits on its request's context ends when the window does.
func TestRequestContextEndsWithWindow(t *testing.T) {
	ended := make(chan struct{})
	h := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		close(ended)
	})
	_, f, _ := openFake(t, Cfg{Handler: h})
	f.send(wire.Msg{Op: wire.OpRequest, ID: "r1", URL: "app://local/slow"})
	time.Sleep(20 * time.Millisecond)
	f.exitWith(nil)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("handler still running after the window ended")
	}
}

func TestServeHTTPPassesContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Err() == nil {
			w.WriteHeader(http.StatusTeapot)
		}
	})
	if status, _, _ := serveHTTP(ctx, h, "app://local/"); status == http.StatusTeapot {
		t.Fatal("the handler did not get the request's context")
	}
}

func TestEvalEndCodes(t *testing.T) {
	ww, f, gw := openFake(t, Cfg{})
	for code, want := range map[string]error{
		wire.CodePageChanged: webview.ErrPageChanged,
		wire.CodeNoBridge:    webview.ErrNoBridge,
	} {
		var got error
		done := false
		ww.Eval("x", func(r json.RawMessage, err error) { got, done = err, true })
		m := f.next()
		f.send(wire.Msg{Op: wire.OpEvalResult, ID: m.ID, Code: code})
		frames(t, gw, func() bool { return done })
		if !errors.Is(got, want) {
			t.Errorf("code %s: got %v, want %v", code, got, want)
		}
	}
}
