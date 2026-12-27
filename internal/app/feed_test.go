package app

import (
	"errors"
	"testing"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/egoist/mygo/ui"
)

func newFeedTester(t *testing.T, api *fakeAPI, feed hn.Feed, height float32) (*App, *feedTab, *ui.Tester) {
	t.Helper()
	a := newTestApp(api)
	var tab *feedTab
	for _, candidate := range a.feeds {
		if candidate.feed == feed {
			tab = candidate
			break
		}
	}
	if tab == nil {
		t.Fatalf("no tab for feed %s", feed)
	}
	tt := ui.NewTester(func() { a.feedView(tab) }, 390, height)
	t.Cleanup(tab.model.Close)
	return a, tab, tt
}

func TestFeedAutoLoadsMoreAtTheEnd(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	_, tab, tt := newFeedTester(t, api, hn.FeedTop, 5000)

	waitFor(t, tt, "first page", func() bool { return tab.model.status.Peek() == feedReady })
	waitFor(t, tt, "automatic second page", func() bool { return len(tab.model.items.Peek()) == 30 })
	tt.Frame()
	if !tt.HasText("Show HN: I built a tiny native Hacker News client in Go") {
		t.Errorf("first story title missing from %v", tt.Texts())
	}
	for _, want := range []string{"342 points", "by douglarek", "2h ago", "128 comments", "example.com"} {
		if !tt.HasText(want) {
			t.Errorf("feed does not show %q", want)
		}
	}
	if tab.model.hasMore.Peek() {
		t.Fatal("hasMore = true after all 30 stories loaded")
	}
	if !tt.HasText("You're all caught up.") {
		t.Errorf("caught-up row missing: %v", tt.Texts())
	}
	if tt.HasText("Load more stories") {
		t.Errorf("manual load-more button still shows after reaching the end: %v", tt.Texts())
	}
	api.mu.Lock()
	fresh, cached := api.freshFeedCalls[hn.FeedTop], api.feedCalls[hn.FeedTop]
	api.mu.Unlock()
	if fresh != 1 || cached != 1 {
		t.Errorf("feed calls: fresh=%d cached=%d, want 1 and 1", fresh, cached)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestFeedAutoLoadsWhenScrolledToTheEnd(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	_, tab, tt := newFeedTester(t, api, hn.FeedTop, 900)

	waitFor(t, tt, "first page", func() bool { return tab.model.status.Peek() == feedReady })
	for range 10 {
		tt.Frame()
	}
	if got := len(tab.model.items.Peek()); got != feedFirstPage {
		t.Fatalf("items before reaching the end = %d, want %d", got, feedFirstPage)
	}
	tt.Scroll(ui.Point{X: 195, Y: 400}, 0, 10000)
	waitFor(t, tt, "scroll-triggered next page", func() bool { return len(tab.model.items.Peek()) == 30 })
	if tab.model.hasMore.Peek() {
		t.Error("hasMore = true after the last story arrived")
	}
}

func TestFeedLoadMoreFailureWaitsForManualRetry(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	for _, id := range ids[feedFirstPage:] {
		api.failItem(id, errors.New("offline"))
	}
	_, tab, tt := newFeedTester(t, api, hn.FeedTop, 5000)

	waitFor(t, tt, "failed automatic page", func() bool {
		return tab.model.status.Peek() == feedReady && tab.model.loadMoreBlocked.Peek() &&
			len(tab.model.items.Peek()) == feedFirstPage && !tab.model.loadingMore.Peek()
	})
	tt.Frame()
	if !tt.HasText("Couldn't load more stories. Try again.") {
		t.Errorf("load-more failure notice missing: %v", tt.Texts())
	}
	if !tab.model.hasMore.Peek() {
		t.Fatal("hasMore turned false after a failed page")
	}

	// The next page is available again, but reaching the end must not
	// retry a failed page by itself.
	for _, id := range ids[feedFirstPage:] {
		api.failItem(id, nil)
	}
	for range 20 {
		tt.Frame()
	}
	if got := len(tab.model.items.Peek()); got != feedFirstPage {
		t.Fatalf("failed page retried automatically: %d stories", got)
	}
	if !tab.model.loadMoreBlocked.Peek() {
		t.Fatal("loadMoreBlocked cleared without a manual retry")
	}

	if err := tt.Click("Load more stories"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "manual retry", func() bool { return len(tab.model.items.Peek()) == 30 })
	tt.Frame()
	if tab.model.loadMoreBlocked.Peek() || tab.model.hasMore.Peek() {
		t.Errorf("blocked=%v hasMore=%v after successful retry", tab.model.loadMoreBlocked.Peek(), tab.model.hasMore.Peek())
	}
	if !tt.HasText("You're all caught up.") {
		t.Errorf("caught-up row missing after retry: %v", tt.Texts())
	}
}

func TestFeedErrorAndRetry(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	api.failFeed(hn.FeedTop, errors.New("offline"))
	_, tab, tt := newFeedTester(t, api, hn.FeedTop, 900)

	waitFor(t, tt, "feed error", func() bool { return tab.model.status.Peek() == feedError })
	tt.Frame()
	if !tt.HasText("Couldn't load stories") || !tt.HasText("Couldn't reach Hacker News") {
		t.Errorf("error view texts: %v", tt.Texts())
	}
	if tab.model.err == nil || tab.model.notice.Peek().Kind != feedNoticeNone {
		t.Errorf("unexpected state: err=%v notice=%+v", tab.model.err, tab.model.notice.Peek())
	}

	api.failFeed(hn.FeedTop, nil)
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "retry", func() bool { return tab.model.status.Peek() == feedReady })
	tt.Frame()
	if !tt.HasText("Show HN: I built a tiny native Hacker News client in Go") {
		t.Errorf("retry did not show stories: %v", tt.Texts())
	}
}

func TestFeedPartialFailureAndDismiss(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	api.failItem(ids[0], errors.New("removed"))
	_, tab, tt := newFeedTester(t, api, hn.FeedTop, 2000)

	waitFor(t, tt, "partial page", func() bool { return tab.model.status.Peek() == feedReady })
	tt.Frame()
	if got := len(tab.model.items.Peek()); got != feedFirstPage-1 {
		t.Fatalf("items = %d, want %d", got, feedFirstPage-1)
	}
	if !tt.HasText("1 story couldn't be loaded.") {
		t.Errorf("partial failure notice missing: %v", tt.Texts())
	}
	if err := tt.Click("Dismiss notice"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tab.model.notice.Peek().Kind != feedNoticeNone || tt.HasText("1 story couldn't be loaded.") {
		t.Errorf("notice still shown after dismiss: %+v", tab.model.notice.Peek())
	}
}

func TestFeedRefreshUsesFreshDataAndKeepsStoriesOnFailure(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	_, tab, tt := newFeedTester(t, api, hn.FeedTop, 1400)

	waitFor(t, tt, "first page", func() bool { return tab.model.status.Peek() == feedReady })
	changed := items[ids[0]]
	changed.Score = 999
	api.addItems(changed)
	tab.model.Refresh()
	waitFor(t, tt, "refresh", func() bool {
		got := tab.model.items.Peek()
		return len(got) > 0 && got[0].Score == 999 && !tab.model.refreshing.Peek()
	})
	tt.Frame()
	if !tt.HasText("999 points") {
		t.Errorf("refreshed score missing: %v", tt.Texts())
	}

	api.failFeed(hn.FeedTop, errors.New("temporarily down"))
	tab.model.Refresh()
	waitFor(t, tt, "failed refresh", func() bool {
		return !tab.model.refreshing.Peek() && tab.model.notice.Peek().Kind == feedNoticeRefreshFailed
	})
	tt.Frame()
	if got := len(tab.model.items.Peek()); got != feedFirstPage {
		t.Fatalf("failed refresh dropped stories: %d left", got)
	}
	if !tt.HasText("Show HN: I built a tiny native Hacker News client in Go") {
		t.Errorf("stories vanished after failed refresh: %v", tt.Texts())
	}
	if !tt.HasText("Couldn't refresh. Pull down to try again.") {
		t.Errorf("refresh failure notice missing: %v", tt.Texts())
	}

	tt.SetLocale("zh-Hans")
	waitFor(t, tt, "localized refresh failure", func() bool {
		return tt.HasText("刷新失败，请下拉重试。")
	})
}

func TestFeedInSimplifiedChinese(t *testing.T) {
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	_, tab, tt := newFeedTester(t, api, hn.FeedTop, 5000)

	waitFor(t, tt, "first page", func() bool { return tab.model.status.Peek() == feedReady })
	tt.SetLocale("zh-Hans")
	waitFor(t, tt, "Chinese rendering", func() bool {
		return tt.HasText("342 分") && tt.HasText("已经看完了。")
	})
	for _, want := range []string{"作者 douglarek", "128 条评论", "2小时前", "已经看完了。"} {
		if !tt.HasText(want) {
			t.Errorf("Chinese feed does not show %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("points") || tt.HasText("Load more stories") {
		t.Errorf("English feed text survived the language change: %v", tt.Texts())
	}
}
