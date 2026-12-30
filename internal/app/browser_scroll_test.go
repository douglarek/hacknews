package app

import (
	"strings"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBrowserScrollMessagesDecode(t *testing.T) {
	marker := browserScrollMarker()
	if got := browserScrollDirection(marker+"down", marker); got != browserScrollDown {
		t.Errorf("down message decoded as %d", got)
	}
	if got := browserScrollDirection(marker+"up", marker); got != browserScrollUp {
		t.Errorf("up message decoded as %d", got)
	}
	if got := browserScrollDirection("down", marker); got != 0 {
		t.Errorf("a page's own console message decoded as %d", got)
	}
	if script := browserScrollScript(marker); !strings.Contains(script, marker) {
		t.Error("the scroll script does not report with the visit's marker")
	}
}

func TestBrowserSourceFollowsPageScroll(t *testing.T) {
	a := &App{}
	scroll := ui.NewSignal(browserScrollEvent{})
	source := &linkSource{
		kind:       linkSourceStory,
		author:     "douglarek",
		title:      "Feed story about links",
		domain:     "example.com",
		points:     123,
		comments:   45,
		shareURL:   "https://example.com/feed-story",
		shareTitle: "Feed story about links",
	}
	tt := ui.NewTester(func() {
		a.browserPageContent(source, scroll, func() string { return "example.com" }, func() {}, func() {}, func() {}, func() {}, nil, func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	}, 390, 700)
	tt.Frame()
	if !tt.HasText(locales.BrowserBackToDiscussion()) {
		t.Fatalf("the source sheet did not start open: %v", tt.Texts())
	}

	scroll.Set(browserScrollEvent{direction: browserScrollDown, seq: 1})
	tt.Advance(time.Second)
	if tt.HasText(locales.BrowserBackToDiscussion()) || tt.HasText("Feed story about links") {
		t.Errorf("scrolling the page down left the source showing: %v", tt.Texts())
	}
	if !tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("scrolling the page down removed the handle: %v", tt.Texts())
	}

	scroll.Set(browserScrollEvent{direction: browserScrollUp, seq: 2})
	tt.Advance(2 * time.Second)
	if !tt.HasText(locales.BrowserBackToDiscussion()) || !tt.HasText("Feed story about links") {
		t.Errorf("scrolling the page up did not bring the source back: %v", tt.Texts())
	}
}
