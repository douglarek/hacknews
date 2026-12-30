package app

import (
	"math"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

// shellFixture gives the shell a story with comments on Top, a second
// story on New, and no stories on the other three destinations.
func shellFixture(t *testing.T) (*App, *fakeAPI, hn.Item, []hn.Item) {
	t.Helper()
	story, thread := threadFixture()
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(story)
	api.addItems(sliceValues(thread)...)
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, story.ID, ids[0])
	api.addFeed(hn.FeedNew, ids[2])
	a := newTestApp(api)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
		a.account.Close()
	})
	return a, api, story, []hn.Item{items[ids[0]], items[ids[2]]}
}

func newShellTester(t *testing.T, a *App, height float32) *ui.Tester {
	t.Helper()
	return ui.NewTester(func() { a.shellView() }, 390, height)
}

func settleRoute(tt *ui.Tester) {
	tt.Advance(time.Second)
}

func TestShellHasTopFeedTabsAndAccountEntry(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()

	for _, tab := range []string{"Top", "New", "Best", "Ask", "Show"} {
		if !tt.HasText(tab) {
			t.Errorf("feed header has no %q tab: %v", tab, tt.Texts())
		}
	}
	if !tt.HasText("Account") {
		t.Errorf("feed header has no account entry: %v", tt.Texts())
	}
	if tt.HasText("Hacknews") {
		t.Errorf("feed root still renders an app bar: %v", tt.Texts())
	}
	if !tt.HasText(story.Title) {
		t.Errorf("top feed missing %q: %v", story.Title, tt.Texts())
	}
	if !tt.Checked("Top") || tt.Checked("New") {
		t.Errorf("selected tabs: Top=%v New=%v", tt.Checked("Top"), tt.Checked("New"))
	}
	top, ok := tt.Find("Top")
	if !ok {
		t.Fatal("Top tab is not findable")
	}
	if top.Y >= 450 {
		t.Errorf("Top tab is not in the top header: %+v", top)
	}
	boxes := make([]ui.Rect, 0, 5)
	for _, tab := range []string{"Top", "New", "Best", "Ask", "Show"} {
		box, ok := tt.Find(tab)
		if !ok {
			t.Fatalf("%s tab is not findable", tab)
		}
		boxes = append(boxes, box)
	}
	for i := 1; i+1 < len(boxes); i++ {
		left := boxes[i].X - (boxes[i-1].X + boxes[i-1].W)
		right := boxes[i+1].X - (boxes[i].X + boxes[i].W)
		if math.Abs(float64(left-right)) > 0.5 {
			t.Errorf("feed tabs are not evenly spaced: %.1f DIP before %s, %.1f after", left, []string{"Top", "New", "Best", "Ask", "Show"}[i], right)
		}
	}
	account, ok := tt.Find("Account")
	if !ok {
		t.Fatal("Account entry is not findable")
	}
	if gap := account.X - (boxes[len(boxes)-1].X + boxes[len(boxes)-1].W); gap > 8 {
		t.Errorf("account entry is %.1f DIP from the last feed tab, want it near the tabs", gap)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestShellSwitchesTabsAndKeepsFeeds(t *testing.T) {
	a, _, _, stories := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "feeds", func() bool {
		return a.feeds[0].model.status.Peek() == feedReady && a.feeds[1].model.status.Peek() == feedReady
	})
	tt.Frame()

	if err := tt.Click("New"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Checked("New") || tt.Checked("Top") {
		t.Errorf("after tapping New: Top=%v New=%v", tt.Checked("Top"), tt.Checked("New"))
	}
	if !tt.HasText(stories[1].Title) {
		t.Errorf("New feed does not show its first story %q: %v", stories[1].Title, tt.Texts())
	}
	if tt.HasText(stories[0].Title) {
		t.Errorf("Top feed is still showing while New is selected: %v", tt.Texts())
	}

	if err := tt.Click("Top"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Checked("Top") || !tt.HasText(stories[0].Title) {
		t.Errorf("Top did not come back: %v", tt.Texts())
	}
}

func TestShellStoryRouteAndBack(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()

	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText("Back") || !tt.HasText("Discussion") || !tt.HasText(story.Title) {
		t.Errorf("story page is missing its top bar or header: %v", tt.Texts())
	}
	if tt.HasText("Best") || tt.HasText("Hacknews") {
		t.Errorf("story page shows the feed shell's chrome: %v", tt.Texts())
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText(story.Title) || !tt.HasText("Best") || !tt.Checked("Top") {
		t.Errorf("Back did not restore the feed shell: %v", tt.Texts())
	}
}

func TestShellFocusRouteAndBackStack(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()

	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "focus control", func() bool { return tt.HasText("Focus thread by pg") })
	if err := tt.Click("Focus thread by pg"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText("Thread") || !tt.HasText("FOCUSED THREAD") || !tt.HasText("Back") {
		t.Errorf("Focus page is missing its chrome: %v", tt.Texts())
	}
	if tt.HasText("Best") {
		t.Errorf("Focus page shows the feed shell's tabs: %v", tt.Texts())
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText("Discussion") || !tt.HasText("Back") || !tt.HasText("Root one with") {
		t.Errorf("Back from Focus did not restore the story page: %v", tt.Texts())
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText(story.Title) || !tt.Checked("Top") {
		t.Errorf("Back from story did not restore the feed shell: %v", tt.Texts())
	}
}

func TestFocusFullDiscussionReusesStoryPage(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()
	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "focus control", func() bool { return tt.HasText("Focus thread by pg") })
	if err := tt.Click("Focus thread by pg"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "focus page", func() bool { return tt.HasText(locales.StoryWindowThread()) })
	if err := tt.Click(locales.ActionViewFullDiscussion()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "full story", func() bool {
		return tt.HasText(locales.StoryWindowDiscussion()) && tt.HasText(story.Title) && tt.HasText("Root one with")
	})
	if err := tt.Click(locales.ActionBack()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "feed after leaving the reused story page", func() bool {
		return tt.HasText(story.Title) && tt.Checked("Top")
	})
}

func TestShellRetapSelectedTabGlidesToTop(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	a := newTestApp(api)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
	})
	tt := newShellTester(t, a, 844)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()
	first := items[ids[0]].Title
	if !tt.HasText(first) {
		t.Fatalf("first story not shown before scrolling: %v", tt.Texts())
	}

	tt.Scroll(ui.Point{X: 195, Y: 400}, 0, 900)
	tt.Frame()
	if tt.HasText(first) {
		t.Fatalf("first story still visible after scrolling; the test cannot observe scroll-to-top")
	}
	if err := tt.Click("Top"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "scroll back to the top", func() bool { return tt.HasText(first) })
	if !tt.Checked("Top") {
		t.Errorf("re-tapping the selected tab changed the selection: %v", tt.Texts())
	}
}

func TestShellAccountRoute(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()

	if err := tt.Click("Account"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "signed out account page", func() bool {
		return a.account.state.Peek().kind == accountSignedOut && tt.HasText(locales.AccountSignInTitle())
	})
	for _, want := range []string{
		locales.ActionBack(),
		locales.AccountWindowTitle(),
		locales.AccountSignInLead(),
		locales.AccountSignInBody(),
		locales.AccountSignInTitle(),
		locales.SettingsOpenLinks(),
		locales.SettingsLinksInApp(),
		locales.SettingsLinksSystem(),
	} {
		if !tt.HasText(want) {
			t.Errorf("account page is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Best") {
		t.Errorf("account page shows the feed shell's tabs: %v", tt.Texts())
	}
	if verify, _ := accountSessionOf(t, a).calls(); verify != 0 {
		t.Errorf("signed-out account check made %d verification requests, want 0", verify)
	}
	if box, ok := tt.Find(locales.AccountSignInLead()); !ok || box.Y > 250 {
		t.Errorf("signed-out account title is not near the top: %+v, found %v", box, ok)
	}
	if box, ok := tt.Find(locales.SettingsOpenLinks()); !ok || box.Y > 400 {
		t.Errorf("link setting is not below the top account section: %+v, found %v", box, ok)
	}

	if err := tt.Click(locales.AccountSignInTitle()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	for _, want := range []string{
		locales.ActionBack(),
		locales.AccountSignInTitle(),
		locales.AccountSignInUnavailableTitle(),
		locales.AccountSignInUnavailableBody(),
	} {
		if !tt.HasText(want) {
			t.Errorf("sign-in route is missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click(locales.ActionBack()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText(locales.AccountSignInLead()) {
		t.Errorf("Back from sign-in did not return to the account page: %v", tt.Texts())
	}

	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText("Best") || !tt.Checked("Top") {
		t.Errorf("Back from account did not restore the feed tabs: %v", tt.Texts())
	}
}
