// Package window opens native web windows next to a go-gui window.
//
// Each web window runs in a helper process: Open starts the app's own
// binary again, and that copy shows the page with the system's web engine
// (WebView2 on Windows, WKWebView on macOS, WebKitGTK on Linux) through
// glaze. The helper owns its main thread and event loop, so nothing in it
// can clash with go-gui's. On Linux it works on X11 and on Wayland.
//
// # The helper takes over in init
//
// Importing this package is all the wiring an app needs. In the helper copy
// of the binary, this package's init runs the web window and exits. The
// main package's init functions and main never run there, because Go
// initializes package main last. So what the app does in main, such as
// taking a single-instance lock, opening its database or showing its go-gui
// window, does not happen in the helper, and the app cannot forget to set
// it up. Other packages' init functions can run before this one, in
// import-path order as their imports allow: keep such work out of them.
//
// # Threads
//
// Handlers of the [webview.Bridge], Eval callbacks and OnClose run on
// go-gui's main thread, and the window redraws after each. The methods of
// [Window] are safe from any goroutine.
//
// # Lifetime
//
// A web window closes when the user closes it, when [Window.Close] is
// called, when the go-gui window that opened it closes, and when the app's
// process ends, even in a crash: the helper sees its pipe close and exits.
package window

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-gui-org/go-gui/gui"
	webview "github.com/go-gui-org/go-webview"
	"github.com/go-gui-org/go-webview/internal/wire"
)

// DefaultURL is the page a window opens when Cfg.URL is empty: the root of
// the app's Handler.
const DefaultURL = "app://local/"

// killAfter is how long Close waits for the helper to exit on its own. A
// test shortens it.
var killAfter = 3 * time.Second

// Cfg configures a web window. The zero value opens [DefaultURL] at 800x600
// with nothing to serve it.
type Cfg struct {
	// URL is the first page. app:// URLs are answered by Handler; their
	// pages get the bridge (window.gogui). Any other URL opens without a
	// bridge, so a page the app does not control has no channel into it.
	URL string

	// Handler answers every app:// request, in the app's process. Its
	// request is a GET of the URL, with no headers or body, and the
	// response's status and headers are reduced to success or not found
	// plus Content-Type (a limit of glaze's scheme handler). It runs
	// on its own goroutine, like a net/http handler.
	Handler http.Handler

	// Bridge answers gogui.call from app:// pages. Nil answers every call
	// with an error.
	Bridge *webview.Bridge

	// Title is the window title.
	Title string

	// Width and Height are the starting size of the window's content
	// area, in the logical pixels gui.Window.WindowSize uses. Zero means
	// 800 and 600.
	Width, Height int

	// Position, when set, opens the window with its content area's
	// top-left corner at this point, in the OS desktop units
	// gui.Window.Position reports: physical pixels on Windows, points on
	// macOS. A placed window that would run past the right or bottom edge
	// of its screen is made smaller to fit. Unset, the OS places the
	// window. Ignored on Linux, where GTK 4 cannot place a window (and
	// Wayland lets no app do so).
	Position gui.Opt[image.Point]

	// OnClose runs on go-gui's main thread once the web window is gone, for
	// whatever reason. err is nil after a normal close, and says why
	// otherwise: the web engine could not start (WebKitGTK missing on
	// Linux, say) or the helper process died.
	OnClose func(w *gui.Window, err error)

	// Debug turns on the engine's developer tools.
	Debug bool

	// MacAccessory, on macOS, runs the helper without a Dock icon or Cmd+Tab
	// entry. Its menu bar is then not shown either, and once the user
	// switches away, the window can only be reached by clicking it. Off by
	// default: the helper has its own Dock icon. Ignored elsewhere.
	MacAccessory bool
}

// Window is an open web window. Its methods are safe from any goroutine and
// do nothing once the window has closed.
type Window struct {
	gw        *gui.Window
	handler   http.Handler
	bridge    *webview.Bridge
	onClose   func(*gui.Window, error)
	hasBridge bool

	out         *wire.Writer
	proc        *proc
	done        chan struct{}
	serving     context.Context // ends with the window; app:// requests run under it
	stopServing context.CancelFunc

	mu       sync.Mutex
	closed   bool // no more sends: Close was called or the helper is gone
	closing  bool // Close was called
	nextEval uint64
	evals    map[string]func(json.RawMessage, error)
	err      error // what the helper reported, if anything
}

// proc is a running helper.
type proc struct {
	stdin  io.WriteCloser
	stdout io.Reader
	wait   func() error
	kill   func()
}

// Open starts a web window for w. It returns at once; the window shows a
// moment later. It returns [webview.ErrUnsupported] on web, iOS and
// Android.
func Open(w *gui.Window, cfg Cfg) (*Window, error) {
	if !supported {
		return nil, webview.ErrUnsupported
	}
	if w == nil {
		return nil, errors.New("window: Open needs the go-gui window")
	}
	return open(w, w.Ctx(), cfg, startProcess)
}

func open(gw *gui.Window, ctx context.Context, cfg Cfg, start func() (*proc, error)) (*Window, error) {
	wc := wire.Config{
		URL:       cfg.URL,
		Title:     cfg.Title,
		Width:     cfg.Width,
		Height:    cfg.Height,
		Debug:     cfg.Debug,
		Accessory: cfg.MacAccessory,
	}
	if p, ok := cfg.Position.Value(); ok {
		wc.Position = &wire.Point{X: p.X, Y: p.Y}
	}
	if wc.URL == "" {
		wc.URL = DefaultURL
	}
	if wc.Width <= 0 {
		wc.Width = 800
	}
	if wc.Height <= 0 {
		wc.Height = 600
	}
	wc.Bridge = strings.HasPrefix(wc.URL, "app:")

	p, err := start()
	if err != nil {
		return nil, fmt.Errorf("window: start helper: %w", err)
	}
	ww := &Window{
		gw:        gw,
		handler:   cfg.Handler,
		bridge:    cfg.Bridge,
		onClose:   cfg.OnClose,
		hasBridge: wc.Bridge,
		out:       wire.NewWriter(p.stdin),
		proc:      p,
		done:      make(chan struct{}),
		evals:     make(map[string]func(json.RawMessage, error)),
	}
	ww.serving, ww.stopServing = context.WithCancel(context.Background())
	if err := ww.out.Send(wire.Msg{Op: wire.OpInit, Config: &wc}); err != nil {
		p.kill()
		_ = p.wait()
		return nil, fmt.Errorf("window: start helper: %w", err)
	}
	go ww.read()
	go func() {
		select {
		case <-ctx.Done():
			ww.Close()
		case <-ww.done:
		}
	}()
	return ww, nil
}

// Close closes the web window. OnClose runs once it is gone.
func (ww *Window) Close() {
	ww.mu.Lock()
	if ww.closing {
		ww.mu.Unlock()
		return
	}
	ww.closing = true
	wasClosed := ww.closed
	ww.closed = true
	ww.mu.Unlock()
	// The kill timer starts first, and the writes run apart from the
	// caller: a helper that stopped reading its pipe would block them, and
	// Close often runs on go-gui's main thread.
	go func() {
		select {
		case <-ww.done:
		case <-time.After(killAfter):
			ww.proc.kill()
		}
	}()
	go func() {
		if !wasClosed {
			_ = ww.out.Send(wire.Msg{Op: wire.OpClose})
		}
		// Closing stdin alone ends the helper too; the message makes it quick.
		_ = ww.proc.stdin.Close()
	}()
}

// Raise brings the web window to the front.
func (ww *Window) Raise() { ww.send(wire.Msg{Op: wire.OpRaise}) }

// Navigate loads url. A page reached this way that is not an app:// page
// cannot use the bridge.
func (ww *Window) Navigate(url string) { ww.send(wire.Msg{Op: wire.OpNavigate, URL: url}) }

// Emit sends payload, encoded as JSON, to the page's gogui.on listeners for
// name. Before the page has loaded, and after Navigate, it waits for the
// page; a page that is not an app:// page never receives it.
func (ww *Window) Emit(name string, payload any) error {
	if name == "" {
		return errors.New("window: Emit with an empty name")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("window: Emit %s: %w", name, err)
	}
	if !ww.send(wire.Msg{Op: wire.OpEmit, Name: name, Data: data}) {
		return webview.ErrClosed
	}
	return nil
}

// Eval runs js in the page. If the result is a promise, it is awaited. cb,
// if not nil, gets the result as JSON, or the error the script threw. It
// gets [webview.ErrPageChanged] if the page changes before the result comes
// back, and [webview.ErrClosed] if the window closes first. cb waits as
// long as the script's promise: one that never settles keeps cb until the
// page changes or the window closes. cb runs on go-gui's main thread.
//
// In a window opened on an app:// page, js runs only while an app:// page
// is shown, so nothing the script holds reaches a remote page the window
// has moved to; cb gets [webview.ErrNoBridge] there. In a window opened on
// another URL, js runs on whatever page is shown, and cb gets
// [webview.ErrNoBridge].
func (ww *Window) Eval(js string, cb func(result json.RawMessage, err error)) {
	ww.mu.Lock()
	if ww.closed {
		ww.mu.Unlock()
		if cb != nil {
			ww.onMain(func(*gui.Window) { cb(nil, webview.ErrClosed) })
		}
		return
	}
	m := wire.Msg{Op: wire.OpEval, JS: js}
	if cb != nil && ww.hasBridge {
		ww.nextEval++
		m.ID = "e" + strconv.FormatUint(ww.nextEval, 10)
		ww.evals[m.ID] = cb
	}
	ww.mu.Unlock()
	if cb != nil && !ww.hasBridge {
		ww.onMain(func(*gui.Window) { cb(nil, webview.ErrNoBridge) })
	}
	ww.send(m)
}

// send writes m unless the window is closed. It reports whether it wrote.
func (ww *Window) send(m wire.Msg) bool {
	ww.mu.Lock()
	closed := ww.closed
	ww.mu.Unlock()
	if closed {
		return false
	}
	return ww.out.Send(m) == nil
}

// onMain runs fn on go-gui's main thread and redraws after it. QueueCommand
// alone schedules no frame.
func (ww *Window) onMain(fn func(*gui.Window)) {
	ww.gw.QueueCommand(func(w *gui.Window) {
		fn(w)
		w.InvalidateLayout()
	})
}

// read handles the helper's messages until its stdout closes, then ends the
// window.
func (ww *Window) read() {
	in := wire.NewReader(ww.proc.stdout)
	in.Noise = func(line []byte) { log.Printf("go-webview helper: %s", line) }
	for {
		m, err := in.Next()
		if err != nil {
			break
		}
		ww.handle(m)
	}
	ww.finish(ww.proc.wait())
}

func (ww *Window) handle(m wire.Msg) {
	switch m.Op {
	case wire.OpRequest:
		go ww.serve(m)
	case wire.OpCall:
		ww.onMain(func(*gui.Window) {
			ww.bridge.Call(m.Name, m.Data, func(result any, err error) {
				ww.reply(m.ID, result, err)
			})
		})
	case wire.OpEvalResult:
		ww.mu.Lock()
		cb := ww.evals[m.ID]
		delete(ww.evals, m.ID)
		ww.mu.Unlock()
		if cb == nil {
			return
		}
		var err error
		switch {
		case m.Code == wire.CodePageChanged:
			err = webview.ErrPageChanged
		case m.Code == wire.CodeNoBridge:
			err = webview.ErrNoBridge
		case m.Err != "":
			err = errors.New(m.Err)
		}
		ww.onMain(func(*gui.Window) { cb(m.Data, err) })
	case wire.OpError:
		ww.mu.Lock()
		if ww.err == nil {
			ww.err = errors.New("window: " + m.Err)
		}
		ww.mu.Unlock()
	}
}

// reply answers the page's call id.
func (ww *Window) reply(id string, result any, err error) {
	m := wire.Msg{Op: wire.OpReply, ID: id}
	if err != nil {
		m.Err = errText(err)
	} else if data, merr := json.Marshal(result); merr != nil {
		m.Err = "result is not JSON: " + merr.Error()
	} else {
		m.Data = data
	}
	ww.send(m)
}

func errText(err error) string {
	if s := err.Error(); s != "" {
		return s
	}
	return "error"
}

// finish runs once the helper has exited.
func (ww *Window) finish(waitErr error) {
	ww.mu.Lock()
	ww.closed = true
	err := ww.err
	if err == nil && waitErr != nil && !ww.closing {
		err = fmt.Errorf("window: helper exited: %w", waitErr)
	}
	evals := ww.evals
	ww.evals = nil
	ww.mu.Unlock()
	ww.stopServing()
	_ = ww.proc.stdin.Close()
	close(ww.done)

	ww.onMain(func(w *gui.Window) {
		for _, cb := range evals {
			cb(nil, webview.ErrClosed)
		}
		if ww.onClose != nil {
			ww.onClose(w, err)
		}
	})
}
