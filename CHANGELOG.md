# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Changed

- **go-gui v0.102.0 is now required.** This release of go-gui has breaking
  changes. An app that takes this module also gets that go-gui version, so read
  its changelog before you update. The API of go-webview does not change.

### Fixed

- **Which `init` functions the helper skips.** The docs said that none of
  the app's `init` functions run in the helper. Only the `main` package's
  `init` functions and `main` are certain not to: other packages' `init`
  functions can run first, because Go initializes packages in import-path
  order. The README, the `window` package doc and `design.md` now say so,
  and say to keep work such as a single-instance lock in `main`. Behaviour
  does not change.

## [v0.1.0] - 2026-12-06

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

### Fixed

- **Go's scripts follow the page.** An `Emit` or `Eval` sent right after
  `Navigate` now waits for the new page instead of reaching the page being
  left; if that page never loads, it is dropped, not run on the old page.
  Emits that arrive before a page's listeners are set wait for them. An
  `Eval` whose page changes before it answers now ends with the new
  `webview.ErrPageChanged` instead of waiting until the window closes, and
  one sent while no `app://` page is shown gets `webview.ErrNoBridge` at
  once, on Windows too.
  Waiting scripts are capped: in the helper by bytes and number, in the
  page by number.
- **`Close` cannot hang.** It no longer waits for the helper to read its
  pipe, and a helper that stopped reading is killed after three seconds.
- **`app://` requests end.** A request's context now ends when the helper
  stops waiting for it (30 seconds) and when the window ends, so a handler
  that watches it cannot outlive the window.
- **A `gogui.call` that cannot be sent rejects.** An argument that is not
  JSON, a missing native bridge, or a native send that fails later used to
  leave the promise pending for good.

### Security

- **Only the app's own pages reach the bridge.** Before, a remote iframe in
  an `app://` page (macOS, Linux) or a remote page the window had moved to
  (Windows) could call the app's handlers, and a remote page could catch
  Go's replies, events and `Eval` scripts. Now every message from the page
  carries a bearer token that only `app://` pages get, and every script Go sends
  runs only while an `app://` page is shown. In a window opened on an
  `app://` page, an `Eval` without a result no longer runs on other pages.
