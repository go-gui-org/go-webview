//go:build darwin && !ios

package window

import (
	"log"

	"github.com/crgimenes/glaze"
	"github.com/crgimenes/glaze/menu"
	"github.com/ebitengine/purego/objc"

	"github.com/go-gui-org/go-webview/internal/wire"
)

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
