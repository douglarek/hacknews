package app

import (
	"context"
	"net/http"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// testNow is the Tester's default clock. Fixtures are dated relative to it
// so their ages read the same on every run.
var testNow = time.Unix(1_000_000, 0)

// fakeAPI is an in-memory Hacker News. A test may make a feed or an item
// fail; the app retries it after the test clears the failure.
type fakeAPI struct {
	mu       sync.Mutex
	feeds    map[hn.Feed][]int
	items    map[int]hn.Item
	feedErrs map[hn.Feed]error
	itemErrs map[int]error

	feedCalls      map[hn.Feed]int
	freshFeedCalls map[hn.Feed]int
	itemCalls      map[int]int
	freshItemCalls map[int]int
}

func newFakeAPI() *fakeAPI {
	return &fakeAPI{
		feeds:          make(map[hn.Feed][]int),
		items:          make(map[int]hn.Item),
		feedErrs:       make(map[hn.Feed]error),
		itemErrs:       make(map[int]error),
		feedCalls:      make(map[hn.Feed]int),
		freshFeedCalls: make(map[hn.Feed]int),
		itemCalls:      make(map[int]int),
		freshItemCalls: make(map[int]int),
	}
}

func (f *fakeAPI) Feed(ctx context.Context, feed hn.Feed) ([]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.feedCalls[feed]++
	if err := f.feedErrs[feed]; err != nil {
		return nil, err
	}
	return slices.Clone(f.feeds[feed]), nil
}

func (f *fakeAPI) FeedFresh(ctx context.Context, feed hn.Feed) ([]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.freshFeedCalls[feed]++
	if err := f.feedErrs[feed]; err != nil {
		return nil, err
	}
	return slices.Clone(f.feeds[feed]), nil
}

func (f *fakeAPI) Item(ctx context.Context, id int) (hn.Item, error) {
	return f.item(ctx, id, false)
}

func (f *fakeAPI) ItemFresh(ctx context.Context, id int) (hn.Item, error) {
	return f.item(ctx, id, true)
}

func (f *fakeAPI) item(ctx context.Context, id int, fresh bool) (hn.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return hn.Item{}, err
	}
	f.itemCalls[id]++
	if fresh {
		f.freshItemCalls[id]++
	}
	if err := f.itemErrs[id]; err != nil {
		return hn.Item{}, err
	}
	it, ok := f.items[id]
	if !ok {
		return hn.Item{}, hn.ErrNotFound
	}
	return it, nil
}

func (f *fakeAPI) failFeed(feed hn.Feed, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.feedErrs, feed)
		return
	}
	f.feedErrs[feed] = err
}

func (f *fakeAPI) failItem(id int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.itemErrs, id)
		return
	}
	f.itemErrs[id] = err
}

func (f *fakeAPI) addFeed(feed hn.Feed, ids ...int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.feeds[feed] = slices.Clone(ids)
}

func (f *fakeAPI) addItems(items ...hn.Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range items {
		f.items[it.ID] = it
	}
}

func (f *fakeAPI) freshItemCallCount(id int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.freshItemCalls[id]
}

func newTestApp(api API) *App {
	a := newApp(api, newFakeAccountSession())
	// Tests do not have a real window to share from.
	a.share = func(*mygo.Window, mygo.ShareOptions) error { return nil }
	return a
}

// fakeAccountSession stands in for the WebView cookie store and the network
// check. Its zero value is signed out.
type fakeAccountSession struct {
	mu          sync.Mutex
	cookies     []*http.Cookie
	account     hnweb.Account
	cookiesErr  error
	verifyErr   error
	clearErr    error
	verifyCalls int
	clearCalls  int

	activityFunc     func(ctx context.Context, cookies []*http.Cookie, username string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error)
	activityCalls    int
	activityRequests []hnweb.ActivityRequest

	actionStatesFunc func(ctx context.Context, cookies []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error)
	performFunc      func(ctx context.Context, cookies []*http.Cookie, link, referer string) (map[int]hnweb.ItemActions, error)
	actionStateCalls []int
	performCalls     []fakeActionCall

	postCommentFunc  func(ctx context.Context, cookies []*http.Cookie, parentID, storyID int, text string) error
	postCommentCalls []fakeCommentCall

	commentEditTextFunc  func(ctx context.Context, cookies []*http.Cookie, commentID int) (string, error)
	commentEditTextCalls []int
	editCommentFunc      func(ctx context.Context, cookies []*http.Cookie, commentID int, text string) error
	editCommentCalls     []fakeEditCommentCall
	deleteCommentFunc    func(ctx context.Context, cookies []*http.Cookie, commentID, storyID int) error
	deleteCommentCalls   []fakeDeleteCommentCall

	submitStoryFunc  func(ctx context.Context, cookies []*http.Cookie, title, link, text string) (hnweb.SubmittedStory, error)
	submitStoryCalls []fakeSubmitStoryCall

	deleteStoryFunc  func(ctx context.Context, cookies []*http.Cookie, storyID int) error
	deleteStoryCalls []fakeDeleteStoryCall
}

type fakeActionCall struct {
	Link    string
	Referer string
	Cookies int
}

type fakeCommentCall struct {
	ParentID int
	StoryID  int
	Text     string
	Cookies  int
}

type fakeEditCommentCall struct {
	CommentID int
	Text      string
	Cookies   int
}

type fakeDeleteCommentCall struct {
	CommentID int
	StoryID   int
	Cookies   int
}

type fakeSubmitStoryCall struct {
	Title   string
	Link    string
	Text    string
	Cookies int
}

type fakeDeleteStoryCall struct {
	StoryID int
	Cookies int
}

func newFakeAccountSession() *fakeAccountSession {
	return &fakeAccountSession{}
}

func (f *fakeAccountSession) Cookies() ([]*http.Cookie, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cookiesErr != nil {
		return nil, f.cookiesErr
	}
	return slices.Clone(f.cookies), nil
}

func (f *fakeAccountSession) Verify(ctx context.Context, _ []*http.Cookie) (hnweb.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verifyCalls++
	if err := ctx.Err(); err != nil {
		return hnweb.Account{}, err
	}
	if f.verifyErr != nil {
		return hnweb.Account{}, f.verifyErr
	}
	if f.account.Username == "" {
		return hnweb.Account{}, hnweb.ErrSignedOut
	}
	return f.account, nil
}

func (f *fakeAccountSession) Clear() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clearCalls++
	if f.clearErr != nil {
		return f.clearErr
	}
	f.cookies = nil
	f.account = hnweb.Account{}
	return nil
}

func (f *fakeAccountSession) Activity(ctx context.Context, cookies []*http.Cookie, username string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
	f.mu.Lock()
	f.activityCalls++
	f.activityRequests = append(f.activityRequests, req)
	fn := f.activityFunc
	f.mu.Unlock()
	if fn == nil {
		return hnweb.ActivityPage{}, hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, username, req)
}

func (f *fakeAccountSession) serveActivity(fn func(ctx context.Context, cookies []*http.Cookie, username string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activityFunc = fn
}

func (f *fakeAccountSession) activityState() (calls int, requests []hnweb.ActivityRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.activityCalls, slices.Clone(f.activityRequests)
}

func (f *fakeAccountSession) ItemActionStates(ctx context.Context, cookies []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
	f.mu.Lock()
	f.actionStateCalls = append(f.actionStateCalls, itemID)
	fn := f.actionStatesFunc
	f.mu.Unlock()
	if fn == nil {
		return nil, hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, itemID)
}

func (f *fakeAccountSession) PerformAction(ctx context.Context, cookies []*http.Cookie, link, referer string) (map[int]hnweb.ItemActions, error) {
	f.mu.Lock()
	f.performCalls = append(f.performCalls, fakeActionCall{Link: link, Referer: referer, Cookies: len(cookies)})
	fn := f.performFunc
	f.mu.Unlock()
	if fn == nil {
		return nil, hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, link, referer)
}

func (f *fakeAccountSession) serveActions(
	states func(ctx context.Context, cookies []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error),
	perform func(ctx context.Context, cookies []*http.Cookie, link, referer string) (map[int]hnweb.ItemActions, error),
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actionStatesFunc = states
	f.performFunc = perform
}

func (f *fakeAccountSession) actionStateCallsSnapshot() (stateCalls []int, performCalls []fakeActionCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.actionStateCalls), slices.Clone(f.performCalls)
}

func (f *fakeAccountSession) PostComment(ctx context.Context, cookies []*http.Cookie, parentID, storyID int, text string) error {
	f.mu.Lock()
	f.postCommentCalls = append(f.postCommentCalls, fakeCommentCall{
		ParentID: parentID,
		StoryID:  storyID,
		Text:     text,
		Cookies:  len(cookies),
	})
	fn := f.postCommentFunc
	f.mu.Unlock()
	if fn == nil {
		return hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, parentID, storyID, text)
}

func (f *fakeAccountSession) servePostComment(fn func(ctx context.Context, cookies []*http.Cookie, parentID, storyID int, text string) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.postCommentFunc = fn
}

func (f *fakeAccountSession) postCommentSnapshot() []fakeCommentCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.postCommentCalls)
}

func (f *fakeAccountSession) CommentEditText(ctx context.Context, cookies []*http.Cookie, commentID int) (string, error) {
	f.mu.Lock()
	f.commentEditTextCalls = append(f.commentEditTextCalls, commentID)
	fn := f.commentEditTextFunc
	f.mu.Unlock()
	if fn == nil {
		return "", hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, commentID)
}

func (f *fakeAccountSession) serveCommentEditText(fn func(ctx context.Context, cookies []*http.Cookie, commentID int) (string, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commentEditTextFunc = fn
}

func (f *fakeAccountSession) EditComment(ctx context.Context, cookies []*http.Cookie, commentID int, text string) error {
	f.mu.Lock()
	f.editCommentCalls = append(f.editCommentCalls, fakeEditCommentCall{
		CommentID: commentID,
		Text:      text,
		Cookies:   len(cookies),
	})
	fn := f.editCommentFunc
	f.mu.Unlock()
	if fn == nil {
		return hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, commentID, text)
}

func (f *fakeAccountSession) serveEditComment(fn func(ctx context.Context, cookies []*http.Cookie, commentID int, text string) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.editCommentFunc = fn
}

func (f *fakeAccountSession) DeleteComment(ctx context.Context, cookies []*http.Cookie, commentID, storyID int) error {
	f.mu.Lock()
	f.deleteCommentCalls = append(f.deleteCommentCalls, fakeDeleteCommentCall{
		CommentID: commentID,
		StoryID:   storyID,
		Cookies:   len(cookies),
	})
	fn := f.deleteCommentFunc
	f.mu.Unlock()
	if fn == nil {
		return hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, commentID, storyID)
}

func (f *fakeAccountSession) serveDeleteComment(fn func(ctx context.Context, cookies []*http.Cookie, commentID, storyID int) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCommentFunc = fn
}

func (f *fakeAccountSession) SubmitStory(ctx context.Context, cookies []*http.Cookie, title, link, text string) (hnweb.SubmittedStory, error) {
	f.mu.Lock()
	f.submitStoryCalls = append(f.submitStoryCalls, fakeSubmitStoryCall{
		Title:   title,
		Link:    link,
		Text:    text,
		Cookies: len(cookies),
	})
	fn := f.submitStoryFunc
	f.mu.Unlock()
	if fn == nil {
		return hnweb.SubmittedStory{}, hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, title, link, text)
}

func (f *fakeAccountSession) serveSubmitStory(fn func(ctx context.Context, cookies []*http.Cookie, title, link, text string) (hnweb.SubmittedStory, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submitStoryFunc = fn
}

func (f *fakeAccountSession) submitStorySnapshot() []fakeSubmitStoryCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.submitStoryCalls)
}

func (f *fakeAccountSession) DeleteStory(ctx context.Context, cookies []*http.Cookie, storyID int) error {
	f.mu.Lock()
	f.deleteStoryCalls = append(f.deleteStoryCalls, fakeDeleteStoryCall{
		StoryID: storyID,
		Cookies: len(cookies),
	})
	fn := f.deleteStoryFunc
	f.mu.Unlock()
	if fn == nil {
		return hnweb.ErrSignedOut
	}
	return fn(ctx, cookies, storyID)
}

func (f *fakeAccountSession) serveDeleteStory(fn func(ctx context.Context, cookies []*http.Cookie, storyID int) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteStoryFunc = fn
}

func (f *fakeAccountSession) deleteStorySnapshot() []fakeDeleteStoryCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.deleteStoryCalls)
}

func (f *fakeAccountSession) commentManageSnapshot() (textCalls []int, editCalls []fakeEditCommentCall, deleteCalls []fakeDeleteCommentCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.commentEditTextCalls), slices.Clone(f.editCommentCalls), slices.Clone(f.deleteCommentCalls)
}

func (f *fakeAccountSession) signIn(username string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cookies = []*http.Cookie{{
		Name:   "user",
		Value:  "test-session",
		Domain: hnweb.WebHost,
		Path:   "/",
	}}
	f.account = hnweb.Account{Username: username}
}

func (f *fakeAccountSession) failVerify(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verifyErr = err
}

func (f *fakeAccountSession) failClear(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clearErr = err
}

func (f *fakeAccountSession) calls() (verify, clear int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.verifyCalls, f.clearCalls
}

func sliceValues(m map[int]hn.Item) []hn.Item {
	out := make([]hn.Item, 0, len(m))
	for _, it := range m {
		out = append(out, it)
	}
	return out
}

// waitFor pumps frames until cond holds. The deadline is a guard that fails
// the test rather than a sleep: a passing test returns as soon as its
// goroutines have posted their results.
func waitFor(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		tt.Frame()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; texts: %v", what, tt.Texts())
		}
		runtime.Gosched()
	}
}

// feedFixture returns 30 stories with the variety the feed shows: link
// posts, self posts without a score, and titles of several lengths.
func feedFixture() ([]int, map[int]hn.Item) {
	seeds := []struct {
		title    string
		domain   string
		by       string
		score    int
		comments int
		age      time.Duration
	}{
		{"Show HN: I built a tiny native Hacker News client in Go", "", "douglarek", 342, 128, 2 * time.Hour},
		{"SQLite is all you need for your side project", "example.com", "alice", 512, 96, 4 * time.Hour},
		{"The quiet economics of open source maintainers", "longform.example.org", "bob", 187, 54, 6 * time.Hour},
		{"A visual guide to how CPUs actually execute code", "cpu.example.net", "carol", 921, 204, 9 * time.Hour},
		{"Ask HN: What are you working on this weekend?", "", "dave", 156, 310, 11 * time.Hour},
		{"Why we switched from microservices back to a monolith", "engineering.example.com", "erin", 433, 187, 14 * time.Hour},
		{"The best keyboard shortcut you learned this year", "example.io", "frank", 98, 76, 18 * time.Hour},
		{"A decade of lessons from running a small ISP", "isp.example.org", "grace", 275, 44, 22 * time.Hour},
		{"Show HN: A local-first read-later app that syncs over SSH", "", "heidi", 89, 31, 26 * time.Hour},
		{"Inside the impossible repair of a 1970s mainframe", "retro.example.com", "ivan", 604, 158, 30 * time.Hour},
		{"The unreasonable effectiveness of simple HTML", "htmx.example.org", "judy", 712, 245, 36 * time.Hour},
		{"Ask HN: How do you keep notes across devices?", "", "ken", 121, 209, 2 * 24 * time.Hour},
		{"A practical introduction to formal methods", "formal.example.net", "lena", 233, 67, 2 * 24 * time.Hour},
		{"What I learned from writing a compiler in a weekend", "compiler.example.com", "mike", 356, 119, 3 * 24 * time.Hour},
		{"The hidden cost of a fast code review", "team.example.org", "nina", 77, 28, 3 * 24 * time.Hour},
		{"A field guide to distributed systems failure modes", "systems.example.io", "omar", 499, 143, 4 * 24 * time.Hour},
		{"Show HN: Turn any RSS feed into a daily email", "", "pavel", 64, 19, 5 * 24 * time.Hour},
		{"The long road to a stable 64-bit timestamp", "time.example.com", "quinn", 218, 82, 6 * 24 * time.Hour},
		{"Why text files are still the best interface", "plain.example.net", "rosa", 845, 312, 7 * 24 * time.Hour},
		{"A tiny database for people who love tiny databases", "tiny.example.org", "sam", 102, 41, 9 * 24 * time.Hour},
		{"Ask HN: Who is hiring on Hacker News?", "", "tina", 64, 512, 10 * 24 * time.Hour},
		{"Building a weather station from spare parts", "makers.example.com", "umar", 143, 37, 12 * 24 * time.Hour},
		{"The best bug I ever shipped", "bugs.example.org", "vera", 271, 93, 14 * 24 * time.Hour},
		{"How DNS actually finds the internet", "network.example.net", "will", 388, 125, 16 * 24 * time.Hour},
		{"An honest review of a standing desk after one year", "desk.example.com", "xena", 55, 22, 20 * 24 * time.Hour},
		{"Show HN: A terminal timer for people who forget to stand up", "", "yusuf", 47, 14, 22 * 24 * time.Hour},
		{"The surprising history of the semicolon", "type.example.org", "zoe", 667, 198, 25 * 24 * time.Hour},
		{"Lessons from a year without social media", "quiet.example.net", "adam", 302, 151, 30 * 24 * time.Hour},
		{"A map of every public library API", "library.example.com", "beth", 192, 48, 40 * 24 * time.Hour},
		{"Why we still read paper books", "books.example.org", "carl", 411, 173, 60 * 24 * time.Hour},
	}
	ids := make([]int, 0, len(seeds))
	items := make(map[int]hn.Item, len(seeds))
	for i, seed := range seeds {
		id := 1000 + i
		it := hn.Item{
			ID:          id,
			Type:        "story",
			By:          seed.by,
			Time:        testNow.Add(-seed.age).Unix(),
			Title:       seed.title,
			Score:       seed.score,
			Descendants: seed.comments,
			Kids:        []int{},
		}
		if seed.domain != "" {
			it.URL = "https://" + seed.domain + "/story"
		}
		ids = append(ids, id)
		items[id] = it
	}
	return ids, items
}

// threadFixture is a story with nine top-level comments, a wide comment
// with eight replies, and a chain five replies deep. It exercises every
// shape the comment list draws.
func threadFixture() (hn.Item, map[int]hn.Item) {
	items := make(map[int]hn.Item)
	add := func(id, parent int, by, text string, kids ...int) {
		items[id] = hn.Item{
			ID:     id,
			Type:   "comment",
			Parent: parent,
			By:     by,
			Time:   testNow.Add(-3 * time.Hour).Unix(),
			Text:   text,
			Kids:   kids,
		}
	}
	storyID := 100
	add(1, storyID, "pg", `<p>Root one with <i>italic</i> and a <a href="https://example.com/link">link</a>.</p><pre><code>go test ./...</code></pre><p>A second paragraph with <code>inline()</code> code.</p>`, 11, 12, 13, 14, 15, 16, 17, 18)
	add(2, storyID, "alice", `<p>Root two text.</p>`)
	add(3, storyID, "bob", `<p>Root three text.</p>`)
	add(4, storyID, "carol", `<p>Root four text.</p>`)
	add(5, storyID, "dave", `<p>Root five text.</p>`)
	add(6, storyID, "erin", `<p>Root six text.</p>`)
	add(7, storyID, "frank", `<p>Root seven text.</p>`)
	add(8, storyID, "grace", `<p>Root eight text.</p>`)
	add(9, storyID, "heidi", `<p>Root nine text.</p>`)
	add(11, 1, "bob", `<p>First reply.</p>`, 111, 112, 113)
	add(12, 1, "carol", `<p>Second reply.</p>`)
	add(13, 1, "dave", `<p>Third reply.</p>`)
	add(14, 1, "erin", `<p>Fourth reply.</p>`)
	add(15, 1, "frank", `<p>Fifth reply.</p>`)
	add(16, 1, "grace", `<p>Sixth reply.</p>`)
	add(17, 1, "heidi", `<p>Seventh reply.</p>`)
	add(18, 1, "ivan", `<p>Eighth reply.</p>`)
	add(111, 11, "carol", `<p>Level three comment with <b>bold</b> words.</p>`, 1111)
	add(112, 11, "dave", `<p>Second level-three comment.</p>`)
	add(113, 11, "erin", `<p>Third level-three comment.</p>`)
	add(1111, 111, "frank", `<p>Level four reply.</p>`, 11111)
	add(11111, 1111, "grace", `<p>Level five reply.</p>`, 111111)
	add(111111, 11111, "heidi", `<p>Level six reply.</p>`, 1111111)
	add(1111111, 111111, "ivan", `<p>Level seven reply.</p>`)

	story := hn.Item{
		ID:          storyID,
		Type:        "story",
		By:          "pg",
		Time:        testNow.Add(-5 * time.Hour).Unix(),
		Title:       "Show HN: A native Hacker News reader for Android, written in Go",
		URL:         "https://github.com/douglarek/hacknews",
		Text:        `<p>This is the story's <b>self text</b>, with a <a href="https://example.com/about">link</a>.</p>`,
		Score:       342,
		Descendants: 24,
		Kids:        []int{1, 2, 3, 4, 5, 6, 7, 8, 9},
	}
	return story, items
}
