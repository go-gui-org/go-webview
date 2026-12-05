//go:build darwin && !ios

package window

import (
	"log"

	"github.com/crgimenes/glaze"
	"github.com/crgimenes/glaze/menu"
	"github.com/ebitengine/purego/objc"

	"github.com/go-gui-org/go-webview/internal/wire"
)

// beforeWindow has nothing to set up on macOS.
func beforeWindow() {}

// nsPoint and nsRect are AppKit's NSPoint and NSRect.
type nsPoint struct{ X, Y float64 }

type nsRect struct{ X, Y, W, H float64 }

// sizeAndPlace sizes the window, then moves it: glaze's SetSize centres
// the window, so the move has to come after. Both run on the main thread
// before the run loop draws, so the window never shows at the centre.
// The point is the content area's top-left corner in y-down desktop
// points, the formula go-gui uses for its own window.
func sizeAndPlace(wv glaze.WebView, cfg wire.Config) {
	wv.SetSize(cfg.Width, cfg.Height, glaze.HintNone)
	p := cfg.Position
	if p == nil {
		return
	}
	win := objc.ID(uintptr(wv.Window()))
	frame := objc.Send[nsRect](win, objc.RegisterName("frame"))
	content := objc.Send[nsRect](win, objc.RegisterName("contentRectForFrameRect:"), frame)
	titlebar := (frame.Y + frame.H) - (content.Y + content.H)
	screens := objc.ID(objc.GetClass("NSScreen")).Send(objc.RegisterName("screens"))
	first := screens.Send(objc.RegisterName("firstObject"))
	desktopHeight := objc.Send[nsRect](first, objc.RegisterName("frame")).H
	win.Send(objc.RegisterName("setFrameTopLeftPoint:"),
		nsPoint{float64(p.X), desktopHeight - float64(p.Y) + titlebar})
	fitVisibleFrame(win)
}

// fitVisibleFrame shrinks a placed window that runs past the right or
// bottom edge of its screen's visible area (the part without the menu
// bar and the Dock), keeping its top-left corner where it is.
func fitVisibleFrame(win objc.ID) {
	screen := win.Send(objc.RegisterName("screen"))
	if screen == 0 {
		return
	}
	vis := objc.Send[nsRect](screen, objc.RegisterName("visibleFrame"))
	f := objc.Send[nsRect](win, objc.RegisterName("frame"))
	top := f.Y + f.H
	w := min(f.X+f.W, vis.X+vis.W) - f.X
	bottom := max(f.Y, vis.Y)
	if w <= 0 || top <= bottom || (w == f.W && bottom == f.Y) {
		return
	}
	win.Send(objc.RegisterName("setFrame:display:"), nsRect{f.X, bottom, w, top - bottom}, false)
}

// platformSetup gives the helper a menu bar of its own. Without Edit items
// wired to copy:, paste: and the rest, Cmd+C, Cmd+V and Cmd+X have no route
// into a WKWebView. Close and Quit end only the web window; the app keeps
// running.
func platformSetup(wv glaze.WebView, cfg wire.Config) {
	_, err := menu.Set([]menu.Item{
		{Title: "App", Submenu: []menu.Item{
			{Title: "Close Window", Shortcut: "cmd+w", OnClick: wv.Terminate},
			{Title: "Quit Window", Shortcut: "cmd+q", OnClick: wv.Terminate},
		}},
		{Title: "Edit", Submenu: []menu.Item{
			{Title: "Undo", Shortcut: "cmd+z", Selector: "undo:"},
			{Title: "Redo", Shortcut: "cmd+shift+z", Selector: "redo:"},
			{Separator: true},
			{Title: "Cut", Shortcut: "cmd+x", Selector: "cut:"},
			{Title: "Copy", Shortcut: "cmd+c", Selector: "copy:"},
			{Title: "Paste", Shortcut: "cmd+v", Selector: "paste:"},
			{Title: "Select All", Shortcut: "cmd+a", Selector: "selectAll:"},
		}},
	}, menu.Options{})
	if err != nil {
		log.Printf("menu: %v", err)
	}
	if cfg.Accessory {
		app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
		app.Send(objc.RegisterName("setActivationPolicy:"), 1) // NSApplicationActivationPolicyAccessory
		app.Send(objc.RegisterName("activateIgnoringOtherApps:"), true)
	}
}
