package main

import (
	"io/fs"
	"testing"

	"github.com/go-gui-org/go-gui/gui"
)

func TestMainViewNoPanic(t *testing.T) {
	w := gui.NewWindow(gui.WindowCfg{State: &App{}, Width: 460, Height: 320})
	_ = mainView(w).GenerateLayout(w)
}

func TestPagesEmbedded(t *testing.T) {
	for _, name := range []string{"index.html", "style.css"} {
		if _, err := fs.Stat(pages, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
