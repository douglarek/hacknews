package app

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
)

// TestStoryRefreshUpdatesInPlace edits an already loaded comment, appends a
// new reply and a new root comment, then refreshes. The edited text and the
// story counts update in place, the folded branch stays folded and its
// hidden replies are not requested again, and the new-comment pill leads to
// the first new comment in display order.
func TestStoryRefreshUpdatesInPlace(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	waitNode(t, tt, d, 1)
	waitNode(t, tt, d, 2)
	tt.Frame()

	rootOne := d.store.nodes[1]
	d.store.toggleCollapsed(rootOne)
	waitFor(t, tt, "root one folded", func() bool { return !tt.HasText("Root one with") })

	updatedRoot2 := items[2]
	updatedRoot2.Text = "<p>Root two edited.</p>"
	updatedRoot2.Kids = []int{19}
	items[2] = updatedRoot2
	reply := hn.Item{
		ID: 19, Type: "comment", Parent: 2, By: "zoe",
		Time: testNow.Add(-time.Minute).Unix(), Text: "<p>Brand new reply.</p>",
	}
	newRoot := hn.Item{
		ID: 20, Type: "comment", Parent: story.ID, By: "yan",
		Time: testNow.Add(-time.Minute).Unix(), Text: "<p>Brand new root.</p>",
	}
	updatedStory := story
	updatedStory.Score = 400
	// The story's count grew by four, while only two of the new comments
	// sit in branches this page has loaded: the prompt reports all four,
	// and the anchor is the first one it can actually open.
	updatedStory.Descendants = 28
	updatedStory.Kids = append(slices.Clone(story.Kids), 20)
	api.addItems(updatedRoot2, reply, newRoot, updatedStory)

	d.refresh()
	waitFor(t, tt, "refresh to finish", func() bool { return !d.refreshing.Peek() })
	waitFor(t, tt, "edited comment", func() bool { return tt.HasText("Root two edited.") })
	waitFor(t, tt, "fresh score", func() bool { return tt.HasText("400 points") })
	if !tt.HasText("28 comments") {
		t.Errorf("story comment count did not update: %v", tt.Texts())
	}
	if !rootOne.collapsed.Peek() || tt.HasText("Root one with") {
		t.Error("folded root one reopened on refresh")
	}
	if got := d.newComments.Peek(); got != 4 {
		t.Fatalf("new comments = %d, want 4", got)
	}
	if d.newAnchor != 19 {
		t.Fatalf("new anchor = %d, want 19", d.newAnchor)
	}
	if !tt.HasText(locales.StoryRefreshedNew(4)) {
		t.Errorf("refresh toast missing: %v", tt.Texts())
	}
	if got := api.freshItemCalls[story.ID]; got != 1 {
		t.Errorf("story fresh calls = %d, want 1", got)
	}
	if got := api.freshItemCalls[2]; got != 1 {
		t.Errorf("loaded root two fresh calls = %d, want 1", got)
	}
	if got := api.freshItemCalls[11]; got != 0 {
		t.Errorf("hidden reply 11 fresh calls = %d, want 0", got)
	}
	if got := rootOne.rev.Peek(); got != 0 {
		t.Errorf("unchanged root one rev = %d, want 0", got)
	}
	if got := d.store.nodes[2].rev.Peek(); got != 1 {
		t.Errorf("edited root two rev = %d, want 1", got)
	}

	if err := tt.Click(locales.StoryNewComments(4)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "jump to first new comment to settle", func() bool { return d.jumpTo.Peek() == 0 })
	waitFor(t, tt, "new reply shown", func() bool { return tt.HasText("Brand new reply.") })
	if tt.HasExactText(locales.StoryNewComments(4)) {
		t.Error("new-comments pill stays after it was used")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

// TestStoryRefreshJumpsToNewRoot adds a root comment beyond the first batch
// of roots. The pill must widen the root batch and bring the new root's row
// into being.
func TestStoryRefreshJumpsToNewRoot(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	waitNode(t, tt, d, 1)
	tt.Frame()

	newRoot := hn.Item{
		ID: 20, Type: "comment", Parent: story.ID, By: "yan",
		Time: testNow.Add(-time.Minute).Unix(), Text: "<p>Fresh top-level comment.</p>",
	}
	updatedStory := story
	updatedStory.Descendants = 25
	updatedStory.Kids = append(slices.Clone(story.Kids), 20)
	api.addItems(newRoot, updatedStory)

	d.refresh()
	waitFor(t, tt, "refresh to finish", func() bool { return !d.refreshing.Peek() })
	waitFor(t, tt, "new root counted", func() bool { return d.newComments.Peek() == 1 })
	if d.newAnchor != 20 {
		t.Fatalf("new anchor = %d, want 20", d.newAnchor)
	}
	if _, ok := d.store.nodes[20]; ok {
		t.Error("new root was emitted before the pill was used")
	}
	if err := tt.Click(locales.StoryNewComments(1)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "jump to the new root to settle", func() bool { return d.jumpTo.Peek() == 0 })
	waitFor(t, tt, "new root shown", func() bool { return tt.HasText("Fresh top-level comment.") })
	if got := d.store.rootShown; got != 10 {
		t.Errorf("rootShown = %d, want all 10 roots", got)
	}
}

// TestStoryRefreshFailuresKeepContent checks that a failed story fetch shows
// the failure and keeps every comment, and that one failed comment keeps its
// old text while the rest of the refresh still lands.
func TestStoryRefreshFailuresKeepContent(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	waitNode(t, tt, d, 1)
	waitNode(t, tt, d, 2)
	tt.Frame()

	api.failItem(story.ID, errors.New("offline"))
	d.refresh()
	waitFor(t, tt, "failed refresh to finish", func() bool { return !d.refreshing.Peek() })
	if !tt.HasText(locales.StoryRefreshFailed()) {
		t.Errorf("refresh failure toast missing: %v", tt.Texts())
	}
	if !tt.HasText("Root one with") {
		t.Error("a failed refresh emptied the comments")
	}
	api.failItem(story.ID, nil)

	failedComment := items[2]
	failedComment.Text = "<p>Should not show.</p>"
	updatedStory := story
	updatedStory.Score = 401
	api.addItems(failedComment, updatedStory)
	api.failItem(2, errors.New("boom"))
	d.refresh()
	waitFor(t, tt, "partial refresh to finish", func() bool { return !d.refreshing.Peek() })
	waitFor(t, tt, "story score to update", func() bool { return tt.HasText("401 points") })
	if !tt.HasText("Root two text.") || tt.HasText("Should not show.") {
		t.Errorf("failed comment did not keep its old text: %v", tt.Texts())
	}
	if !tt.HasText(locales.StoryRefreshPartial()) {
		t.Errorf("partial failure toast missing: %v", tt.Texts())
	}
	if st := d.store.nodes[2].status.Peek(); st != commentReady {
		t.Errorf("comment 2 status = %v, want ready", st)
	}
}

// TestFocusRefreshKeepsFocusedRoot refreshes a Focus page: its loaded
// comments update from the fresh story, but the page stays rooted at the
// focused comment rather than taking the story's whole root list.
func TestFocusRefreshKeepsFocusedRoot(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 1)
	tt := newStoryTester(t, d, 5000)
	waitNode(t, tt, d, 1)
	tt.Frame()

	edited := items[1]
	edited.Text = "<p>Root one rewritten.</p>"
	updatedStory := story
	updatedStory.Score = 999
	updatedStory.Kids = append(slices.Clone(story.Kids), 20)
	api.addItems(edited, updatedStory)

	d.refresh()
	waitFor(t, tt, "focus refresh to finish", func() bool { return !d.refreshing.Peek() })
	waitFor(t, tt, "edited focused comment", func() bool { return tt.HasText("Root one rewritten.") })
	if got := d.store.roots; len(got) != 1 || got[0] != 1 {
		t.Errorf("focus roots = %v, want only the focused comment 1", got)
	}
	if got := d.newComments.Peek(); got != 0 {
		t.Errorf("focus page counted %d new story roots, want 0", got)
	}
	if got := d.story.Peek().Score; got != 999 {
		t.Errorf("fresh story score = %d, want 999", got)
	}
}

// TestStoryRefreshButtonInTopBar opens a story from the feed and uses the
// top-bar refresh button as a reader would.
func TestStoryRefreshButtonInTopBar(t *testing.T) {
	a, api, story, _ := shellFixture(t)
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()
	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "story header", func() bool { return tt.HasText("342 points") })

	before := api.freshItemCalls[story.ID]
	updated := story
	updated.Score = 777
	api.addItems(updated)
	if err := tt.Click(locales.ActionRefreshComments()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "refreshed score", func() bool { return tt.HasText("777 points") })
	if got := api.freshItemCalls[story.ID]; got != before+1 {
		t.Errorf("story fresh calls = %d, want %d", got, before+1)
	}
}

// TestFetchFreshCommentsKeepsOrderAndFailures exercises the bounded worker
// pool directly: results keep the input order, and one failing comment does
// not drop the others.
func TestFetchFreshCommentsKeepsOrderAndFailures(t *testing.T) {
	_, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.failItem(2, errors.New("boom"))
	got := fetchFreshComments(t.Context(), api, []int{1, 2, 3})
	if len(got) != 3 {
		t.Fatalf("results = %d, want 3", len(got))
	}
	for i, want := range []int{1, 2, 3} {
		if got[i].id != want {
			t.Errorf("result %d id = %d, want %d", i, got[i].id, want)
		}
	}
	if got[0].err != nil || got[2].err != nil {
		t.Errorf("unexpected failures for comments 1 and 3: %v, %v", got[0].err, got[2].err)
	}
	if got[1].err == nil {
		t.Error("comment 2 did not fail")
	}
}

// TestStoryRefreshJumpLandsTargetAtTop uses a virtualized list with forty
// roots in it. A new reply arrives under root twenty, far below the
// viewport; using the pill must land that reply at the top of the list, not
// merely somewhere on screen.
func TestStoryRefreshJumpLandsTargetAtTop(t *testing.T) {
	items := make(map[int]hn.Item)
	roots := make([]int, 0, 40)
	for i := 1; i <= 40; i++ {
		roots = append(roots, i)
		items[i] = hn.Item{
			ID: i, Type: "comment", Parent: 500, By: "reader",
			Time: testNow.Add(-time.Hour).Unix(),
			Text: fmt.Sprintf("<p>Root %d text.</p>", i),
		}
	}
	story := hn.Item{
		ID: 500, Type: "story", By: "pg", Title: "A long discussion",
		Time:  testNow.Add(-2 * time.Hour).Unix(),
		Score: 100, Descendants: 40, Kids: roots,
	}
	items[500] = story
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 844)
	waitNode(t, tt, d, 1)
	tt.Frame()
	for range 4 {
		d.store.showMore(threadRow{ID: 0})
	}
	waitFor(t, tt, "all roots revealed", func() bool { return len(d.store.rows.Peek()) >= 40 })

	// Root twenty is far below the viewport; load its item so the refresh
	// can notice a reply arriving under it.
	root20 := d.store.nodes[20]
	d.store.want(root20)
	waitNode(t, tt, d, 20)
	root20Item := items[20]
	root20Item.Kids = []int{200}
	items[20] = root20Item
	reply := hn.Item{
		ID: 200, Type: "comment", Parent: 20, By: "newcomer",
		Time: testNow.Add(-time.Minute).Unix(), Text: "<p>New reply text.</p>",
	}
	updated := story
	updated.Descendants = 41
	api.addItems(root20Item, reply, updated)
	d.refresh()
	waitFor(t, tt, "refresh to finish", func() bool { return !d.refreshing.Peek() })
	waitFor(t, tt, "new reply counted", func() bool { return d.newComments.Peek() == 1 })
	if d.newAnchor != 200 {
		t.Fatalf("new anchor = %d, want 200", d.newAnchor)
	}
	if err := tt.Click(locales.StoryNewComments(1)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "jump to settle", func() bool {
		return d.jumpTo.Peek() == 0 && !d.scroll.Scrolling()
	})
	waitFor(t, tt, "new reply shown", func() bool { return tt.HasText("New reply text.") })
	tt.Frame()
	rect, ok := tt.Find("New reply text.")
	if !ok {
		t.Fatalf("new reply text has no bounds: %v", tt.Texts())
	}
	if rect.Y > 140 {
		t.Errorf("new reply text starts at y=%.0f, want it at the top of the list", rect.Y)
	}
}
