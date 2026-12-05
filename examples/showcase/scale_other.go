//go:build !windows

package main

// desktopScale is 1 outside Windows: on macOS go-gui's logical pixels
// are the desktop's points, and on Linux the web window's position is
// not set at all.
func desktopScale() float64 { return 1 }
