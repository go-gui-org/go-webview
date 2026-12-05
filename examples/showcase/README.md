# showcase

A go-gui control panel beside a web window that shows a two-page site built
with Bootstrap: a landing page and a portfolio of the go-gui-org
repositories. The texts are placeholders.

```sh
go run ./examples/showcase
```

What it shows:

- **Placement.** The web window opens right of the panel, top edges level,
  through `window.Cfg.Position` (Windows and macOS; Linux lets the system
  place it).
- **A normal site over `app://`.** Bootstrap's CSS and JavaScript, its icon
  font and the pages come from the binary through one `http.Handler`. The
  cover pictures are made by the handler on request.
- **Switching pages.** The page's own links and the panel's Landing and
  Portfolio buttons both switch pages. Each page tells Go its name through
  `gogui.call("page")`, and the panel shows it.
- **Go to page.** The panel's Dark page switch and Send toast button reach
  the page with `Emit`. The colour mode carries over to the next page.
- **Page to Go.** The portfolio loads its list with `gogui.call("repos")`.
  The contact form on the landing page sends its fields with
  `gogui.call("contact")`; the message appears in the panel, and an empty
  field is refused with an error the page shows.

Links between pages use `./` instead of `index.html`, because
`http.FileServer` redirects `/index.html` to `/` and go-webview does not
follow redirects.

## Third-party files

`ui/vendor/` holds unchanged copies from npm, each with its MIT license:

| Folder             | Package                  |
| ------------------ | ------------------------ |
| `bootstrap/`       | `bootstrap` 5.3.9        |
| `bootstrap-icons/` | `bootstrap-icons` 1.13.2 |
