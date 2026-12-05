//go:build windows

package window

import (
	"syscall"
	"unsafe"

	"github.com/crgimenes/glaze"

	"github.com/go-gui-org/go-webview/internal/wire"
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	pSetDpiAwareness = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForWindow = user32.NewProc("GetDpiForWindow")
	pGetWindowRect   = user32.NewProc("GetWindowRect")
	pClientToScreen  = user32.NewProc("ClientToScreen")
	pSetWindowPos    = user32.NewProc("SetWindowPos")
	pMonitorFromWin  = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo  = user32.NewProc("GetMonitorInfoW")
)

const (
	dpiPerMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	defaultDPI      = 96
	// SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE
	swpMoveOnly = 0x0001 | 0x0004 | 0x0010
	// SWP_NOMOVE | SWP_NOZORDER | SWP_NOACTIVATE
	swpSizeOnly        = 0x0002 | 0x0004 | 0x0010
	monitorDefaultNear = 2 // MONITOR_DEFAULTTONEAREST
)

type rectW struct{ left, top, right, bottom int32 }

type pointW struct{ x, y int32 }

type monitorInfoW struct {
	size    uint32
	monitor rectW
	work    rectW
	flags   uint32
}

// beforeWindow makes the helper DPI-aware per monitor, as go-gui makes
// the app. Otherwise Windows scales the whole web window as a bitmap,
// which blurs the page, and the helper's coordinates would not be the
// physical pixels gui.Window.Position reports. It must run before the
// first window exists. It fails harmlessly where the binary's manifest
// already set an awareness, and before Windows 10 1703.
func beforeWindow() {
	if pSetDpiAwareness.Find() == nil {
		_, _, _ = pSetDpiAwareness.Call(dpiPerMonitorV2)
	}
}

// platformSetup has nothing to do on Windows: WebView2 handles the
// clipboard keys itself.
func platformSetup(glaze.WebView, wire.Config) {}

// sizeAndPlace moves the window, then sizes it. glaze creates the window
// hidden and shows it in SetSize, so it never appears at the OS's spot
// first, and the size uses the DPI of the monitor it lands on.
func sizeAndPlace(wv glaze.WebView, cfg wire.Config) {
	hwnd := uintptr(wv.Window())
	if p := cfg.Position; p != nil {
		moveClient(hwnd, p.X, p.Y)
	}
	dpi := defaultDPI
	if pGetDpiForWindow.Find() == nil {
		if d, _, _ := pGetDpiForWindow.Call(hwnd); d != 0 {
			dpi = int(d)
		}
	}
	wv.SetSize(cfg.Width*dpi/defaultDPI, cfg.Height*dpi/defaultDPI, glaze.HintNone)
	if cfg.Position != nil {
		fitWorkArea(hwnd)
	}
}

// fitWorkArea shrinks a placed window that runs past the right or bottom
// edge of its monitor's work area, so its frame buttons stay reachable.
// It runs before the message loop, so the window never paints at the
// larger size.
func fitWorkArea(hwnd uintptr) {
	mon, _, _ := pMonitorFromWin.Call(hwnd, monitorDefaultNear)
	info := monitorInfoW{size: uint32(unsafe.Sizeof(monitorInfoW{}))}
	if ok, _, _ := pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&info))); ok == 0 { // #nosec G103 -- Win32 out-param
		return
	}
	var outer rectW
	_, _, _ = pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&outer))) // #nosec G103 -- Win32 out-param
	w := min(outer.right, info.work.right) - outer.left
	h := min(outer.bottom, info.work.bottom) - outer.top
	if w <= 0 || h <= 0 || (w == outer.right-outer.left && h == outer.bottom-outer.top) {
		return
	}
	_, _, _ = pSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(w), uintptr(h), swpSizeOnly)
}

// moveClient puts the client area's top-left corner at x, y in physical
// desktop pixels, as go-gui's own window does.
func moveClient(hwnd uintptr, x, y int) {
	var outer rectW
	var origin pointW
	_, _, _ = pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&outer)))   // #nosec G103 -- Win32 out-param
	_, _, _ = pClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))) // #nosec G103 -- Win32 out-param
	fx := int32(x) + outer.left - origin.x                                 // #nosec G115 -- desktop coordinates
	fy := int32(y) + outer.top - origin.y                                  // #nosec G115 -- desktop coordinates
	_, _, _ = pSetWindowPos.Call(hwnd, 0, uintptr(fx), uintptr(fy), 0, 0, swpMoveOnly)
}
