# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- **Web windows for go-gui apps (go-gui#1179).** `window.Open` shows a
  native web window next to a go-gui window, on Windows, macOS and Linux (X11
  and Wayland). The page is served from `app://` by the app's
  `http.Handler`, with no port opened. Pages call Go with `gogui.call`,
  answered by a `webview.Bridge` whose handlers run on go-gui's main thread;
  Go reaches the page with `Emit` and `Eval`. Each window runs in a helper
  process that the package starts from the app's own binary and that takes
  over in `init`, so the app needs no setup code and the helper never runs
  the app's `main`.
- **Start position for web windows.** `window.Cfg.Position` opens the web
  window with its content area's top-left corner at a given point, in the
  desktop units `gui.Window.Position` reports, so an app can put it beside
  its go-gui window instead of over it. A placed window that would run past
  the right or bottom edge of its screen is made smaller to fit. Windows and
  macOS; Linux ignores it, because GTK 4 cannot place a window. On Windows
  the helper is now DPI-aware per monitor, like go-gui itself: pages are
  sharp at display scales above 100 %, and `Width` and `Height` are logical
  pixels there too.
- **`examples/showcase`.** A two-page Bootstrap site (a landing page and a
  portfolio of the go-gui-org repositories) beside a go-gui control panel.
  Both the page's links and the panel switch pages, and the page reports
  which one it shows; the panel changes the page's colour mode and sends it
  toasts; the page loads its list and sends a contact form through the
  bridge. Bootstrap and Bootstrap Icons (MIT) are served from the binary
  over `app://`.

### Security

- **Only the app's own pages reach the bridge.** Before, a remote iframe in
  an `app://` page (macOS, Linux) or a remote page the window had moved to
  (Windows) could call the app's handlers, and a remote page could catch
  Go's replies, events and `Eval` scripts. Now every message from the page
  carries a bearer token that only `app://` pages get, and every script Go sends
  runs only while an `app://` page is shown. In a window opened on an
  `app://` page, an `Eval` without a result no longer runs on other pages.
