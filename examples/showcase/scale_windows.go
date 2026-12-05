package main

import "syscall"

var getDpiForSystem = syscall.NewLazyDLL("user32.dll").NewProc("GetDpiForSystem")

// desktopScale is how many desktop pixels one of go-gui's logical pixels
// takes on Windows: the system DPI over 96. go-gui reports its window's
// position in physical pixels but its size in logical ones. With several
// monitors of different DPI this is the primary monitor's scale.
func desktopScale() float64 {
	if getDpiForSystem.Find() != nil {
		return 1
	}
	if dpi, _, _ := getDpiForSystem.Call(); dpi != 0 {
		return float64(dpi) / 96
	}
	return 1
}
