package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestInAppLinks(t *testing.T) {
	tests := []struct {
		raw  string
		path string
		ok   bool
	}{
		{"https://news.ycombinator.com/item?id=42923870", "/story/42923870", true},
		{"http://news.ycombinator.com/item?id=42", "/story/42", true},
		{"https://news.ycombinator.com/item?id=42923870#42924000", "/story/42923870/thread/42924000", true},
		{"https://news.ycombinator.com/item?id=42#42", "/story/42", true},
		{"https://news.ycombinator.com/user?id=pg", "", false},
		{"https://example.com/item?id=42", "", false},
		{"mailto:pg@example.com", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		path, ok := inAppLink(tt.raw)
		if ok != tt.ok || path != tt.path {
			t.Errorf("inAppLink(%q) = %q, %v; want %q, %v", tt.raw, path, ok, tt.path, tt.ok)
		}
	}
}

// linkedFixture builds a feed with one story (100) whose only comment links
// to a story that is not in the feed (200), a comment permalink (400, posted
// to story 300), a comment anchored in story 300 (#301), a flaky story
// (500, failing until its failure is cleared) and an outside link. None of
// the linked stories is in the feed, so every one of them exercises the
// loader, and story 300 and 500 never load unless a link names them.
func linkedFixture(t *testing.T, feedStoryURL string) (*App, *fakeAPI, hn.Item) {
	t.Helper()
	api := newFakeAPI()
	story := hn.Item{
		ID:          100,
		Type:        "story",
		By:          "pg",
		Time:        testNow.Add(-2 * time.Hour).Unix(),
		Title:       "Feed story about links",
		URL:         feedStoryURL,
		Score:       120,
		Descendants: 1,
		Kids:        []int{1},
	}
	comment := hn.Item{
		ID:     1,
		Type:   "comment",
		Parent: 100,
		By:     "alice",
		Time:   testNow.Add(-time.Hour).Unix(),
		// One link per paragraph, each beside a word of its own, keeps
		// every link on a single line of its own whatever font the test
		// renders with, and keeps the label of a paragraph different from
		// the label of the link inside it. A link that wraps across lines
		// has a box whose middle is not on the link, and a paragraph named
		// like its only link is found before the link itself.
		Text: `<p>Links to try:</p>` +
			`<p>First: <a href="https://news.ycombinator.com/item?id=200">this thread</a>.</p>` +
			`<p>Second: <a href="https://news.ycombinator.com/item?id=400">this comment</a>.</p>` +
			`<p>Third: <a href="https://news.ycombinator.com/item?id=300#301">this reply</a>.</p>` +
			`<p>Fourth: <a href="https://news.ycombinator.com/item?id=500">a flaky link</a>.</p>` +
			`<p>Fifth: <a href="https://example.com/outside">the outside link</a>.</p>`,
	}
	linked := hn.Item{
		ID: 200, Type: "story", By: "bob", Time: testNow.Add(-3 * time.Hour).Unix(),
		Title: "Linked story from a comment", URL: "https://example.org/article",
		Score: 42, Descendants: 1, Kids: []int{201},
	}
	linkedReply := hn.Item{
		ID: 201, Type: "comment", Parent: 200, By: "carol",
		Time: testNow.Add(-3 * time.Hour).Unix(), Text: "<p>Reply under the linked story.</p>",
	}
	anchorStory := hn.Item{
		ID: 300, Type: "story", By: "dave", Time: testNow.Add(-4 * time.Hour).Unix(),
		Title: "Story with anchored comment", URL: "https://example.net/post",
		Score: 10, Descendants: 2, Kids: []int{301, 302},
	}
	anchor := hn.Item{
		ID: 301, Type: "comment", Parent: 300, By: "erin",
		Time: testNow.Add(-4 * time.Hour).Unix(), Text: "<p>The anchored comment.</p>",
	}
	sibling := hn.Item{
		ID: 302, Type: "comment", Parent: 300, By: "frank",
		Time: testNow.Add(-4 * time.Hour).Unix(), Text: "<p>The sibling comment.</p>",
	}
	permalink := hn.Item{
		ID: 400, Type: "comment", Parent: 300, By: "grace",
		Time: testNow.Add(-4 * time.Hour).Unix(), Text: "<p>The permalinked comment.</p>",
	}
	flaky := hn.Item{
		ID: 500, Type: "story", By: "heidi", Time: testNow.Add(-5 * time.Hour).Unix(),
		Title: "Recovered story", URL: "https://example.com/recovered",
		Score: 7, Descendants: 1, Kids: []int{501},
	}
	flakyReply := hn.Item{
		ID: 501, Type: "comment", Parent: 500, By: "ivan",
		Time: testNow.Add(-5 * time.Hour).Unix(), Text: "<p>Recovered comment.</p>",
	}
	api.addItems(story, comment, linked, linkedReply, anchorStory, anchor, sibling, permalink, flaky, flakyReply)
	api.failItem(500, errors.New("offline"))
	api.addFeed(hn.FeedTop, 100)
	a := newTestApp(api)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
	})
	return a, api, story
}

// openLinkedFixture opens story 100 from the Top feed and waits for its
// comment, whose links the tests click.
func openLinkedFixture(t *testing.T, a *App, tt *ui.Tester, story hn.Item, commentText string) {
	t.Helper()
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()
	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "story page with its comment", func() bool { return tt.HasText(commentText) })
}

func TestCommentLinkOpensStoryInApp(t *testing.T) {
	a, api, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click("this thread"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "linked story", func() bool {
		return tt.HasText("Linked story from a comment") && tt.HasText("Reply under the linked story.")
	})
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("the HN link left the app: opened %v", got)
	}
	for _, want := range []string{"Linked story from a comment", "42 points", "Discussion", "Back"} {
		if !tt.HasText(want) {
			t.Errorf("linked story page is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Feed story about links") || tt.HasText("Best") {
		t.Errorf("linked story page shows the feed or the page beneath it: %v", tt.Texts())
	}
	route, ok := a.stories[200]
	if !ok || route.tab != nil || route.story.Title != "Linked story from a comment" {
		t.Errorf("linked story was not remembered as a linked page: %+v, %v", route, ok)
	}
	api.mu.Lock()
	calls := api.itemCalls[201]
	api.mu.Unlock()
	if calls == 0 {
		t.Errorf("linked story's comment was not fetched from the API")
	}

	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "back on the story that held the link", func() bool {
		return tt.HasText("Feed story about links") && tt.HasText("this thread")
	})
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestCommentLinkToCommentOpensFocusedThread(t *testing.T) {
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click("this comment"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "focused comment thread", func() bool {
		return tt.HasText("The permalinked comment.") && tt.HasText("FOCUSED THREAD")
	})
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("the comment permalink left the app: opened %v", got)
	}
	for _, want := range []string{"The permalinked comment.", "FOCUSED THREAD", "Story with anchored comment", "Thread", "Back"} {
		if !tt.HasText(want) {
			t.Errorf("focused thread is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("The sibling comment.") {
		t.Errorf("a comment link showed the whole story instead of focusing the linked comment: %v", tt.Texts())
	}

	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "back on the story that held the link", func() bool {
		return tt.HasText("Feed story about links") && tt.HasText("this comment")
	})
}

func TestCommentLinkWithAnchorOpensFocusedThread(t *testing.T) {
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click("this reply"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "anchored comment thread", func() bool {
		return tt.HasText("The anchored comment.") && tt.HasText("FOCUSED THREAD")
	})
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("the anchored HN link left the app: opened %v", got)
	}
	for _, want := range []string{"The anchored comment.", "Story with anchored comment", "Thread"} {
		if !tt.HasText(want) {
			t.Errorf("anchored thread is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("The sibling comment.") {
		t.Errorf("the anchored thread shows a comment outside the anchor: %v", tt.Texts())
	}
}

func TestOutsideLinkOpensInAppBrowserByDefault(t *testing.T) {
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	var shared mygo.ShareOptions
	a.share = func(_ *mygo.Window, options mygo.ShareOptions) error {
		shared = options
		return nil
	}
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click("the outside link"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "in-app browser route", func() bool {
		return tt.HasText(locales.BrowserUnavailableTitle())
	})
	settleRoute(tt)
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("outside link left the app: opened %v", got)
	}
	if tt.HasText("Feed story about links") {
		t.Errorf("the story stayed visible under the browser route: %v", tt.Texts())
	}
	for _, want := range []string{"alice", "the outside link", locales.BrowserBackToDiscussion(), locales.BrowserShareSource()} {
		if !tt.HasText(want) {
			t.Errorf("browser source card is missing %q: %v", want, tt.Texts())
		}
	}
	if source, ok := browserSource(a); !ok ||
		source.kind != linkSourceComment || source.author != "alice" || source.body == "" {
		t.Errorf("comment link source = %+v, found %v", source, ok)
	}
	if err := tt.Click(locales.BrowserShareSource()); err != nil {
		t.Fatal(err)
	}
	if shared.URL != "https://news.ycombinator.com/item?id=1" || shared.Title != "Feed story about links" {
		t.Errorf("source share = %+v, want the comment link and story title", shared)
	}
	if err := tt.Click(locales.ActionClose()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText("Feed story about links") || !tt.HasText("the outside link") {
		t.Errorf("Back from the browser did not return to the story: %v", tt.Texts())
	}
}

func TestOutsideLinkUsesSystemBrowserWhenSelected(t *testing.T) {
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	a.linkMode.Set(linkModeSystem)
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click("the outside link"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) == 0 || got[len(got)-1] != "https://example.com/outside" {
		t.Errorf("outside link opened %v, want https://example.com/outside", got)
	}
	if !tt.HasText("Feed story about links") || tt.HasText("Linked story from a comment") {
		t.Errorf("clicking an outside link changed the page inside the app: %v", tt.Texts())
	}
}

func TestStoryReadArticleOpensInAppBrowserByDefault(t *testing.T) {
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click(locales.StoryReadArticle()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "in-app browser from the story action", func() bool {
		return tt.HasText(locales.BrowserUnavailableTitle())
	})
	settleRoute(tt)
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("Read article left the app: opened %v", got)
	}
	for _, want := range []string{"pg", "Feed story about links", locales.BrowserBackToDiscussion(), locales.BrowserShareSource()} {
		if !tt.HasText(want) {
			t.Errorf("browser source card is missing %q: %v", want, tt.Texts())
		}
	}
	if source, ok := browserSource(a); !ok ||
		source.kind != linkSourceStory || source.title != "Feed story about links" {
		t.Errorf("story link source = %+v, found %v", source, ok)
	}
	if err := tt.Click(locales.BrowserBackToDiscussion()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText("Feed story about links") || !tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("Back from the browser did not return to the story: %v", tt.Texts())
	}
}

func openBrowserWithSource(t *testing.T) *ui.Tester {
	t.Helper()
	_, tt := openBrowserWithSourceApp(t)
	return tt
}

func openBrowserWithSourceApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")
	if err := tt.Click(locales.StoryReadArticle()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "in-app browser with a source card", func() bool {
		return tt.HasText(locales.BrowserUnavailableTitle()) && tt.HasText(locales.BrowserSourceCard())
	})
	settleRoute(tt)
	return a, tt
}

func browserSource(a *App) (linkSource, bool) {
	session := a.browser.Get()
	if session == nil || session.source == nil {
		return linkSource{}, false
	}
	return *session.source, true
}

func TestBrowserControlsClearBottomInset(t *testing.T) {
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	// A phone's status bar and gesture bar insets; the browser must stay
	// inside the content area they leave.
	tt.SetInsets(48, 0, 34, 0)
	tt.Frame()
	openLinkedFixture(t, a, tt, story, "the outside link")
	if err := tt.Click(locales.StoryReadArticle()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if err := tt.Click(locales.BrowserSourceCard()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	safeBottom := float32(900 - 34)
	closeButton, ok := tt.Find(locales.ActionClose())
	if !ok {
		t.Fatal("the browser close button is not findable")
	}
	if closeButton.Y+closeButton.H > safeBottom+0.5 {
		t.Errorf("the close button sinks into the bottom inset: %v, safe edge at %v", closeButton, safeBottom)
	}
	handle, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the collapsed source handle is not findable")
	}
	// The sheet's 1 DIP top border sits at its outer edge, so the handle
	// may extend one DIP past it.
	if handle.Y+handle.H > safeBottom+1 {
		t.Errorf("the collapsed source handle sinks into the bottom inset: %v, safe edge at %v", handle, safeBottom)
	}
	if handle.Y+handle.H < safeBottom-1 {
		t.Errorf("the collapsed source handle floats above the bottom inset: %v, safe edge at %v", handle, safeBottom)
	}
}

func TestBrowserSourceHandleCollapses(t *testing.T) {
	tt := openBrowserWithSource(t)
	before, ok := tt.Find(locales.BrowserUnavailableTitle())
	if !ok {
		t.Fatal("the browser's fallback message is not findable")
	}
	access, ok := tt.AccessByRole(ui.RoleButton, locales.BrowserSourceCard())
	if !ok {
		t.Fatalf("the source handle is not an accessible button: %v", tt.AccessAll())
	}
	if !access.Expanded {
		t.Error("the source handle does not report that its card is open")
	}

	if err := tt.Click(locales.BrowserSourceCard()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if tt.HasText(locales.BrowserBackToDiscussion()) || tt.HasText("Feed story about links") {
		t.Errorf("the source card stayed visible after using its handle: %v", tt.Texts())
	}
	if !tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("the collapse handle disappeared: %v", tt.Texts())
	}
	if access, ok := tt.AccessByRole(ui.RoleButton, locales.BrowserSourceCard()); !ok || access.Expanded {
		t.Errorf("the collapsed handle's accessibility state = %+v, found %v", access, ok)
	}
	after, ok := tt.Find(locales.BrowserUnavailableTitle())
	if !ok {
		t.Fatal("the browser's fallback message disappeared after collapsing the source")
	}
	if after.Center().Y <= before.Center().Y+20 {
		t.Errorf("collapsing the source did not give the browser more room: message %v -> %v", before, after)
	}

	if err := tt.Click(locales.BrowserSourceCard()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if !tt.HasText(locales.BrowserBackToDiscussion()) || !tt.HasText("Feed story about links") {
		t.Errorf("the source card did not come back after using its handle: %v", tt.Texts())
	}
	if access, ok := tt.AccessByRole(ui.RoleButton, locales.BrowserSourceCard()); !ok || !access.Expanded {
		t.Errorf("the reopened handle's accessibility state = %+v, found %v", access, ok)
	}
}

func TestBrowserSourceHandleKeyboard(t *testing.T) {
	tt := openBrowserWithSource(t)
	if err := tt.Focus(locales.BrowserSourceCard()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	settleRoute(tt)
	if tt.HasText(locales.BrowserBackToDiscussion()) {
		t.Errorf("Enter on the source handle did not collapse its card: %v", tt.Texts())
	}
	tt.Key(0, ui.KeySpace)
	settleRoute(tt)
	if !tt.HasText(locales.BrowserBackToDiscussion()) {
		t.Errorf("Space on the source handle did not expand its card: %v", tt.Texts())
	}
}

func TestBrowserSourceHandleDrag(t *testing.T) {
	tt := openBrowserWithSource(t)
	before, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle is not findable")
	}
	from := before.Center()
	tt.FingerDown(from)
	tt.FingerMove(ui.Point{X: from.X, Y: from.Y + 20})
	tt.Frame()
	tt.FingerMove(ui.Point{X: from.X, Y: 890})
	tt.Frame()
	tt.FingerUp(ui.Point{X: from.X, Y: 890})
	settleRoute(tt)
	if tt.HasText(locales.BrowserBackToDiscussion()) || tt.HasText("Feed story about links") {
		t.Errorf("dragging the source handle down left the source showing: %v", tt.Texts())
	}
	if access, ok := tt.AccessByRole(ui.RoleButton, locales.BrowserSourceCard()); !ok || access.Expanded {
		t.Errorf("after a downward drag the handle's state = %+v, found %v", access, ok)
	}
	after, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the collapsed source handle is not findable")
	}
	if after.Y <= before.Y {
		t.Errorf("the source handle did not move down with the drag: %v -> %v", before, after)
	}
}

func TestBrowserSourceHandleAnimates(t *testing.T) {
	tt := openBrowserWithSource(t)
	start, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle is not findable")
	}
	if err := tt.Click(locales.BrowserSourceCard()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(60 * time.Millisecond)
	middle, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle is not findable mid-animation")
	}
	settleRoute(tt)
	end, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the collapsed source handle is not findable")
	}
	if middle.Y <= start.Y+1 {
		t.Errorf("the source sheet did not move during its collapse: %v -> %v", start, middle)
	}
	if middle.Y >= end.Y-1 {
		t.Errorf("the source sheet jumped straight to its collapsed position: %v -> %v -> %v", start, middle, end)
	}
}

func TestBrowserSourceHandleSwipesUpToExit(t *testing.T) {
	tt := openBrowserWithSource(t)
	start, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle is not findable")
	}

	// A short upward pull below the dismissal threshold leaves the browser
	// where it is.
	from := start.Center()
	short := ui.Point{X: from.X, Y: from.Y - 20}
	tt.FingerDown(from)
	tt.FingerMove(short)
	tt.Frame()
	tt.FingerUp(short)
	settleRoute(tt)
	if !tt.HasText(locales.BrowserUnavailableTitle()) || !tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("a short upward pull closed the browser: %v", tt.Texts())
	}

	handle, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle is not findable")
	}
	from = handle.Center()
	up := ui.Point{X: from.X, Y: from.Y - 80}
	tt.FingerDown(from)
	tt.FingerMove(up)
	tt.Frame()
	tt.FingerUp(up)
	settleRoute(tt)
	if tt.HasText(locales.BrowserUnavailableTitle()) || tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("swiping the fully open handle up did not leave the browser: %v", tt.Texts())
	}
	if !tt.HasText("Feed story about links") || !tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("leaving the browser by its handle did not return to the story: %v", tt.Texts())
	}
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("leaving the browser by its handle opened the system browser: %v", got)
	}
}

func TestBrowserSourceHandleSwipesUpWhenCollapsed(t *testing.T) {
	tt := openBrowserWithSource(t)
	if err := tt.Click(locales.BrowserSourceCard()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	handle, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the collapsed source handle is not findable")
	}
	from := handle.Center()
	up := ui.Point{X: from.X, Y: from.Y - 80}
	tt.FingerDown(from)
	tt.FingerMove(up)
	tt.Frame()
	tt.FingerUp(up)
	settleRoute(tt)
	if tt.HasText(locales.BrowserUnavailableTitle()) || tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("swiping the collapsed handle up did not leave the browser: %v", tt.Texts())
	}
	if !tt.HasText("Feed story about links") || !tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("leaving the browser from its collapsed handle did not return to the story: %v", tt.Texts())
	}
}

func TestBrowserHandleDragUpClosesInteractively(t *testing.T) {
	a, tt := openBrowserWithSourceApp(t)
	if got := a.browserSplit.Peek(); got != 1 {
		t.Fatalf("the browser starts at split %v, want 1", got)
	}
	handle, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle is not findable")
	}
	from := handle.Center()

	// Dragging the handle up partway follows the finger: the split closes
	// partway and the handle rises with the browser content.
	tt.FingerDown(from)
	part := ui.Point{X: from.X, Y: from.Y - 150}
	tt.FingerMove(part)
	tt.Frame()
	if got := a.browserSplit.Peek(); got <= 0.5 || got >= 0.95 {
		t.Errorf("dragging the handle up 150 DIP left the split at %v, want it partway closed", got)
	}
	if got := a.browserDismiss.Peek(); got <= 100 {
		t.Errorf("the browser content lifted %v DIP with a 150 DIP drag, want it to follow the finger", got)
	}
	moved, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle disappeared mid-drag")
	}
	if moved.Y >= handle.Y-100 {
		t.Errorf("the handle did not follow the finger up: %v -> %v", handle, moved)
	}

	// Dragging further closes it further before the finger lifts.
	further := ui.Point{X: from.X, Y: from.Y - 500}
	tt.FingerMove(further)
	tt.Frame()
	if got, first := a.browserSplit.Peek(), 1-float32(150)/float32(900-detailTopBarHeight); got >= first {
		t.Errorf("dragging further did not close further: %v -> %v", first, got)
	}
	tt.FingerUp(further)
	settleRoute(tt)
	if tt.HasText(locales.BrowserUnavailableTitle()) || tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("releasing the upward drag did not close the browser: %v", tt.Texts())
	}
	if !tt.HasText("Feed story about links") || !tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("closing by the handle did not leave the story showing: %v", tt.Texts())
	}
	if got := a.browserDismiss.Peek(); got != 0 {
		t.Errorf("the browser dismiss offset stayed at %v after closing", got)
	}
}

func TestBrowserHandleShortDragUpSpringsBack(t *testing.T) {
	a, tt := openBrowserWithSourceApp(t)
	handle, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle is not findable")
	}
	from := handle.Center()
	tt.FingerDown(from)
	short := ui.Point{X: from.X, Y: from.Y - 30}
	tt.FingerMove(short)
	tt.Frame()
	if got := a.browserSplit.Peek(); got >= 1 {
		t.Errorf("a short upward drag did not start closing the browser: split %v", got)
	}
	tt.FingerUp(short)
	settleRoute(tt)
	if got := a.browserSplit.Peek(); got != 1 {
		t.Errorf("a short upward drag left the split at %v, want it back open", got)
	}
	if got := a.browserDismiss.Peek(); got != 0 {
		t.Errorf("a short upward drag left the dismiss offset at %v", got)
	}
	if !tt.HasText(locales.BrowserUnavailableTitle()) || !tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("a short upward drag closed the browser: %v", tt.Texts())
	}
	if !tt.HasText(locales.BrowserBackToDiscussion()) {
		t.Errorf("the source card did not stay expanded after the spring back: %v", tt.Texts())
	}
	returned, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the source handle is not findable after the spring back")
	}
	if returned.Y < handle.Y-1 || returned.Y > handle.Y+1 {
		t.Errorf("the source handle did not return to its place: %v, want %v", returned, handle)
	}
}

func TestBrowserCollapsedHandleDragUpCloses(t *testing.T) {
	a, tt := openBrowserWithSourceApp(t)
	if err := tt.Click(locales.BrowserSourceCard()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	handle, ok := tt.Find(locales.BrowserSourceCard())
	if !ok {
		t.Fatal("the collapsed source handle is not findable")
	}
	from := handle.Center()
	tt.FingerDown(from)
	up := ui.Point{X: from.X, Y: from.Y - 200}
	tt.FingerMove(up)
	tt.Frame()
	if got := a.browserSplit.Peek(); got >= 0.95 {
		t.Errorf("dragging the collapsed handle up did not start closing: split %v", got)
	}
	tt.FingerUp(up)
	settleRoute(tt)
	if tt.HasText(locales.BrowserUnavailableTitle()) || tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("releasing the collapsed handle drag did not close the browser: %v", tt.Texts())
	}
}

func TestBrowserDomainMenuOffersSystemAndCopy(t *testing.T) {
	tt := openBrowserWithSource(t)
	const pageURL = "https://example.com/feed-story"
	if tt.HasText(locales.BrowserOpenInSystem()) {
		t.Errorf("the system browser action is outside the domain menu: %v", tt.Texts())
	}

	if err := tt.Click(locales.BrowserMoreActions()); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, want := range []string{locales.BrowserOpenInSystem(), locales.ActionCopyLink()} {
		if !slices.Contains(menu, want) {
			t.Errorf("the domain menu is missing %q: %v", want, menu)
		}
	}
	if err := tt.ChooseMenuItem(locales.ActionCopyLink()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != pageURL {
		t.Errorf("Copy link put %q on the clipboard, want %q", got, pageURL)
	}
	if menu := tt.Menu(); menu != nil {
		t.Errorf("the domain menu stayed open after copying: %v", menu)
	}

	if err := tt.Click(locales.BrowserMoreActions()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.BrowserOpenInSystem()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) == 0 || got[len(got)-1] != pageURL {
		t.Errorf("Open in system browser opened %v, want %q", got, pageURL)
	}
}

func TestBrowserPageCloseTransition(t *testing.T) {
	tt := openBrowserWithSource(t)
	if err := tt.Click(locales.ActionClose()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(50 * time.Millisecond)
	if !tt.HasText(locales.BrowserUnavailableTitle()) || !tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("the browser page disappeared before its exit transition: %v", tt.Texts())
	}
	settleRoute(tt)
	if tt.HasText(locales.BrowserUnavailableTitle()) || !tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("the browser page did not leave after its exit transition: %v", tt.Texts())
	}
}

func TestHTTPStoryLinkUsesSystemBrowser(t *testing.T) {
	a, _, story := linkedFixture(t, "http://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click(locales.StoryReadArticle()); err != nil {
		t.Fatal(err)
	}
	if got := tt.OpenedURLs(); len(got) == 0 || got[len(got)-1] != "http://example.com/feed-story" {
		t.Errorf("HTTP story link opened %v, want the system browser", got)
	}
	if tt.HasText(locales.BrowserUnavailableTitle()) {
		t.Errorf("HTTP story link opened the in-app browser: %v", tt.Texts())
	}
}

func TestLinkedStoryFailureCanBeRetried(t *testing.T) {
	a, api, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click("a flaky link"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "failed linked story", func() bool {
		return tt.HasText(locales.StoryLoadFailed()) && tt.HasText("Try again")
	})
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("a failing HN link left the app: opened %v", got)
	}
	if !tt.HasText("Couldn't reach Hacker News. Check your connection and try again.") {
		t.Errorf("linked story failure does not explain itself: %v", tt.Texts())
	}

	api.failItem(500, nil)
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "recovered linked story", func() bool {
		return tt.HasText("Recovered story") && tt.HasText("Recovered comment.")
	})
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("retrying the linked story left the app: opened %v", got)
	}
}

func TestLinkedStoryMissing(t *testing.T) {
	api := newFakeAPI()
	story := hn.Item{
		ID: 100, Type: "story", By: "pg", Time: testNow.Add(-time.Hour).Unix(),
		Title: "Feed story with a dead link", URL: "https://example.com/post",
		Score: 3, Descendants: 1, Kids: []int{1},
	}
	comment := hn.Item{
		ID: 1, Type: "comment", Parent: 100, By: "alice", Time: testNow.Add(-time.Hour).Unix(),
		Text: `<p>Gone: <a href="https://news.ycombinator.com/item?id=999">deleted thread</a>.</p>`,
	}
	api.addItems(story, comment)
	api.addFeed(hn.FeedTop, 100)
	a := newTestApp(api)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
	})
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "deleted thread")

	if err := tt.Click("deleted thread"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "missing linked story", func() bool { return tt.HasText(locales.StoryMissing()) })
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("a missing HN link left the app: opened %v", got)
	}
	if tt.HasText("Try again") {
		t.Errorf("a missing item offers a retry that cannot succeed: %v", tt.Texts())
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "back on the story that held the link", func() bool {
		return tt.HasText("Feed story with a dead link")
	})
}

func TestStoryReadArticleHNLinkOpensInApp(t *testing.T) {
	a, _, story := linkedFixture(t, "https://news.ycombinator.com/item?id=200")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")

	if err := tt.Click("Read article"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "linked story from the main action", func() bool {
		return tt.HasText("Linked story from a comment") && tt.HasText("Reply under the linked story.")
	})
	if got := tt.OpenedURLs(); len(got) != 0 {
		t.Errorf("Read article on an HN link left the app: opened %v", got)
	}
	if !tt.HasText("Discussion") {
		t.Errorf("in-app linked story has no discussion page: %v", tt.Texts())
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "back on the story with the HN URL", func() bool {
		return tt.HasText("Feed story about links") && tt.HasText("Read article")
	})
}
