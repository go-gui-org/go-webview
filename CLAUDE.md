# CLAUDE.md

Guidance for AI assistants in this repo. `docs/specs/design.md` records what
was decided and why: read the decision that covers the code before changing
it. go-gui's own rules (its `CLAUDE.md`) apply to code that calls `gui`.

## Commands

```sh
make prepush     # race tests, vet, cross-vet, lint, build: run before a push
make test        # go test ./...
make vet-cross   # vet for macOS, Linux, Windows, Android and web from any host
```

The tests drive both sides of the helper protocol with fakes; no web engine
is needed. A change to what the helper does with the engine (`helper*.go`)
is checked by hand on Windows, macOS and Linux (X11 and Wayland) with
`go run ./examples/hello`. Say which platforms were checked.

## Layout

- Root package `webview`: what every mode shares (`Bridge`, errors). It
  must never import glaze or any engine binding: the planned in-window mode
  (go-gui `docs/specs/go-webview.md`) builds without them.
- `window/`: the separate-window mode. `window.go` is the app side,
  `child.go` the helper's logic, `helper*.go` the glaze glue.
- `internal/wire`: the pipe protocol. `internal/script`: the page side of the
  bridge, shared by all modes.

## Rules

- **Design before code.** A change to the API, the protocol or a decision in
  `design.md` gets a table first: two or three designs, the pick and why,
  what is rejected and why. Then stop for an answer. A bug fix at a known
  site, a test or a doc edit needs no table.
- **No port, ever.** Page content and calls go over the helper's pipes.
- **App callbacks run on go-gui's main thread** through
  `QueueCommand` plus `InvalidateLayout`; QueueCommand alone schedules no
  frame (go-gui#559).
- **The helper runs nothing of the app.** Code reached from `init` in the
  helper must not depend on the app's own `init` or `main`.
- **Code.** No variable shadowing. Minimal diffs, no drive-by edits.
- **Docs.** Go quoted in a guide is a `doc:snippet` region pinned by
  `snippet_test.go`. Every user-facing change gets a `CHANGELOG.md` entry
  under `## [Unreleased]` in the same change.
- Plain words in docs, comments, issues and PRs.
