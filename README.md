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

## How it works

`window.Open` starts your own binary a second time as a helper. In that
copy, the `window` package's `init` shows the web window and exits, so your
`init` functions and `main` never run there: the helper cannot take a
single-instance lock or open a second go-gui window. The helper owns its own
main thread and event loop, so nothing clashes with go-gui's, on any
platform.

The two processes talk over the helper's stdin and stdout: anonymous pipes
that only they hold. `app://` requests, calls and events all go that way.
The helper ends when its window closes, when you call `Close`, when the
go-gui window that opened it closes, and when your app exits or crashes.

On macOS the helper has its own Dock icon and menu bar, with an Edit menu so
that copy and paste work in the page. `Cfg.MacAccessory` hides the Dock icon.

Design and rejected approaches: [docs/specs/design.md](docs/specs/design.md).

## Known limits

- `app://` requests carry only the URL, and a response is either a success
  with its Content-Type or "not found". Method, headers, body and status
  codes need an extension to glaze (in progress), so forms that POST and
  video seeking (range requests) do not work over `app://` yet.
- While the app answers an `app://` request, the web window does not paint.
  Keep handlers that serve pages fast.
- On Windows, the helper cannot tell when the page leaves `app://`. A window
  that starts on an `app://` page and then follows a link to a remote site
  keeps the bridge there. Do not link from `app://` pages to sites you do not
  trust. Windows opened on a non-`app://` URL never get the bridge.

## License

MIT
