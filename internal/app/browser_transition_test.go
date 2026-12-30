package app

import (
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestBrowserSplitProgress(t *testing.T) {
	const height float32 = 900
	if got := browserSplitGapBottom(0, height); got != detailTopBarHeight {
		t.Errorf("closed split starts at %v, want the top bar's height %v", got, detailTopBarHeight)
	}
	if got := browserSplitGapBottom(1, height); got != height {
		t.Errorf("open split ends at %v, want the window height %v", got, height)
	}
	if early, late := browserSplitGapBottom(0.4, height), browserSplitGapBottom(0.8, height); late <= early {
		t.Errorf("the browser's opening does not grow: %v -> %v", early, late)
	}
	if browserSplitContentOpacity(0) != 1 {
		t.Error("the story content is hidden before the browser opens")
	}
	if browserSplitContentOpacity(1) != 0 {
		t.Error("the story content stays visible under the browser")
	}
	if fading, gone := browserSplitContentOpacity(0.65), browserSplitContentOpacity(0.85); gone >= fading {
		t.Errorf("the story content does not fade under the browser: %v -> %v", fading, gone)
	}
	if got := browserSplitTopBarProgress(0); got != 0 {
		t.Errorf("the top bar starts at %v, want 0", got)
	}
	if got := browserSplitTopBarProgress(1); got != 1 {
		t.Errorf("the top bar ends at %v, want 1", got)
	}
	if got, want := browserSplitTopBarProgress(0.45), float32(0.5); got < want-0.01 || got > want+0.01 {
		t.Errorf("the top bar is %v gone halfway, want %v", got, want)
	}
	if got := browserSplitTopBarProgress(browserSplitTopBarEnd); got != 1 {
		t.Errorf("the top bar is %v gone at the end of the split, want 1", got)
	}
}

func TestBrowserSplitAnimates(t *testing.T) {
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")
	if err := tt.Click(locales.StoryReadArticle()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(30 * time.Millisecond)
	if p := a.browserSplit.Peek(); p <= 0 || p >= 1 {
		t.Fatalf("the opening split is at %v after 30 ms", p)
	}
	settleRoute(tt)
	if got := a.browserSplit.Peek(); got != 1 {
		t.Errorf("the opening split settled at %v, want 1", got)
	}
	if err := tt.Click(locales.ActionClose()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(30 * time.Millisecond)
	if p := a.browserSplit.Peek(); p <= 0 || p >= 1 {
		t.Fatalf("the closing split is at %v after 30 ms", p)
	}
	settleRoute(tt)
	if got := a.browserSplit.Peek(); got != 0 {
		t.Errorf("the closing split settled at %v, want 0", got)
	}
}

func TestBrowserSplitMovesStoryChrome(t *testing.T) {
	a, _, story := linkedFixture(t, "https://example.com/feed-story")
	tt := newShellTester(t, a, 900)
	openLinkedFixture(t, a, tt, story, "the outside link")
	backBefore, ok := tt.Find(locales.ActionBack())
	if !ok {
		t.Fatal("the story top bar is missing")
	}
	readBefore, ok := tt.Find(locales.StoryReadArticle())
	if !ok {
		t.Fatal("the story content is missing")
	}
	storyTitle := a.router.Title()

	if err := tt.Click(locales.StoryReadArticle()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "browser session", func() bool { return a.browser.Get() != nil })
	a.browserSplit.Jump(0.2)
	tt.Frame()
	if got := a.router.Title(); got != "example.com" {
		t.Errorf("route title while the browser opens = %q, want the page's host", got)
	}

	backMid, ok := tt.Find(locales.ActionBack())
	if !ok {
		t.Fatal("the story top bar disappeared mid-split")
	}
	if backMid.Y >= backBefore.Y-0.5 {
		t.Errorf("the story top bar did not move up: %v -> %v", backBefore.Y, backMid.Y)
	}
	readMid, ok := tt.Find(locales.StoryReadArticle())
	if !ok {
		t.Fatal("the story content disappeared mid-split")
	}
	if readMid.Y <= readBefore.Y+0.5 {
		t.Errorf("the story content did not move down: %v -> %v", readBefore.Y, readMid.Y)
	}

	a.browserSplit.Jump(1)
	tt.Frame()
	if tt.HasExactText(locales.ActionBack()) || tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("the story page is still readable while the browser fills it: %v", tt.Texts())
	}
	if !tt.HasText(locales.BrowserUnavailableTitle()) {
		t.Errorf("the browser did not appear: %v", tt.Texts())
	}

	if err := tt.Click(locales.ActionClose()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	if tt.HasText(locales.BrowserUnavailableTitle()) || tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("the browser stayed after closing: %v", tt.Texts())
	}
	if !tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("the story content did not come back: %v", tt.Texts())
	}
	backAfter, ok := tt.Find(locales.ActionBack())
	if !ok {
		t.Fatal("the story top bar is missing after closing")
	}
	if backAfter.Y < backBefore.Y-0.5 || backAfter.Y > backBefore.Y+0.5 {
		t.Errorf("the story top bar did not return: %v, want %v", backAfter.Y, backBefore.Y)
	}
	if got := a.router.Title(); got != storyTitle {
		t.Errorf("route title after the browser closed = %q, want %q", got, storyTitle)
	}
}

func TestBrowserBackClosesBeforeStory(t *testing.T) {
	tt := openBrowserWithSource(t)
	tt.Key(0, ui.KeyBack)
	settleRoute(tt)
	if tt.HasText(locales.BrowserUnavailableTitle()) || tt.HasText(locales.BrowserSourceCard()) {
		t.Errorf("back left the browser open: %v", tt.Texts())
	}
	if !tt.HasText("Feed story about links") || !tt.HasText(locales.StoryReadArticle()) {
		t.Errorf("back did not leave the story page showing: %v", tt.Texts())
	}
}
