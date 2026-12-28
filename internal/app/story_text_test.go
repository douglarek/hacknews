package app

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

// storyTextProgram builds a story text with the given number of paragraphs;
// each one is long enough to wrap at phone width.
func storyTextProgram(paragraphs int) string {
	var b strings.Builder
	for i := 1; i <= paragraphs; i++ {
		fmt.Fprintf(&b, "<p>Paragraph %d of the self post, with enough words that it takes a line or two on a narrow phone screen.</p>", i)
	}
	return b.String()
}

// storyWithText is a story with the given link and text. A link of "" makes
// it a text post.
func storyWithText(url string, paragraphs int) hn.Item {
	story, _ := threadFixture()
	story.URL = url
	story.Text = ""
	if paragraphs > 0 {
		story.Text = storyTextProgram(paragraphs)
	}
	story.Kids = nil
	story.Descendants = 0
	return story
}

// storyTextTester renders a story in a tall window, so the whole header and
// the discussion header after it are laid out.
func storyTextTester(t *testing.T, story hn.Item) *ui.Tester {
	t.Helper()
	api := newFakeAPI()
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	return newStoryTester(t, d, 4000)
}

// commentsY returns the top of the empty-comments notice, which follows the
// story header in these fixtures: its position is the story header's height.
func commentsY(t *testing.T, tt *ui.Tester) float32 {
	t.Helper()
	r, ok := tt.Find(locales.StoryNoComments())
	if !ok {
		t.Fatalf("no comments notice among %v", tt.Texts())
	}
	return r.Y
}

func TestStoryTextWaitsBehindMainAction(t *testing.T) {
	tt := storyTextTester(t, storyWithText("", 12))
	waitFor(t, tt, "main action", func() bool { return tt.HasText(locales.StoryShowFullText()) })
	tt.Frame()
	if tt.HasText("Paragraph 1 of the self post") {
		t.Error("the story's text shows before it is asked for")
	}
	if tt.HasText(locales.StoryHideFullText()) {
		t.Error("a folded text already offers to collapse")
	}
	folded := commentsY(t, tt)

	if err := tt.Click(locales.StoryShowFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "expanded text", func() bool {
		return tt.HasText(locales.StoryHideFullText()) && tt.HasText("Paragraph 1 of the self post")
	})
	tt.Frame()
	expanded := commentsY(t, tt)
	if expanded <= folded+100 {
		t.Errorf("expanding the text did not grow the header: the comments moved from %.1f to %.1f", folded, expanded)
	}
	if !tt.HasText("Paragraph 12 of the self post") {
		t.Errorf("the expanded text does not show its end: %v", tt.Texts())
	}

	if err := tt.Click(locales.StoryHideFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "folded text again", func() bool {
		return tt.HasText(locales.StoryShowFullText()) && !tt.HasText("Paragraph 1 of the self post")
	})
	tt.Frame()
	if again := commentsY(t, tt); math.Abs(float64(again-folded)) > 1 {
		t.Errorf("folding the text again left the header at %.1f, want %.1f", again, folded)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestStoryHeaderHeightIgnoresText(t *testing.T) {
	y := func(url string, paragraphs int) float32 {
		tt := storyTextTester(t, storyWithText(url, paragraphs))
		waitFor(t, tt, "story header", func() bool { return tt.HasText(locales.StoryNoComments()) })
		tt.Frame()
		return commentsY(t, tt)
	}
	// Text posts: no text, a short text and a long text put the discussion
	// in the same place, because none of the text shows until asked for.
	noText, short, long := y("", 0), y("", 1), y("", 24)
	for name, got := range map[string]float32{"short": short, "long": long} {
		if math.Abs(float64(got-noText)) > 0.5 {
			t.Errorf("text post with %s text: discussion at %.1f, want %.1f like a post without text", name, got, noText)
		}
	}
	// A link post that also carries text has one more icon in its action
	// row, but that row is the same height: the discussion still lands in
	// the same place.
	linkOnly, linkWithText := y("https://example.com/article", 0), y("https://example.com/article", 12)
	if math.Abs(float64(linkWithText-linkOnly)) > 0.5 {
		t.Errorf("link post with text: discussion at %.1f, want %.1f like a link post without text", linkWithText, linkOnly)
	}
}

func TestStoryShortTextAlsoWaitsForMainAction(t *testing.T) {
	story := storyWithText("", 0)
	story.Text = "<p>Just a short note.</p>"
	tt := storyTextTester(t, story)
	waitFor(t, tt, "main action", func() bool { return tt.HasText(locales.StoryShowFullText()) })
	tt.Frame()
	if tt.HasText("Just a short note.") {
		t.Error("a short text shows before it is asked for")
	}
	if err := tt.Click(locales.StoryShowFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "short text shown", func() bool {
		return tt.HasText("Just a short note.") && tt.HasText(locales.StoryHideFullText())
	})
	if err := tt.Click(locales.StoryHideFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "short text folded", func() bool { return !tt.HasText("Just a short note.") })
}

func TestStoryLinkPostTextHasItsOwnControl(t *testing.T) {
	story := storyWithText("https://example.com/article", 8)
	tt := storyTextTester(t, story)
	waitFor(t, tt, "story actions", func() bool { return tt.HasText(locales.StoryShowFullText()) })
	tt.Frame()
	for _, want := range []string{locales.StoryReadArticle(), locales.StoryShowFullText(), locales.ActionShareStory(), locales.ActionMoreStory()} {
		if !tt.HasText(want) {
			t.Errorf("link post with text is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Paragraph 1 of the self post") {
		t.Error("the link post's text shows before it is asked for")
	}
	if err := tt.Click(locales.StoryShowFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "link post text shown", func() bool {
		return tt.HasText("Paragraph 1 of the self post") && tt.HasText(locales.StoryHideFullText())
	})
	if !tt.HasText(locales.StoryReadArticle()) {
		t.Error("opening the text took the Read article action away")
	}
	if err := tt.Click(locales.StoryHideFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "link post text folded", func() bool {
		return !tt.HasText("Paragraph 1 of the self post") && tt.HasText(locales.StoryShowFullText())
	})
}

func TestStoryTextControlInSimplifiedChinese(t *testing.T) {
	tt := storyTextTester(t, storyWithText("", 12))
	tt.SetLocale("zh-Hans")
	waitFor(t, tt, "main action in Chinese", func() bool { return tt.HasText("展开全文") })
	if tt.HasText("Paragraph 1 of the self post") {
		t.Error("Chinese view shows the text before it is asked for")
	}
	if err := tt.Click("展开全文"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Chinese text shown", func() bool {
		return tt.HasText("收起全文") && tt.HasText("Paragraph 12 of the self post")
	})
	if err := tt.Click("收起全文"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Chinese text folded", func() bool {
		return tt.HasText("展开全文") && !tt.HasText("Paragraph 1 of the self post")
	})
}

func TestStoryTextBareURLsBecomeLinks(t *testing.T) {
	api := newFakeAPI()
	story := hn.Item{
		ID: 100, Type: "story", By: "pg", Time: testNow.Add(-time.Hour).Unix(),
		Title: "Text post with bare links", URL: "", Score: 5, Descendants: 1,
		// Each URL sits beside a word of its own, so the paragraph's label
		// is not just the URL's and a click on the URL finds the link run.
		Text: "<p>Already flagged:</p>" +
			"<p>Thread: https://news.ycombinator.com/item?id=200</p>" +
			"<p>Read: https://example.com/outside</p>",
		Kids: []int{1},
	}
	comment := hn.Item{
		ID: 1, Type: "comment", Parent: 100, By: "alice",
		Time: testNow.Add(-time.Hour).Unix(), Text: "<p>First comment.</p>",
	}
	linked := hn.Item{
		ID: 200, Type: "story", By: "bob", Time: testNow.Add(-2 * time.Hour).Unix(),
		Title: "Linked story from text", URL: "https://example.org/a",
		Score: 7, Descendants: 1, Kids: []int{201},
	}
	reply := hn.Item{
		ID: 201, Type: "comment", Parent: 200, By: "carol",
		Time: testNow.Add(-2 * time.Hour).Unix(), Text: "<p>Reply under the linked story.</p>",
	}
	api.addItems(story, comment, linked, reply)
	api.addFeed(hn.FeedTop, 100)
	a := newTestApp(api)
	// Keep this test on the system-browser path; it covers bare URL
	// recognition and the HN link staying native.
	a.linkMode.Set(linkModeSystem)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
	})
	// A wide window keeps the bare URLs on one line, where a click at their
	// middle always lands on them, whatever font the test renders with.
	tt := ui.NewTester(func() { a.shellView() }, 600, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()
	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "story page", func() bool { return tt.HasText(locales.StoryShowFullText()) })
	if err := tt.Click(locales.StoryShowFullText()); err != nil {
		t.Fatal(err)
	}
	outside := "https://example.com/outside"
	waitFor(t, tt, "bare URLs in the text", func() bool {
		return tt.HasText(outside) && tt.HasText("Already flagged:")
	})
	if err := tt.Click(outside); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) == 0 || got[len(got)-1] != outside {
		t.Errorf("a bare outside URL opened %v, want %s", got, outside)
	}
	hnLink := "https://news.ycombinator.com/item?id=200"
	if err := tt.Click(hnLink); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "linked story opened in the app", func() bool {
		return tt.HasText("Linked story from text") && tt.HasText("Reply under the linked story.")
	})
	if got := tt.OpenedURLs(); len(got) != 1 {
		t.Errorf("a bare HN URL left the app: opened %v", got)
	}
}
