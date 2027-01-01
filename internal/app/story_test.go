package app

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func newStoryDetailForTest(a *App, story hn.Item, focusRoot int) *storyDetail {
	d := newStoryDetail(a, a.feeds[0], story)
	if focusRoot > 0 {
		d.roots = []int{focusRoot}
		d.focusRootID = focusRoot
		d.focused = true
	} else {
		d.roots = story.Kids
	}
	return d
}

func newStoryTester(t *testing.T, d *storyDetail, height float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() { d.app.storyView(d) }, 390, height)
	t.Cleanup(func() {
		if d.store != nil {
			d.store.Close()
		}
		if d.cancel != nil {
			d.cancel()
		}
	})
	return tt
}

func waitNode(t *testing.T, tt *ui.Tester, d *storyDetail, id int) *commentNode {
	t.Helper()
	var node *commentNode
	waitFor(t, tt, "comment "+strconv.Itoa(id), func() bool {
		if d.store == nil {
			return false
		}
		n, ok := d.store.nodes[id]
		if !ok || n.status.Peek() != commentReady {
			return false
		}
		node = n
		return true
	})
	return node
}

func TestStoryHeaderCommentsAndRichText(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)

	waitNode(t, tt, d, 1)
	tt.Frame()
	for _, want := range []string{
		"Show HN: A native Hacker News reader for Android, written in Go",
		"github.com", "342 points", "by pg", "5h ago", "24 comments",
		"Read article", "Share story", "More story actions",
		"Root one with", "italic", "a link", "go test ./...", "inline()",
		"Root two text.", "OP", "3h ago",
	} {
		if !tt.HasText(want) {
			t.Errorf("story view does not show %q", want)
		}
	}
	if tt.HasText("Root nine text.") {
		t.Error("the ninth root comment was built before its batch was asked for")
	}
	for _, want := range []string{"Show 1 more comment", "Show 2 more replies"} {
		if !tt.HasText(want) {
			t.Errorf("story view does not show %q", want)
		}
	}
	if n := len(d.store.nodes); n < 8 {
		t.Errorf("nodes = %d, want the first batch of roots", n)
	}
	if tt.HasText("This is the story's") {
		t.Error("the story's self text shows before it is asked for")
	}
	if err := tt.Click(locales.StoryShowFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "self text shown", func() bool {
		return tt.HasText("This is the story's") && tt.HasText("self text")
	})

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestStoryCollapseAndExpandComment(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	node := waitNode(t, tt, d, 1)
	tt.Frame()

	if err := tt.Click("Collapse comment"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "collapsed comment", func() bool { return node.collapsed.Peek() })
	tt.Frame()
	if !tt.HasText("Collapsed · 8 replies hidden") {
		t.Errorf("collapsed summary missing: %v", tt.Texts())
	}
	if tt.HasText("Root one with") || tt.HasText("First reply.") {
		t.Errorf("collapsed comment still shows its body or replies: %v", tt.Texts())
	}
	if tt.HasText("Show 2 more replies") {
		t.Errorf("a more row inside a collapsed thread is still visible: %v", tt.Texts())
	}

	if err := tt.Click("Expand comment"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "expanded comment", func() bool { return !node.collapsed.Peek() })
	tt.Frame()
	if !tt.HasText("Root one with") || !tt.HasText("First reply.") {
		t.Errorf("expanded comment did not return: %v", tt.Texts())
	}
}

func TestStoryShowMoreCommentsAndReplies(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	waitNode(t, tt, d, 1)
	tt.Frame()

	if err := tt.Click("Show 1 more comment"); err != nil {
		t.Fatal(err)
	}
	waitNode(t, tt, d, 9)
	tt.Frame()
	if !tt.HasText("Root nine text.") {
		t.Errorf("ninth root did not appear: %v", tt.Texts())
	}
	if d.store.roots[0] != 1 || len(d.store.flatten()) < 9 {
		t.Errorf("flattened rows did not grow with the ninth root")
	}

	if err := tt.Click("Show 2 more replies"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "more replies", func() bool {
		n := d.store.nodes[1]
		return n != nil && n.shown >= 8 && d.store.nodes[18] != nil && d.store.nodes[18].status.Peek() == commentReady
	})
	tt.Frame()
	if !tt.HasText("Eighth reply.") {
		t.Errorf("eighth reply did not appear: %v", tt.Texts())
	}
	if tt.HasText("Show 2 more replies") {
		t.Errorf("the exhausted more-replies row still shows: %v", tt.Texts())
	}
}

func TestStoryDeepThreadAndLevelLabel(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	waitNode(t, tt, d, 111)
	tt.Frame()

	// Each tap reveals one more level: 111 -> 1111 -> 11111 -> 111111 -> 1111111.
	for _, want := range []int{1111, 11111, 111111, 1111111} {
		if err := tt.Click("Show 1 reply"); err != nil {
			t.Fatalf("click show one reply for %d: %v", want, err)
		}
		waitNode(t, tt, d, want)
		tt.Frame()
	}
	if !tt.HasText("Level seven reply.") {
		t.Errorf("deepest reply missing: %v", tt.Texts())
	}
	if !tt.HasText("Level 7") {
		t.Errorf("depth label for the seventh level missing: %v", tt.Texts())
	}
	if n := d.store.nodes[1111111]; n == nil || n.depth != 6 {
		t.Fatalf("deepest node = %+v, want depth 6", n)
	}
}

func TestStoryCommentFailureAndRetry(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.failItem(2, errors.New("offline"))
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 3000)
	waitNode(t, tt, d, 1)
	waitFor(t, tt, "failed comment", func() bool {
		n := d.store.nodes[2]
		return n != nil && n.status.Peek() == commentFailed
	})
	tt.Frame()
	if !tt.HasText("Couldn't load this comment. Check your connection and try again.") {
		t.Errorf("comment error missing: %v", tt.Texts())
	}

	api.failItem(2, nil)
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	waitNode(t, tt, d, 2)
	tt.Frame()
	if !tt.HasText("Root two text.") {
		t.Errorf("retried comment did not appear: %v", tt.Texts())
	}
}

func TestStoryFocusedThread(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 111)
	tt := newStoryTester(t, d, 3000)
	waitNode(t, tt, d, 111)
	tt.Frame()
	if !tt.HasText("FOCUSED THREAD") {
		t.Errorf("focus kicker missing: %v", tt.Texts())
	}
	if !tt.HasText("Show HN: A native Hacker News reader for Android, written in Go") {
		t.Errorf("story context missing from focus view: %v", tt.Texts())
	}
	if !tt.HasText("Level three comment with") {
		t.Errorf("focused root comment missing: %v", tt.Texts())
	}
	if tt.HasText("Root one with") || tt.HasText("Read article") || tt.HasText("Discussion") {
		t.Errorf("focus view shows story chrome it should not: %v", tt.Texts())
	}
	if !tt.HasText("Level four reply.") {
		t.Errorf("focused root's direct reply not auto-expanded: %v", tt.Texts())
	}
}

func TestStoryShareAndOpen(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	// This test covers the system-browser path; the in-app path is
	// covered by TestStoryReadArticleOpensInAppBrowserByDefault.
	a.linkMode.Set(linkModeSystem)
	var shared mygo.ShareOptions
	sharedCalls := 0
	a.share = func(_ *mygo.Window, o mygo.ShareOptions) error {
		shared = o
		sharedCalls++
		return nil
	}
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 1400)
	waitNode(t, tt, d, 1)
	tt.Frame()

	if err := tt.Click("Read article"); err != nil {
		t.Fatal(err)
	}
	if got := tt.OpenedURLs(); len(got) == 0 || got[len(got)-1] != story.URL {
		t.Errorf("Read article opened %v, want %s", got, story.URL)
	}
	if err := tt.Click("Share story"); err != nil {
		t.Fatal(err)
	}
	if sharedCalls != 1 || shared.URL != story.URL || shared.Title != story.Title {
		t.Errorf("shared %d times: %+v", sharedCalls, shared)
	}

	selfPost := story
	selfPost.URL = ""
	selfPost.Text = ""
	selfPost.ID = 200
	selfPost.Kids = nil
	a2 := newTestApp(api)
	a2.linkMode.Set(linkModeSystem)
	d2 := newStoryDetailForTest(a2, selfPost, 0)
	tt2 := newStoryTester(t, d2, 900)
	waitFor(t, tt2, "self post", func() bool { return tt2.HasText("View on HN") })
	for _, want := range []string{"No comments yet", "Be the first to start the conversation on Hacker News."} {
		if !tt2.HasText(want) {
			t.Errorf("empty story view missing %q: %v", want, tt2.Texts())
		}
	}
	if err := tt2.Click("View on HN"); err != nil {
		t.Fatal(err)
	}
	if got := tt2.OpenedURLs(); len(got) == 0 || got[len(got)-1] != selfPost.HackerNewsURL() {
		t.Errorf("View on HN opened %v, want %s", got, selfPost.HackerNewsURL())
	}
}

func TestStoryInSimplifiedChinese(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	waitNode(t, tt, d, 1)
	tt.Frame()

	tt.SetLocale("zh-Hans")
	waitFor(t, tt, "Chinese story view", func() bool {
		return tt.HasText("阅读原文") && tt.HasText("讨论") && tt.HasText("楼主")
	})
	for _, want := range []string{
		"阅读原文", "分享故事", "更多操作", "342 分", "作者 pg", "5小时前", "24 条评论",
		"显示 2 条回复", "再显示 1 条评论", "3小时前", "楼主",
		"折叠评论",
	} {
		if !tt.HasText(want) {
			t.Errorf("Chinese story view does not show %q: %v", want, tt.Texts())
		}
	}
	for _, gone := range []string{"Read article", "Discussion", "342 points", "Collapse comment"} {
		if tt.HasText(gone) {
			t.Errorf("English story text %q survived the language change", gone)
		}
	}
}

func TestRelativeAgeInLocales(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	tests := []struct {
		ago    time.Duration
		locale string
		want   string
	}{
		{20 * time.Second, "en", "now"},
		{4 * time.Minute, "en", "4m ago"},
		{3 * time.Hour, "en", "3h ago"},
		{24 * time.Hour, "en", "yesterday"},
		{4 * 24 * time.Hour, "en", "4d ago"},
		{70 * 24 * time.Hour, "en", "2mo ago"},
		{400 * 24 * time.Hour, "en", "last yr."},
		{20 * time.Second, "zh-Hans", "现在"},
		{4 * time.Minute, "zh-Hans", "4分钟前"},
		{3 * time.Hour, "zh-Hans", "3小时前"},
		{24 * time.Hour, "zh-Hans", "昨天"},
		{70 * 24 * time.Hour, "zh-Hans", "2个月前"},
		{400 * 24 * time.Hour, "zh-Hans", "去年"},
	}
	for _, tt := range tests {
		got := relativeAge(now.Add(-tt.ago).Unix(), now, tt.locale)
		if !strings.EqualFold(got, tt.want) {
			t.Errorf("relativeAge(%v, %s) = %q, want %q", tt.ago, tt.locale, got, tt.want)
		}
	}
	if got := relativeAge(0, now, "en"); got != "" {
		t.Errorf("relativeAge without a time = %q, want empty", got)
	}
}

func TestBackToTopButton(t *testing.T) {
	for _, tc := range []struct {
		name      string
		focusRoot int
	}{
		{name: "discussion"},
		{name: "focus", focusRoot: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			story, items := threadFixture()
			if tc.focusRoot > 0 {
				// The fixture's focused branch starts short: give it more
				// to read so the list can scroll past the button's threshold.
				root := items[1]
				root.Text += strings.Repeat("<p>More of the focused discussion.</p>", 30)
				items[1] = root
			}
			api := newFakeAPI()
			api.addItems(sliceValues(items)...)
			a := newTestApp(api)
			d := newStoryDetailForTest(a, story, tc.focusRoot)
			tt := newStoryTester(t, d, 844)
			waitNode(t, tt, d, 1)
			tt.Frame()

			label := locales.ActionBackToTop()
			if tt.HasText(label) {
				t.Fatalf("back-to-top button shows at the top: %v", tt.Texts())
			}
			tt.Scroll(ui.Point{X: 195, Y: 500}, 0, 1200)
			waitFor(t, tt, "back-to-top button after scrolling", func() bool {
				return tt.HasText(label)
			})
			if d.scroll.Y() <= backToTopAfter {
				t.Fatalf("list scrolled to %.0f DIP, want past %d", d.scroll.Y(), backToTopAfter)
			}

			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			waitFor(t, tt, "list back at its top", func() bool {
				return d.scroll.Y() == 0
			})
			waitFor(t, tt, "back-to-top button to hide", func() bool {
				return !tt.HasText(label)
			})
			if !tt.HasText(story.Title) {
				t.Errorf("story header is not back in view: %v", tt.Texts())
			}
			if u := tt.Untracked(); len(u) > 0 {
				t.Errorf("signals read outside bindings: %v", u)
			}
			if e := tt.StaticEffects(); len(e) > 0 {
				t.Errorf("effects that read no signal: %v", e)
			}
		})
	}
}

// TestStoryAnchorRevealsRootBeyondFirstBatch opens a full discussion with
// a comment anchor on a root the first batch has not shown yet.
func TestStoryAnchorRevealsRootBeyondFirstBatch(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	d.anchor = 9
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "anchored root comment", func() bool {
		return d.anchorTarget == 0 && d.jumpTo.Peek() == 0 && tt.HasText("Root nine text.")
	})
	if tt.HasText(story.Title) {
		t.Errorf("the story header is still on screen after jumping to the comment: %v", tt.Texts())
	}
}
