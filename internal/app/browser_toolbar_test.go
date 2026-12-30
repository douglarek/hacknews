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
				func() {}, func() {}, func() {}, func() {}, nil,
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

func TestBrowserReloadShowsProgress(t *testing.T) {
	loading := ui.NewSignal(false)
	reloads := 0
	a := &App{}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Box().Style(s.Grow(1))
			a.browserToolbar(
				func() string { return "github.com" },
				func() {}, func() {}, func() { reloads++ }, func() {}, loading.Get,
			)
		})
	}, 390, 120)

	if err := tt.Click(locales.ActionReload()); err != nil {
		t.Fatal(err)
	}
	if reloads != 1 {
		t.Fatalf("clicking reload ran %d times, want 1", reloads)
	}
	loading.Set(true)
	tt.Frame()
	info, ok := tt.AccessNamed(locales.ActionReload())
	if !ok || !info.Disabled {
		t.Errorf("the reload button is not disabled while loading: %+v, found %v", info, ok)
	}
	_ = tt.Click(locales.ActionReload())
	if reloads != 1 {
		t.Errorf("tapping reload while loading ran it again: %d", reloads)
	}
	loading.Set(false)
	tt.Frame()
	if info, ok := tt.AccessNamed(locales.ActionReload()); !ok || info.Disabled {
		t.Errorf("the reload button stayed disabled after loading: %+v, found %v", info, ok)
	}
}
