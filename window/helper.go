//go:build windows || (darwin && !ios) || (linux && !android)

package window

import (
	"errors"
	"log"
	"net/http"
	"os"

	"github.com/crgimenes/glaze"

	"github.com/go-gui-org/go-webview/internal/script"
	"github.com/go-gui-org/go-webview/internal/wire"
)

const supported = true

// init is the helper's entry point. In the helper copy of the binary it
// runs the web window and exits, before the app's main starts. On the main
// goroutine during init the runtime holds the main OS thread, which AppKit
// needs on macOS.
func init() {
	if os.Getenv(envHelper) != "1" {
		return
	}
	os.Exit(runHelper())
}

// runHelper shows one web window until it closes and returns the exit
// code.
func runHelper() int {
	_ = os.Unsetenv(envHelper)
	// stdout carries the protocol. Anything else in this process that
	// prints through os.Stdout goes to stderr instead.
	proto := os.Stdout
	os.Stdout = os.Stderr
	log.SetOutput(os.Stderr)
	log.SetPrefix("go-webview helper: ")

	out := wire.NewWriter(proto)
	in := wire.NewReader(os.Stdin)
	first, err := in.Next()
	if err != nil || first.Op != wire.OpInit || first.Config == nil {
		log.Printf("no init message from the app: %v", err)
		return 2
	}
	c := newChild(out, *first.Config)
	wv, err := newWebView(c)
	if err != nil {
		_ = out.Send(wire.Msg{Op: wire.OpError, Err: err.Error()})
		return 1
	}
	c.eng = wv
	platformSetup(wv, c.cfg)
	_ = out.Send(wire.Msg{Op: wire.OpOpened})
	go c.readParent(in)
	wv.Run()
	wv.Destroy()
	_ = out.Send(wire.Msg{Op: wire.OpClosed})
	return 0
}

// newWebView makes the glaze window: app:// answered by the app, the
// bridge on app:// pages only, then the first page.
func newWebView(c *child) (glaze.WebView, error) {
	var wv glaze.WebView
	opts := glaze.Options{
		Debug:       c.cfg.Debug,
		NoBridge:    !c.cfg.Bridge,
		OnURLChange: c.urlChanged,
		OnClose: func() {
			if wv != nil {
				wv.Terminate()
			}
		},
		SchemeHandlers: map[string]glaze.SchemeHandler{
			"app": func(r *glaze.SchemeRequest) *glaze.SchemeResponse {
				status, mime, body := c.request(r.URL)
				if status < http.StatusOK || status > 299 {
					return nil // glaze answers "not found"
				}
				return &glaze.SchemeResponse{Body: body, MIMEType: mime}
			},
		},
	}
	var err error
	wv, err = glaze.NewWithOptions(opts)
	if err != nil {
		return nil, err
	}
	if wv == nil {
		return nil, errors.New("glaze made no web view")
	}
	wv.SetTitle(c.cfg.Title)
	wv.SetSize(c.cfg.Width, c.cfg.Height, glaze.HintNone)
	if c.cfg.Bridge {
		if err = wv.Bind(postName, c.fromPage); err != nil {
			wv.Destroy()
			return nil, err
		}
		wv.Init(script.Bridge(postName))
	}
	wv.Navigate(c.cfg.URL)
	return wv, nil
}
