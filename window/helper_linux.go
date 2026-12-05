//go:build linux && !android

package window

import (
	"github.com/crgimenes/glaze"

	"github.com/go-gui-org/go-webview/internal/wire"
)

// beforeWindow has nothing to set up on Linux.
func beforeWindow() {}

// platformSetup has nothing to do on Linux: the engine handles the
// clipboard keys itself.
func platformSetup(glaze.WebView, wire.Config) {}

// sizeAndPlace sizes the window. cfg.Position is ignored: GTK 4 has no
// call that moves a window, and on Wayland no app may place one.
func sizeAndPlace(wv glaze.WebView, cfg wire.Config) {
	wv.SetSize(cfg.Width, cfg.Height, glaze.HintNone)
}
