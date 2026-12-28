package app

import (
	"testing"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestFeedBackToTopButton(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	_, tab, tt := newFeedTester(t, api, hn.FeedTop, 844)
	waitFor(t, tt, "first page", func() bool { return tab.model.status.Peek() == feedReady })
	tt.Frame()

	label := locales.ActionBackToTop()
	if tt.HasText(label) {
		t.Fatalf("back-to-top button shows at the top: %v", tt.Texts())
	}
	tt.Scroll(ui.Point{X: 195, Y: 400}, 0, 1200)
	waitFor(t, tt, "back-to-top button after scrolling", func() bool {
		return tt.HasText(label)
	})
	if tab.scroll.Y() <= backToTopAfter {
		t.Fatalf("feed scrolled to %.0f DIP, want past %d", tab.scroll.Y(), backToTopAfter)
	}

	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "feed back at its top", func() bool { return tab.scroll.Y() == 0 })
	waitFor(t, tt, "back-to-top button to hide", func() bool { return !tt.HasText(label) })
	if !tt.HasText(items[ids[0]].Title) {
		t.Errorf("first story is not back in view: %v", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestShellFeedBackToTopSurvivesTabSwitch(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	api.addFeed(hn.FeedNew, ids[10:]...)
	a := newTestApp(api)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
	})
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top and new feeds", func() bool {
		return a.feeds[0].model.status.Peek() == feedReady &&
			a.feeds[1].model.status.Peek() == feedReady
	})
	tt.Frame()

	label := locales.ActionBackToTop()
	tt.Scroll(ui.Point{X: 195, Y: 500}, 0, 1200)
	waitFor(t, tt, "Top back-to-top button", func() bool { return tt.HasText(label) })
	if err := tt.Click("New"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "New selected", func() bool { return a.tab.Peek() == 1 })
	if tt.HasText(label) {
		t.Errorf("New tab at its top shows the back-to-top button: %v", tt.Texts())
	}

	if err := tt.Click("Top"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Top selected again", func() bool {
		return a.tab.Peek() == 0 && tt.HasText(label)
	})
	if a.feeds[0].scroll.Y() <= backToTopAfter {
		t.Fatalf("Top feed lost its scroll position: %.0f DIP", a.feeds[0].scroll.Y())
	}

	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Top feed back at its top", func() bool {
		return a.feeds[0].scroll.Y() == 0 && !tt.HasText(label)
	})
}
