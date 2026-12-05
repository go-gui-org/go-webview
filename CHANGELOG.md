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
