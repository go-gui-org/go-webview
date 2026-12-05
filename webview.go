// Package webview is the part of go-webview that every mode shares: the
// [Bridge] that answers calls from a page, and the errors the modes return.
// It has no web engine in it.
//
// A mode shows the page. Today there is one:
//
//   - [github.com/go-gui-org/go-webview/window] opens a separate native web
//     window, run by a helper process. It works on Windows, macOS and Linux
//     (X11 and Wayland).
//
// A second mode, a web view inside the go-gui window (go-gui
// docs/specs/go-webview.md), is planned. It will take the same [Bridge] and
// the same http.Handler, so an app can move between the two without
// rewriting its handlers.
//
// # Page content
//
// A mode loads its page from app:// URLs and answers each request with the
// app's http.Handler, inside the app's own process. No port is opened and no
// network stack is involved: the request reaches the handler as a function
// call (in a helper process: over its private pipes).
//
// # Calls between page and Go
//
// In the page, an app:// page finds a global gogui object:
//
//	const answer = await gogui.call("greet", {name: "Ada"})
//	const stop = gogui.on("progress", (p) => console.log(p))
//
// gogui.call runs the handler registered with [Bridge.Handle] or
// [Bridge.HandleAsync] and resolves with its result, encoded as JSON. An
// error from the handler, or a name with no handler, rejects the promise
// with the error text. gogui.on receives what Go sends with the mode's Emit.
//
// Handlers run on go-gui's main thread, like an OnClick, so they may read
// and change window state directly. The mode redraws the window after each
// one.
package webview

import "errors"

var (
	// ErrUnsupported is returned where a mode cannot run: web, iOS and
	// Android for the window mode.
	ErrUnsupported = errors.New("webview: not supported on this platform")

	// ErrClosed is returned, or passed to a callback, when the web content
	// is gone: its window was closed, or its helper process ended.
	ErrClosed = errors.New("webview: closed")

	// ErrNoBridge is passed to an Eval callback on a page without the
	// bridge (any page not loaded from app://). In a window opened on such
	// a page the script still runs; only its result cannot come back. In a
	// window opened on an app:// page it does not run there.
	ErrNoBridge = errors.New("webview: page has no bridge")

	// ErrPageChanged is passed to an Eval callback when the page changed
	// before the script's result came back: the app navigated, or the user
	// followed a link. The script may or may not have run.
	ErrPageChanged = errors.New("webview: page changed")
)
