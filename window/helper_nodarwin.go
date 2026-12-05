//go:build windows || (linux && !android)

package window

import (
	"github.com/crgimenes/glaze"

	"github.com/go-gui-org/go-webview/internal/wire"
)

// platformSetup has nothing to do outside macOS: the engines there handle
// the clipboard keys themselves.
func platformSetup(glaze.WebView, wire.Config) {}
