package app

import (
	"testing"

	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBrowserToolbarKeepsURLPillCompact(t *testing.T) {
	a := &App{}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Box().Style(s.Grow(1))
			a.browserToolbar(
				func() string { return "github.com" },
				func() {}, func() {}, func() {}, func() {},
			)
		})
	}, 390, 120)

	menu, ok := tt.Find(locales.BrowserMoreActions())
	if !ok {
		t.Fatal("the URL menu button is not findable")
	}
	reload, ok := tt.Find(locales.ActionReload())
	if !ok {
		t.Fatal("the reload button is not findable")
	}
	menuRight := menu.X + menu.W
	if gap := reload.X - menuRight; gap < 60 {
		t.Errorf("the URL pill spans the toolbar instead of hugging its domain: menu ends at %.1f, reload starts at %.1f", menuRight, reload.X)
	}
}
