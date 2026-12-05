# go-webview

Web content for [Go-Gui](https://github.com/go-gui-org/go-gui) apps.

`window` opens a native web window next to a go-gui window, and the two
work as one app:

- **Pages come from your binary.** The window loads `app://` URLs and
  answers each one with your `http.Handler`, inside your process. No port is
  opened, nothing listens, and the page is still a secure context.
- **Page and Go call each other.** The page calls Go handlers with
  `await gogui.call(name, args)`. Go sends events with `Emit` and runs
  scripts with `Eval`.
- **Handlers run on go-gui's main thread,** like an `OnClick`, so they
  change window state directly and the window redraws after them.
- **No cgo.** The system's own engine draws the page: WebView2 on Windows,
  WKWebView on macOS, WebKitGTK on Linux, through
  [glaze](https://github.com/crgimenes/glaze).

Status: early. The API may still change.

## Platforms

| Platform                | Window mode                                       |
| ----------------------- | ------------------------------------------------- |
| Windows 10/11           | yes (WebView2, preinstalled on Windows 11)        |
| macOS (arm64)           | yes                                               |
| Linux, X11 and Wayland  | yes; needs WebKitGTK (`libwebkit2gtk-4.1-0` or `libwebkitgtk-6.0-4`) |
| Web, iOS, Android       | `Open` returns `webview.ErrUnsupported`           |

## Use

```sh
go get github.com/go-gui-org/go-webview
```

From [`examples/hello`](examples/hello/main.go):

```go
// openWeb opens the web window. Handlers and OnClose run on go-gui's main
// thread, so they change the window's state directly.
func openWeb(w *gui.Window) {
	app := gui.State[App](w)

	var bridge webview.Bridge
	bridge.Handle("note", func(args json.RawMessage) (any, error) {
		var text string
		if err := json.Unmarshal(args, &text); err != nil {
			return nil, err
		}
		app.FromPage = text
		return "go-gui got: " + text, nil
	})

	web, err := window.Open(w, window.Cfg{
		Title:   "Hello from go-webview",
		Handler: http.FileServerFS(pages),
		Bridge:  &bridge,
		OnClose: func(w *gui.Window, err error) {
			app := gui.State[App](w)
			app.Web = nil
			app.Status = "Web window closed."
			if err != nil {
				app.Status = "Web window failed: " + err.Error()
			}
		},
	})
	if err != nil {
		app.Status = "Cannot open: " + err.Error()
		return
	}
	app.Web = web
	app.Status = "Web window open."
}
```

In the page:

```js
const answer = await gogui.call("note", "hello");
gogui.on("message", (text) => console.log(text));
```

Run it with `go run ./examples/hello`.
[`examples/showcase`](examples/showcase/) is a larger one: a two-page
Bootstrap site beside a go-gui control panel.

### Slow handlers

A handler blocks go-gui's frames while it runs. For slow work, answer later
from a goroutine:

```go
bridge.HandleAsync("search", func(args json.RawMessage, reply func(any, error)) {
	go func() {
		rows, err := db.Query(parse(args)) // off the main thread
		reply(rows, err)                   // safe from any goroutine
	}()
})
```

### Placing the window

`Cfg.Position` opens the window with its content area's top-left corner at a
point, in the desktop units `gui.Window.Position` reports. From
[`examples/showcase`](examples/showcase/main.go), which puts the web window
beside its go-gui window:

```go
// besideWindow returns the point right of the go-gui window, top edges
// level, in the desktop units window.Cfg.Position takes. It is unset
// where go-gui cannot say where its window is (Wayland); the OS then
// places the web window.
func besideWindow(w *gui.Window) gui.Opt[image.Point] {
	x, y, ok := w.Position()
	if !ok {
		return gui.Opt[image.Point]{}
	}
	width, _ := w.WindowSize()
	right := x + int(float64(width)*desktopScale()) + windowGap
	return gui.Some(image.Point{X: right, Y: y})
}
```

go-gui reports where its window is in desktop pixels but its size in logical
pixels, so on Windows the example scales the width by the display's DPI
(`desktopScale`). A placed window that would run past the right or bottom
edge of its screen is made smaller to fit. Linux ignores `Position`: GTK 4
cannot place a window, and on Wayland no app can.

## How it works

`window.Open` starts your own binary a second time as a helper. In that
copy, the `window` package's `init` shows the web window and exits, so your
`main` package's `init` functions and `main` never run there: the helper
cannot open a second go-gui window, and a single-instance lock taken in
`main` never sees the helper start. Other packages' `init` functions can run
before it, because Go initializes packages in import-path order as their
imports allow. Keep side effects such as that lock out of them. The helper
owns its own main thread and event loop, so nothing clashes with go-gui's,
on any platform.

The two processes talk over the helper's stdin and stdout: anonymous pipes
that only they hold. `app://` requests, calls and events all go that way.
The helper ends when its window closes, when you call `Close`, when the
go-gui window that opened it closes, and when your app exits or crashes.

Only your own pages reach the bridge. The script that defines `gogui` goes
only into `app://` pages. Every message it sends carries a bearer token that
the helper makes for each window, and the helper drops messages without it.
A remote page the window moves to, or a remote iframe inside an `app://`
page, can reach the engine's message function but cannot call your
handlers. The other way round, replies, events and `Eval` scripts run only
while an `app://` page is shown.

Every script that runs in an `app://` page is trusted, including scripts the
page loads from other sites with `<script src>`: it can call every handler,
and it can read the token, which then works for as long as the window is
open. All `app://` pages are one trust zone, whatever their host, because
your handler serves them all; the bridge does not shield one `app://` page
from another. Load only scripts you trust into your pages.

On macOS the helper has its own Dock icon and menu bar, with an Edit menu so
that copy and paste work in the page. `Cfg.MacAccessory` hides the Dock icon.

Design and rejected approaches: [docs/specs/design.md](docs/specs/design.md).

## Known limits

- `app://` requests are GET only. The handler sees the URL and nothing else:
  no method, headers or body. The page gets the answer as a success with its
  Content-Type, or as "not found"; redirects and other status codes are
  lost. This is on purpose for now. Pages are the app's own files, and
  anything that changes state goes through the bridge (`gogui.call`), not a
  form POST or a `fetch` with a body.
- Video does not play reliably from `app://` (audio most likely the same;
  not tested). MP4 fails on macOS, and on Linux WebKitGTK plays media only
  from `http`, `https`, `blob`, `data` and `file` URLs. To show a video,
  play it in the go-gui window with go-video, load a small file into a
  `blob:` URL in the page, or serve it from a local HTTP server that the app
  starts for this, with `http.ServeContent` so that seeking works. An
  `app://` page may load `<video src="http://127.0.0.1:…">` on all three
  platforms. Listen on `127.0.0.1` on a random port and put a hard-to-guess
  token in the URL, because any program on the machine can connect. A page
  script that `fetch`es from that server also needs an
  `Access-Control-Allow-Origin` header; a `<video>` does not.
- Sign-in with OAuth belongs in the system browser, with a redirect to a
  local HTTP server (RFC 8252), not in the web window: many providers refuse
  embedded web views.
- While the app answers an `app://` request, the web window does not paint.
  Keep handlers that serve pages fast.
- An `Eval` with a callback, sent while the window shows a page that is not
  an `app://` page, does not run there; its callback gets
  `webview.ErrNoBridge`. A callback waits as long as the script's promise:
  one that never settles keeps it until the page changes or the window
  closes.

## License

MIT
