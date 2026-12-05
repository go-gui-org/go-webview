# go-webview design

Issue go-gui#1179. Status: **window mode implemented; view mode planned**.

go-webview shows web content in go-gui apps. It has two modes with one
shared API:

| Mode | How | Platforms | State |
| --- | --- | --- | --- |
| `window` | a separate native web window, run by a helper process | Windows, macOS, Linux X11 and Wayland | this repo |
| `view` | a native web view inside the go-gui window | macOS, Windows | planned: go-gui `docs/specs/go-webview.md` (#1366) |

The shared part is the root package: the `Bridge` and the errors, plus the
page script in `internal/script`. Both modes take an `http.Handler` for
`app://` and a `*webview.Bridge`, so an app moves between them without
rewriting handlers. The root package never imports glaze, so `view` builds
stay free of it.

Agreed on #1179 (2026-12-04/05). Spike: helper-process glaze window,
checked by hand on Windows, macOS, Debian X11 and GNOME Wayland on
2026-12-03.

## Decisions

### D1: how the helper starts

The `window` package's `init` checks an environment variable. In the helper
copy of the binary it runs the web window and exits.

- Needs no app code, and cannot be forgotten or misplaced.
- The `main` package's `init` functions and `main` never run in the
  helper, because Go initializes package `main` last. The app's
  single-instance lock (go-gui `instance.Acquire`, called from `main`)
  cannot see the helper start as a second launch.
- Other packages' `init` functions can run before this one: Go initializes
  packages in import-path order, as their imports allow. An app that takes
  the lock, or has other side effects, in such an `init` does so in the
  helper too. go-webview cannot prevent this; the docs say to keep such
  work in `main`.
- Works only because the helper needs nothing from the app (D2).

Fallback if an exiting `init` proves too surprising: an explicit
`webview.RunHelperIfChild()` as the first line of `main`.

### D2: where page content comes from

The app's `http.Handler` answers each `app://` request in the app's process.
The helper forwards the request over its pipe. No port is opened and no
socket exists: browsers cannot load from a Unix socket, and a loopback
server would open a port.

Limit, chosen for now: requests are GET only. glaze's scheme handler passes
only the URL and answers success or not found with a Content-Type; method,
headers, body and status codes are lost. Pages are the app's own files and
state changes go through the bridge (D3), so this covers the intended use.

The cost is media. A `<video>` asks for byte ranges and expects 206
answers. Measured 2026-12-05 with plain glaze v0.0.88: Windows plays MP4
and WebM but loads the whole file first; macOS 26.7.1 fails MP4 (error 4)
and loads WebM without a duration; Debian 13 (WebKitGTK 2.54.3) fails both.
A glaze change that adds request headers and a response status and headers
was tried in a local clone. With it, Windows and macOS play and seek. Linux
still fails: WebKitGTK's GStreamer player refuses media from any scheme but
`blob`, `data`, `file`, `http` and `https` (`isProtocolAllowed` in WebKit's
`GStreamerCommon.cpp`), so no scheme change can help there.

The change and an issue draft for glaze are kept, not filed. Video in a
go-gui app is go-video's job, and the change would not make Linux play. File
it when a real case needs request headers or status codes (upstream first,
fork under go-gui-org as fallback).

Ways around it for an app that needs them:

- Video: go-video in the go-gui window; a `blob:` URL for small files; or a
  local HTTP server that the app starts for the media only, on `127.0.0.1`,
  a random port and a hard-to-guess token in the path. Tried 2026-12-05
  with plain glaze, an `app://` page and `http.ServeContent`: MP4 and WebM
  play and seek on Windows, macOS and Debian, and a wrong token gets 404. A
  page script's `fetch` from the server needs `Access-Control-Allow-Origin`;
  a `<video>` does not. On the Debian test machine, a WebM that loaded while
  an MP4 was already playing on the same page hung the page; each alone
  played, with and without the GPU's VP9 decoder. Not narrowed down
  further.
- OAuth sign-in: the system browser with a redirect to a local HTTP server
  (RFC 8252). Many providers refuse embedded web views.
- A page that must POST to an `http.Handler`: if a real case comes up,
  `bridge.js` could send a non-GET `fetch` to `app://` over the bridge to
  the same handler, with method, headers and body. Not built.

### D3: calls between page and Go

Go: `Bridge.Handle(name, func(args json.RawMessage) (any, error))`, and
`Emit(name, payload)` and `Eval(js, cb)` on the mode. JS: `await
gogui.call(name, args)` and `gogui.on(name, fn)`. A Go error or an unknown
name rejects the promise with the error text, and so does a call the page
could not send (an argument that is not JSON).

Go's scripts follow the page. Each page load reports ready with a random
document id. `Emit` and `Eval` wait for a ready: before the first page, and
after a `Navigate` (not a jump to a fragment) until the new page reports it.
Held scripts never run on the page being left. A second `Navigate` drops
what was held for the first one; held evals get `ErrPageChanged`. A wait
that gets no ready within 30 seconds (as long as the app may take to serve
the page), the first page's included, and, on macOS and Linux, a page the
engine reports as not `app://` end the wait: held scripts are dropped and
held evals get `ErrNoBridge`. Each ready carries the page's URL. While
scripts wait for a `Navigate`'s page, a late ready from the page of an
earlier `Navigate` that this one replaced releases nothing; any other ready
ends the wait, so a page that redirects while it loads still gets the
scripts. In the page, emits and evals that arrive before `DOMContentLoaded`
wait there, so a page the user reached by a link does not miss them either.
Both queues are capped: the helper's at 4 MiB and 1024 scripts (an eval
counts 256 bytes more than its script), the page's at 1024. An eval that
does not fit is answered with an error; an emit is dropped.

An eval names the document it is meant for. Another document answers that
the page changed instead of running it. A page that leaves says gone (at
`pagehide`), and a new document's ready ends the evals the old one never
answered: the callback gets `ErrPageChanged`. Gone is best effort: an
engine may drop a message sent while the page unloads (WebView2 did once in
about eight runs of the test program). Then the old page's evals end at the
next ready, and an eval sent meanwhile on Windows waits for it too. After
gone, and where the engine reports a URL that is not `app://` (macOS,
Linux), no `app://` page is shown: an eval gets `ErrNoBridge` at once.
That covers remote pages on Windows too, where glaze reports no URL
changes. A page restored from the back/forward cache says ready again with
its old id.

An eval whose promise never settles keeps its callback until the page
changes or the window closes. That is the script's own choice, like an
`await` that never returns. Rejected for now: a fixed deadline for every
eval (breaks scripts that wait for the user) and an opt-in
`EvalContext(ctx, …)` (more API than needed before a real case; it can be
added later without breaking anything).

### D4: which thread runs app callbacks

Handlers, Eval callbacks and OnClose run on go-gui's main thread through
`QueueCommand` plus `InvalidateLayout`, like an `OnClick`. They change
window state directly, and the window redraws after them. For slow work,
`Bridge.HandleAsync` passes a `reply` function that is safe from any
goroutine.

### D5: lifetime

`window.Open(w, cfg)` ties the web window to `w`: it closes when `w.Ctx()`
ends, and when the app's process ends (pipe EOF in the helper, plus
`Pdeathsig` on Linux).

### D6: untrusted content

Only the app's own pages talk to Go, both ways, on every platform.

- Page to Go: the helper makes a random bearer token for each window
  (`crypto/rand.Text`) and puts it into the page script. The script runs
  only on `app://` pages: glaze injects it into the top frame only on macOS
  and Linux, and on Windows, where it also runs in iframes, it stops before
  the token on any page that is not `app://`. Every message carries the
  token, and the helper drops messages without it. This matters because
  the engines let any frame call the native message function and glaze
  does not say which frame sent a message. Shown 2026-12-05 with a test
  program: a remote iframe in an `app://` page reached Go handlers on macOS
  and Debian, and a remote page the window had moved to did so on Windows.
  Where the engine reports URLs (macOS, Linux), the helper also drops
  messages while the page is not `app://`.
- Go to page: every reply, event and `Eval` script starts with
  `location.protocol==="app:"&&`. A page cannot fake `location`, so a remote
  page that defines its own `window.__gogui` gets nothing. Before this, the
  same test program caught a reply, an `Emit` and both kinds of `Eval` on
  Windows. In a window opened on another URL, an `Eval` without a result
  runs as given.
- A window opened on another URL has no bridge at all (glaze `NoBridge`).

Every script in an `app://` page is trusted, including scripts the page
loads from other sites. Such a script can read the token (it can replace the
native post function, for one), and the token works until the window
closes. Hardening the page script against its own page would not change
that. All `app://` pages are one trust zone, whatever their host, because
one handler serves them all. Replies are tied to the calling page only by
its call ids: a later `app://` page ignores a reply to a call it did not
make, and the reply's data never reaches its code. Isolating `app://` pages
from each other would need an allowed origin and replies bound to the
calling document in the helper; not built, because all of them are the
app's.

### D7: where the window opens

`Cfg.Position` (a `gui.Opt[image.Point]`) puts the content area's top-left
corner at a point in the desktop units `gui.Window.Position` reports:
physical pixels on Windows, y-down points on macOS. Same units, so an app
places the web window from its own window's position without converting.
The helper moves the window before it first shows (Windows: glaze creates
it hidden and shows it in `SetSize`; macOS: after `SetSize`, which centres
it, still before the run loop draws). A placed window that would run past
the right or bottom edge of its screen's work area is made smaller to fit,
so its frame buttons stay reachable. Linux ignores the field: GTK 4 has no
call to move a window, and Wayland lets no app place one.

The Windows helper sets per-monitor DPI awareness (V2) before glaze makes
its window, as go-gui does. Without it Windows scaled the whole web window
as a bitmap (blurry above 100 %), and the helper's coordinates were not the
physical pixels go-gui reports. `Width` and `Height` stay logical pixels:
the helper multiplies them by the window's DPI over 96.

Agreed 2026-12-05 (design A of three).

## Rejected approaches

- **In-process glaze.** Works on Windows and X11 only. On macOS glaze
  replaces go-gui's application delegate and has no Edit menu; on GNOME
  Wayland go-gui's libdecor GTK3 plugin and glaze's GTK4 clash in one
  process. It would save about 0.4 s of helper start.
- **Goroutine per call** (as `net/http`). Never blocks frames, but every
  state change would need `QueueCommand` plus `InvalidateLayout`; forgetting
  it gives a silent data race or a window that does not redraw. Calls would
  also lose their order.
- **Loopback HTTP server** for `app://` content: opens a port.
- **Unix socket** between app and helper: it has a path any process of the
  same user can connect to; the anonymous pipes have none.
- **Helper serves an `fs.FS` itself:** dynamic content would run without the
  app's state, and the helper would need app code (breaks D1).
- **A separate helper binary:** breaks `go run`, two binaries to ship and
  sign.
- **An app-wide window manager** instead of D5: web windows would outlive
  the go-gui window that opened them unless the app tracked them.
- **Bridge on every page:** any page the window shows could call the app.
- **The sender's identity from the engine** (frame and origin of each
  message, from `WKScriptMessage.frameInfo` and WebView2's `Source`) instead
  of the secret in D6: it needs a glaze change, and WebKitGTK's message
  signal says nothing about the frame, so Linux would stay open. It can be
  added on top of the secret later.
- **Dropping messages by the page's URL alone:** glaze on Windows reports
  no URL changes, and an iframe shares the URL of the `app://` page around
  it.
- **Window methods for placement** (`SetPosition`, `SetSize` and a position
  query on `*window.Window`, as on `gui.Window`): more protocol and API than
  opening beside the app needs. Can be added later without breaking
  `Cfg.Position`.
- **Placement relative to the go-gui window** (`Beside: gui.Right`): the
  helper would have to know the go-gui window's frame and DPI, which go-gui
  does not export; it would guess frame sizes.
- **Moving the go-gui window out of the way** instead of placing the web
  window: surprising for the user, and the web window could still land on
  top of it.
- **Overlaying the helper's window on a go-gui panel:** Wayland lets an app
  neither place its windows nor learn where they are. In-window web content
  is the `view` mode's job.

## Known gaps

1. glaze runs the scheme handler on the helper's UI thread, so the window
   does not paint while the app answers an `app://` request. Answering later
   needs a glaze change. Method, headers and status codes are a choice for
   now, not a gap (D2).
2. On Windows, a `Navigate` to a page that is not `app://` holds the
   scripts sent after it for up to 30 seconds before dropping them: glaze
   reports no URL changes there, so the helper waits for a ready that never
   comes.
3. Links that open a new window (`target=_blank`) are dropped by glaze; they
   should open in the system browser.
4. macOS accessory mode: the Dock icon may flash before the policy applies.
5. Notarized macOS apps are untested. Ad-hoc signing, with and without the
   hardened runtime, works (below).
6. Linux cannot place the window (D7).
7. go-gui exports no display scale. An app that places the web window beside
   its own on Windows needs the scale to turn its logical width into desktop
   pixels; `examples/showcase` reads the system DPI, which is the primary
   monitor's and can be wrong when monitors have different scales.

## Checked by hand

2026-12-05, `examples/hello` packaged with go-gui `cmd/buildapp`:

- macOS: the `.app`, ad-hoc signed, both plain and with the hardened
  runtime (empty entitlements). Started from Finder: page, calls both ways,
  copy and paste, closing.
- Debian 13 GNOME: the `buildapp` tarball installed with `install.sh` and
  started from the app menu. The menu entry needed an absolute `Exec=` path
  to appear (a `buildapp` issue: its entry relies on `~/.local/bin` being on
  the session's PATH).
- Windows: built with `-H windowsgui` (no console) and started through the
  shell with no stdout or stderr. Page, calls, `Eval`, closing, and the
  orphan case (app killed, helper gone within a second).

2026-12-05, `examples/showcase` on Windows 11 at 125 %, driven by a script
through `Eval` and the panel's functions: placement beside the panel, a
window too large for the screen shrunk to fit, sharp text, both pages
switched from the panel and by the page's links with the page reported back,
dark mode carried across pages, toasts, the contact form (empty field
refused), the portfolio list, filter and details dialog.
The same build by hand on macOS (window placed beside the panel) and Debian
13 (the system places it): everything above works.

2026-12-05, page tracking (D3) with a test program on Windows, macOS and
Debian 13: an eval left pending on one page ended with `ErrPageChanged`
when the next page reported ready, and one pending on a page that followed
a link to a remote site ended as soon as it left (gone at `pagehide`); an
`Emit` sent right after `Navigate` reached the new page; an eval sent while
the remote page was shown got `ErrNoBridge` at once; a call with a circular
argument was rejected. `examples/showcase` checked by hand on all three.
