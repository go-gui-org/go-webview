// showcase opens a Bootstrap site in a web window beside a go-gui window.
// The site has two pages, a landing page and a portfolio. Both the page's
// own links and the go-gui window switch between them; the page reports
// which one it shows. The go-gui window also changes the page's colour
// mode and sends it messages, and the page's forms send their input to Go
// through the bridge.
package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/go-gui-org/go-gui/gui"
	"github.com/go-gui-org/go-gui/gui/backend"
	webview "github.com/go-gui-org/go-webview"
	"github.com/go-gui-org/go-webview/window"
)

//go:embed ui
var uiFS embed.FS

// pages is the ui folder as the root of app://local/.
var pages = mustSub(uiFS, "ui")

// The two pages, by the name each page reports.
const (
	pageLanding   = "landing"
	pagePortfolio = "portfolio"
)

var pageURLs = map[string]string{
	pageLanding:   window.DefaultURL,
	pagePortfolio: window.DefaultURL + "portfolio.html",
}

// Sizes of the two windows, in go-gui's logical pixels, and the gap
// between them.
const (
	panelWidth  = 380
	panelHeight = 600
	webWidth    = 1100
	webHeight   = 760
	windowGap   = 16
	inboxSize   = 5
)

// App is the go-gui window's state.
type App struct {
	Web      *window.Window // nil while no web window is open
	Status   string
	Page     string // the page the web window reports, "" before it does
	DarkPage bool
	Draft    string
	Inbox    []string // messages from the page, newest first
}

func main() {
	w := gui.NewWindow(gui.WindowCfg{
		State:  &App{Status: "No web window."},
		Title:  "go-webview showcase",
		Width:  panelWidth,
		Height: panelHeight,
		OnInit: func(w *gui.Window) { w.SetView(mainView) },
	})
	backend.Run(w)
}

// openWeb opens the web window to the right of the go-gui window.
// Handlers and OnClose run on go-gui's main thread, so they change the
// window's state directly.
func openWeb(w *gui.Window) {
	app := gui.State[App](w)
	web, err := window.Open(w, window.Cfg{
		Title:    "go-webview showcase",
		Handler:  siteHandler(),
		Bridge:   newBridge(app),
		Width:    webWidth,
		Height:   webHeight,
		Position: besideWindow(w),
		OnClose: func(w *gui.Window, err error) {
			app := gui.State[App](w)
			app.Web, app.Page = nil, ""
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

// doc:snippet-begin beside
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

// doc:snippet-end beside

// siteHandler serves the embedded site plus one generated cover picture
// per repository.
func siteHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(pages))
	mux.HandleFunc("GET /cover/{file}", serveCover)
	return mux
}

// newBridge answers the pages' calls.
func newBridge(app *App) *webview.Bridge {
	var b webview.Bridge

	// A page calls "page" once it has loaded, with its name. The answer
	// carries the colour mode, so a page loaded later starts in it.
	b.Handle("page", func(args json.RawMessage) (any, error) {
		var name string
		if err := json.Unmarshal(args, &name); err != nil {
			return nil, err
		}
		if _, known := pageURLs[name]; !known {
			return nil, fmt.Errorf("unknown page %q", name)
		}
		app.Page = name
		return map[string]string{"theme": themeName(app.DarkPage)}, nil
	})

	b.Handle("repos", func(json.RawMessage) (any, error) {
		return repos, nil
	})

	// The landing page's contact form. Empty fields are refused, so the
	// page shows how an error from Go arrives.
	b.Handle("contact", func(args json.RawMessage) (any, error) {
		var msg struct{ Name, Message string }
		if err := json.Unmarshal(args, &msg); err != nil {
			return nil, err
		}
		msg.Name, msg.Message = strings.TrimSpace(msg.Name), strings.TrimSpace(msg.Message)
		if msg.Name == "" || msg.Message == "" {
			return nil, errors.New("go-gui needs a name and a message")
		}
		addInbox(app, msg.Name+": "+msg.Message)
		return "Thanks, " + msg.Name + ". go-gui got your message.", nil
	})

	return &b
}

// navigate shows page in the web window.
func navigate(w *gui.Window, page string) {
	if app := gui.State[App](w); app.Web != nil {
		app.Web.Navigate(pageURLs[page])
	}
}

// setDarkPage switches the page's colour mode now and for pages loaded
// later.
func setDarkPage(w *gui.Window, dark bool) {
	app := gui.State[App](w)
	app.DarkPage = dark
	if app.Web == nil {
		return
	}
	if err := app.Web.Emit("theme", themeName(dark)); err != nil {
		app.Status = err.Error()
	}
}

// sendToast shows the draft as a toast on the page.
func sendToast(w *gui.Window) {
	app := gui.State[App](w)
	if app.Web == nil || strings.TrimSpace(app.Draft) == "" {
		return
	}
	if err := app.Web.Emit("toast", app.Draft); err != nil {
		app.Status = err.Error()
		return
	}
	app.Draft = ""
}

func addInbox(app *App, line string) {
	app.Inbox = append([]string{line}, app.Inbox...)
	if len(app.Inbox) > inboxSize {
		app.Inbox = app.Inbox[:inboxSize]
	}
}

func themeName(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		log.Fatal(err)
	}
	return sub
}
