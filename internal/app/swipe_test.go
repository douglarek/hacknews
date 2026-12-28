package app

import (
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/egoist/mygo/ui"
)

// flickShell swipes the feed strip at y=420 from x0 to x1 in six steps and
// lifts the finger, as a reader's thumb does.
func flickShell(tt *ui.Tester, x0, x1 float32) {
	tt.FingerDown(ui.Point{X: x0, Y: 420})
	const steps = 6
	for i := 1; i <= steps; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: x0 + (x1-x0)*float32(i)/steps, Y: 420})
	}
	tt.FingerUp(ui.Point{X: x1, Y: 420})
}

// TestShellSwipeSwitchesFeeds swipes between the first feeds, checks that
// the top tabs follow once a page settles, that the first page does not
// wrap to the last on a swipe back, and that a bottom-bar tap still goes
// straight to a far page without showing the ones in between.
func TestShellSwipeSwitchesFeeds(t *testing.T) {
	a, _, _, stories := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top and new feeds", func() bool {
		return a.feeds[0].model.status.Peek() == feedReady &&
			a.feeds[1].model.status.Peek() == feedReady
	})
	tt.Frame()
	topTitle, newTitle := stories[0].Title, stories[1].Title
	if !tt.HasText(topTitle) || tt.HasText(newTitle) {
		t.Fatalf("before swiping, Top should show and New should be hidden: %v", tt.Texts())
	}
	if a.pages.X() != 0 {
		t.Fatalf("the strip starts at x=%.0f, want 0", a.pages.X())
	}

	flickShell(tt, 340, 50)
	waitFor(t, tt, "swipe left to New", func() bool { return a.tab.Peek() == 1 })
	waitFor(t, tt, "New shown, Top hidden", func() bool {
		return tt.Checked("New") && tt.HasText(newTitle) && !tt.HasText(topTitle)
	})

	flickShell(tt, 50, 340)
	waitFor(t, tt, "swipe right to Top", func() bool { return a.tab.Peek() == 0 })
	waitFor(t, tt, "Top shown, New hidden", func() bool {
		return tt.Checked("Top") && tt.HasText(topTitle) && !tt.HasText(newTitle)
	})

	// There is no page before Top: swiping right again stays there.
	flickShell(tt, 50, 340)
	waitFor(t, tt, "the strip to settle at the start", func() bool {
		return !a.pages.Scrolling() && a.pages.X() == 0
	})
	if a.tab.Peek() != 0 {
		t.Errorf("swiping right at Top moved to %d", a.tab.Peek())
	}

	// A tap on a far destination still jumps there at once.
	if err := tt.Click("Show"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Show selected", func() bool {
		return a.tab.Peek() == 4 && tt.Checked("Show") && !tt.HasText(topTitle)
	})
	if a.pages.X() != a.pages.MaxX() {
		t.Errorf("the strip rests at x=%.0f, want the end %.0f for the fifth page", a.pages.X(), a.pages.MaxX())
	}

	// There is no page after Show either.
	flickShell(tt, 340, 50)
	waitFor(t, tt, "the strip to settle at the end", func() bool {
		return !a.pages.Scrolling() && a.pages.X() == a.pages.MaxX()
	})
	if a.tab.Peek() != 4 {
		t.Errorf("swiping left at Show moved to %d", a.tab.Peek())
	}
}

// TestShellTabFollowsVisiblePage ensures the top tabs change as soon
// as the new page covers most of the viewport, not only after the snap
// animation has come to rest while the finger is still down.
func TestShellTabFollowsVisiblePage(t *testing.T) {
	a, _, _, stories := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top and new feeds", func() bool {
		return a.feeds[0].model.status.Peek() == feedReady &&
			a.feeds[1].model.status.Peek() == feedReady
	})
	tt.Frame()
	topTitle, newTitle := stories[0].Title, stories[1].Title

	tt.FingerDown(ui.Point{X: 340, Y: 420})
	for i := 1; i <= 2; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: 340 - 40*float32(i), Y: 420})
	}
	tt.Frame()
	if a.tab.Peek() != 0 || !tt.Checked("Top") || tt.Checked("New") {
		t.Fatalf("a short drag changed the selected tab early: tab=%d texts=%v", a.tab.Peek(), tt.Texts())
	}

	for i := 3; i <= 6; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: 340 - 40*float32(i), Y: 420})
	}
	tt.Frame()
	if a.tab.Peek() != 1 {
		t.Fatalf("top tabs still select tab %d after the page is mostly New", a.tab.Peek())
	}
	if !tt.Checked("New") || tt.Checked("Top") {
		t.Fatalf("top tabs do not show New while the page is mostly visible: %v", tt.Texts())
	}

	tt.FingerUp(ui.Point{X: 100, Y: 420})
	waitFor(t, tt, "New feed settled", func() bool {
		return tt.Checked("New") && tt.HasText(newTitle) && !tt.HasText(topTitle)
	})
}

// TestShellFeedTabsScrollSelectedIntoView makes the five tabs overflow a
// narrow window and swipes through to the last feed. The selected tab
// must have scrolled into view.
func TestShellFeedTabsScrollSelectedIntoView(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	tt := newShellTester(t, a, 900)
	tt.Resize(280, 900)
	waitFor(t, tt, "top and new feeds", func() bool {
		return a.feeds[0].model.status.Peek() == feedReady &&
			a.feeds[1].model.status.Peek() == feedReady
	})
	tt.Frame()

	for want := 1; want <= 4; want++ {
		flickShell(tt, 230, 50)
		waitFor(t, tt, "next feed", func() bool { return a.tab.Peek() == want })
	}
	waitFor(t, tt, "Show tab in view", func() bool {
		box, ok := tt.Find("Show")
		return ok && box.X >= 0 && box.X+box.W <= 280
	})
	if top, ok := tt.Find("Top"); ok && top.X >= 0 && top.X+top.W <= 280 {
		t.Errorf("tab strip did not scroll; Top is still fully visible at %+v", top)
	}
}

// TestShellSwipeKeepsFeedScroll scrolls Top, swipes through New and Best
// and comes back: the Top feed is still at the place the reader left it,
// and a vertical scroll never moves the strip sideways.
func TestShellSwipeKeepsFeedScroll(t *testing.T) {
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
	tt := newShellTester(t, a, 844)
	waitFor(t, tt, "top and new feeds", func() bool {
		return a.feeds[0].model.status.Peek() == feedReady &&
			a.feeds[1].model.status.Peek() == feedReady
	})
	tt.Frame()

	first := items[ids[0]].Title
	tt.Scroll(ui.Point{X: 195, Y: 400}, 0, 900)
	waitFor(t, tt, "Top scrolled past its first story", func() bool {
		return !tt.HasText(first) && a.tab.Peek() == 0 && a.pages.X() == 0
	})

	flickShell(tt, 340, 50) // Top -> New
	waitFor(t, tt, "swipe to New", func() bool { return a.tab.Peek() == 1 })
	flickShell(tt, 340, 50) // New -> Best
	waitFor(t, tt, "swipe to Best", func() bool { return a.tab.Peek() == 2 })
	flickShell(tt, 50, 340) // Best -> New
	waitFor(t, tt, "swipe back to New", func() bool { return a.tab.Peek() == 1 })
	flickShell(tt, 50, 340) // New -> Top
	waitFor(t, tt, "swipe back to Top", func() bool {
		return a.tab.Peek() == 0 && tt.Checked("Top") && tt.HasText(items[ids[8]].Title) && !tt.HasText(first)
	})
}
