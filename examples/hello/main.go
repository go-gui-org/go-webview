// hello opens a native web window next to a go-gui window. The page comes
// from files embedded in the binary, served from app:// without a port, and
// talks to Go through window.gogui.
package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"

	"github.com/go-gui-org/go-gui/gui"
	"github.com/go-gui-org/go-gui/gui/backend"
	webview "github.com/go-gui-org/go-webview"
	"github.com/go-gui-org/go-webview/window"
)

//go:embed ui
var uiFS embed.FS

// pages is the ui folder as the root of app://local/.
var pages = mustSub(uiFS, "ui")

// App is the go-gui window's state.
type App struct {
	Web      *window.Window // nil while no web window is open
	Status   string
	Draft    string
	FromPage string
}

func main() {
	w := gui.NewWindow(gui.WindowCfg{
		State:  &App{Status: "No web window."},
		Title:  "go-webview hello",
		Width:  460,
		Height: 320,
		OnInit: func(w *gui.Window) { w.SetView(mainView) },
	})
	backend.Run(w)
}

// doc:snippet-begin open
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

// doc:snippet-end open

func mainView(w *gui.Window) gui.View {
	theme := gui.CurrentTheme()
	app := gui.State[App](w)
	fromPage := app.FromPage
	if fromPage == "" {
		fromPage = "(nothing yet)"
	}
	return gui.Column(gui.ContainerCfg{
		Sizing:     gui.FillFill,
		Padding:    theme.PaddingLarge,
		SizeBorder: gui.NoBorder,
		Content: []gui.View{
			gui.Text(gui.TextCfg{Text: app.Status, TextStyle: theme.TextStyleSecondary}),
			gui.Row(gui.ContainerCfg{
				Padding:    gui.PaddingNone,
				SizeBorder: gui.NoBorder,
				Content: []gui.View{
					gui.Button(gui.ButtonCfg{
						ID:       "open",
						Disabled: app.Web != nil,
						Content:  []gui.View{gui.Text(gui.TextCfg{Text: "Open web window"})},
						OnClick: func(ctx gui.EventCtx) {
							openWeb(ctx.Window)
							ctx.Consume()
						},
					}),
					gui.Button(gui.ButtonCfg{
						ID:       "close",
						Disabled: app.Web == nil,
						Content:  []gui.View{gui.Text(gui.TextCfg{Text: "Close it"})},
						OnClick: func(ctx gui.EventCtx) {
							gui.State[App](ctx.Window).Web.Close()
							ctx.Consume()
						},
					}),
				},
			}),
			gui.Input(gui.InputCfg{
				ID:          "draft",
				Text:        app.Draft,
				Placeholder: "Message for the page",
				Sizing:      gui.FillFit,
				OnTextChanged: func(s string, ctx gui.EventCtx) {
					gui.State[App](ctx.Window).Draft = s
					ctx.Consume()
				},
			}),
			gui.Button(gui.ButtonCfg{
				ID:       "send",
				Disabled: app.Web == nil,
				Content:  []gui.View{gui.Text(gui.TextCfg{Text: "Send to page"})},
				OnClick: func(ctx gui.EventCtx) {
					a := gui.State[App](ctx.Window)
					if err := a.Web.Emit("message", a.Draft); err != nil {
						a.Status = err.Error()
					}
					ctx.Consume()
				},
			}),
			gui.Text(gui.TextCfg{Text: "From the page: " + fromPage}),
		},
	})
}

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		log.Fatal(err)
	}
	return sub
}
