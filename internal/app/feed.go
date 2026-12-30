package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	feedPageSize  = 24
	feedFirstPage = 24
)

type feedStatus uint8

const (
	feedLoading feedStatus = iota
	feedReady
	feedError
)

type feedLoadKind uint8

const (
	loadInitial feedLoadKind = iota
	loadRefresh
	loadMore
)

// feedNotice is a non-blocking message above the list. It keeps the kind
// and count rather than finished text, so the view can say it in the
// language of the moment.
type feedNotice struct {
	Kind  feedNoticeKind
	Count int
}

type feedNoticeKind uint8

const (
	feedNoticeNone feedNoticeKind = iota
	feedNoticeRefreshFailed
	feedNoticeLoadMoreFailed
	feedNoticePartialFailed
)

// feedModel owns the list of one tab. Signals it publishes are written on
// the main thread; a fetch runs in its own goroutine and posts its result
// back through the window's Context. Only one fetch runs at a time, so a
// refresh cancels a load-more that is still in flight.
type feedModel struct {
	feed hn.Feed
	api  API

	items       *ui.Signal[[]hn.Item]
	status      *ui.Signal[feedStatus]
	notice      *ui.Signal[feedNotice]
	refreshing  *ui.Signal[bool]
	loadingMore *ui.Signal[bool]
	hasMore     *ui.Signal[bool]
	// loadMoreBlocked is set when loading the next page fails. Scrolling to
	// the end must not retry it on its own; the footer's button does.
	loadMoreBlocked *ui.Signal[bool]

	c       *ui.Context
	ctx     context.Context
	stop    context.CancelFunc
	load    context.CancelFunc
	gen     int
	started bool
	closed  bool

	loadedLimit int
	totalIDs    int
	err         error
}

func newFeedModel(api API, feed hn.Feed) *feedModel {
	ctx, cancel := context.WithCancel(context.Background())
	return &feedModel{
		feed:            feed,
		api:             api,
		items:           ui.NewSignalFunc[[]hn.Item](nil, nil),
		status:          ui.NewSignal(feedLoading),
		notice:          ui.NewSignal(feedNotice{}),
		refreshing:      ui.NewSignal(false),
		loadingMore:     ui.NewSignal(false),
		hasMore:         ui.NewSignal(false),
		loadMoreBlocked: ui.NewSignal(false),
		ctx:             ctx,
		stop:            cancel,
	}
}

// Start launches the first load. It is safe to call more than once; only
// the first call does anything.
func (m *feedModel) Start(c *ui.Context) {
	if m.closed {
		return
	}
	// The window's view is made anew when the language changes. Keep the
	// list and only refresh the Context that posts results.
	m.c = c
	if m.started {
		// The window's view was made anew (a change of language does
		// that). If a request was in flight it was posting to the
		// previous view's Context, so start it again with the new one.
		switch {
		case m.refreshing.Peek():
			m.launch(max(m.loadedLimit, feedFirstPage), loadRefresh)
		case m.loadingMore.Peek():
			m.launch(m.loadedLimit+feedPageSize, loadMore)
		case m.status.Peek() == feedLoading:
			m.launch(feedFirstPage, loadInitial)
		}
		return
	}
	m.started = true
	m.launch(feedFirstPage, loadInitial)
}

func (m *feedModel) Close() {
	if m.closed {
		return
	}
	m.closed = true
	m.stop()
}

// Retry asks for the list again after the first load failed.
func (m *feedModel) Retry() {
	if m.closed || m.c == nil || m.status.Peek() != feedError {
		return
	}
	m.reloadFirstPage()
}

// Reload gets the list again from its first page: for the empty state's
// button, and after an error. It shows the skeleton while it waits.
func (m *feedModel) Reload() {
	if m.closed || m.c == nil {
		return
	}
	if m.status.Peek() == feedError || len(m.items.Peek()) == 0 {
		m.reloadFirstPage()
		return
	}
	m.Refresh()
}

func (m *feedModel) reloadFirstPage() {
	m.err = nil
	m.notice.Set(feedNotice{})
	m.refreshing.Set(false)
	m.loadingMore.Set(false)
	m.loadMoreBlocked.Set(false)
	m.status.Set(feedLoading)
	m.launch(feedFirstPage, loadInitial)
}

// Refresh reloads the stories already shown, bypassing the client's cache.
// It keeps them on screen while the request is in flight.
func (m *feedModel) Refresh() {
	if m.closed || m.c == nil || m.status.Peek() != feedReady {
		return
	}
	m.loadingMore.Set(false)
	m.refreshing.Set(true)
	m.loadMoreBlocked.Set(false)
	m.notice.Set(feedNotice{})
	m.launch(max(m.loadedLimit, feedFirstPage), loadRefresh)
}

// LoadMore appends the next page of stories.
func (m *feedModel) LoadMore() {
	if !m.canLoadMore() {
		return
	}
	m.startLoadMore()
}

// AutoLoadMore is the scrolling feed's LoadMore. Unlike the footer button
// it refuses to retry a page that just failed, so reaching the end while
// offline does not hammer the API.
func (m *feedModel) AutoLoadMore() {
	if m.loadMoreBlocked.Peek() || !m.canLoadMore() {
		return
	}
	m.startLoadMore()
}

func (m *feedModel) canLoadMore() bool {
	return !m.closed && m.c != nil && m.status.Peek() == feedReady && !m.refreshing.Peek() &&
		!m.loadingMore.Peek() && m.hasMore.Peek()
}

func (m *feedModel) startLoadMore() {
	m.loadMoreBlocked.Set(false)
	m.loadingMore.Set(true)
	m.notice.Set(feedNotice{})
	m.launch(m.loadedLimit+feedPageSize, loadMore)
}

func (m *feedModel) DismissNotice() {
	m.notice.Set(feedNotice{})
}

func (m *feedModel) launch(limit int, kind feedLoadKind) {
	if m.load != nil {
		m.load()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.load = cancel
	m.gen++
	gen := m.gen
	fresh := kind != loadMore
	c := m.c
	go func() {
		items, total, failed, err := loadFeedPage(ctx, m.api, m.feed, limit, fresh)
		c.Post(func() {
			m.apply(gen, limit, kind, items, total, failed, err)
		})
	}()
}

func (m *feedModel) apply(gen, limit int, kind feedLoadKind, items []hn.Item, total, failed int, err error) {
	if m.closed || gen != m.gen {
		return
	}
	m.refreshing.Set(false)
	m.loadingMore.Set(false)
	m.err = nil
	if err != nil {
		m.err = err
		if len(m.items.Peek()) == 0 {
			m.status.Set(feedError)
			return
		}
		switch kind {
		case loadRefresh:
			m.notice.Set(feedNotice{Kind: feedNoticeRefreshFailed})
		case loadMore:
			m.loadMoreBlocked.Set(true)
			m.notice.Set(feedNotice{Kind: feedNoticeLoadMoreFailed})
		default:
			m.notice.Set(feedNotice{Kind: feedNoticeLoadMoreFailed})
		}
		return
	}
	if limit > total {
		limit = total
	}
	if kind == loadMore && failed > 0 {
		// Cached earlier stories may still have answered while every new
		// story failed. That is a failed page, not a partial success: keep
		// what is shown and wait for the reader to retry it from the footer.
		m.loadMoreBlocked.Set(true)
		m.notice.Set(feedNotice{Kind: feedNoticeLoadMoreFailed})
		return
	}
	m.loadedLimit = limit
	m.totalIDs = total
	m.items.Set(items)
	m.status.Set(feedReady)
	m.hasMore.Set(limit < total)
	switch {
	case failed > 0:
		m.notice.Set(feedNotice{Kind: feedNoticePartialFailed, Count: failed})
	default:
		m.notice.Set(feedNotice{})
	}
}

// loadFeedPage fetches the first limit stories of a feed. One removed or
// broken story does not take the page down with it: the rest still show,
// and failed says how many were left out.
func loadFeedPage(ctx context.Context, api API, feed hn.Feed, limit int, fresh bool) (items []hn.Item, total, failed int, err error) {
	var ids []int
	if fresh {
		ids, err = api.FeedFresh(ctx, feed)
	} else {
		ids, err = api.Feed(ctx, feed)
	}
	if err != nil {
		return nil, 0, 0, err
	}
	total = len(ids)
	n := min(max(limit, 0), total)
	if n == 0 {
		return []hn.Item{}, total, 0, nil
	}
	type fetched struct {
		item hn.Item
		ok   bool
	}
	results := make([]fetched, n)
	var wg sync.WaitGroup
	for i, id := range ids[:n] {
		wg.Go(func() {
			var it hn.Item
			var itemErr error
			if fresh {
				it, itemErr = api.ItemFresh(ctx, id)
			} else {
				it, itemErr = api.Item(ctx, id)
			}
			if itemErr == nil {
				results[i] = fetched{item: it, ok: true}
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, total, 0, err
	}
	items = make([]hn.Item, 0, n)
	for _, r := range results {
		if r.ok {
			items = append(items, r.item)
		} else {
			failed++
		}
	}
	if len(items) == 0 && failed > 0 {
		return nil, total, failed, errNoStories
	}
	return items, total, failed, nil
}

var errNoStories = errors.New("hn: no stories could be loaded")

func describeFeedError(err error) string {
	var httpErr *hn.HTTPError
	switch {
	case errors.Is(err, errNoStories):
		return locales.FeedErrNoStories()
	case errors.As(err, &httpErr):
		return locales.FeedErrHTTP(httpErr.Status)
	case errors.Is(err, context.DeadlineExceeded):
		return locales.FeedErrTimeout()
	case errors.Is(err, context.Canceled):
		return locales.FeedErrCanceled()
	default:
		return locales.FeedErrNetwork()
	}
}

// feedTab is one destination of the feed tabs: its model and the list
// currently showing it. The list is kept so tapping the selected tab
// again can glide back to its first story.
type feedTab struct {
	index int
	feed  hn.Feed
	model *feedModel
	list  *ui.ListElement[feedRow, string]
	// scroll follows this feed's list so its back-to-top button comes and
	// goes with the list, including after a tab has been switched away and
	// back.
	scroll *ui.ScrollState
}

var (
	feedRowButtonStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Start),
		s.Justify(s.Start),
		s.Padding(14, 16),
		s.Background(s.Palette.Background),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
	feedMoreButtonStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(8),
		s.Padding(18, 16),
		s.Background(s.Palette.Background),
		s.TextColor(brand),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
)

type feedRowKind uint8

const (
	feedRowStory feedRowKind = iota
	feedRowMore
)

type feedRow struct {
	Key   string
	Kind  feedRowKind
	Story hn.Item
	Rank  int
}

func (a *App) feedView(t *feedTab) {
	m := t.model
	c := ui.Current()
	now := c.Now()
	locale := c.Locale()
	m.Start(c)

	rows := ui.NewMemoFunc(func() []feedRow {
		items := m.items.Get()
		out := make([]feedRow, 0, len(items)+1)
		for i, story := range items {
			out = append(out, feedRow{
				Key:   "story:" + strconv.Itoa(story.ID),
				Kind:  feedRowStory,
				Story: story,
				Rank:  i + 1,
			})
		}
		out = append(out, feedRow{Key: "more", Kind: feedRowMore})
		return out
	}, nil)

	ui.Column().Style(pageStyle).Children(func() {
		ui.Show(func() bool { return m.notice.Get().Kind != feedNoticeNone }, func() {
			noticeBanner(m)
		})
		ui.Show(func() bool { return m.status.Get() == feedLoading }, func() {
			feedSkeleton()
		}, func() {
			ui.Show(func() bool { return m.status.Get() == feedError }, func() {
				feedErrorView(m)
			}, func() {
				ui.Show(func() bool { return len(m.items.Get()) == 0 }, func() {
					feedEmptyView(m)
				}, func() {
					list := ui.List(rows, func(r feedRow) string { return r.Key }, func(r feedRow, _ ui.ListRow) {
						switch r.Kind {
						case feedRowStory:
							a.feedStoryRow(t, r, now, locale)
						case feedRowMore:
							feedMoreRow(m)
						}
					}).Style(s.Grow(1)).Overscan(3).EstimatedRowHeight(118)
					list.Scrollbars(false)
					list.TrackScroll(t.scroll)
					t.list = list
					list.PullToRefresh(m.refreshing, func() { m.Refresh() })
					ui.Watch(
						func() bool {
							return a.rootActive.Get() &&
								a.tab.Get() == t.index &&
								m.status.Get() == feedReady &&
								m.hasMore.Get() &&
								!m.loadingMore.Get() &&
								!m.refreshing.Get() &&
								!m.loadMoreBlocked.Get() &&
								list.AtEnd()
						},
						func(atEnd, _ bool) {
							if atEnd {
								m.AutoLoadMore()
							}
						},
					)
				})
			})
		})
		ui.Show(func() bool {
			return m.status.Get() == feedReady &&
				len(m.items.Get()) > 0 &&
				t.scroll.Y() > backToTopAfter
		}, func() {
			ui.Box().Style(
				s.Position(s.Absolute),
				s.Right(contentInset),
				s.Bottom(24),
			).Children(func() {
				backToTopButton(func() {
					if t.list != nil {
						t.list.ScrollTo(0, s.Start, ui.Smooth)
					}
				})
			})
		})
	})
}

func noticeBanner(m *feedModel) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Gap(8),
		s.Align(s.Center),
		s.Padding(6, 10, 6, 16),
		s.Background(brandWash),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Icon(iconCloudOff).Style(s.Width(16), s.Height(16), s.TextColor(brand), s.NoShrink(true))
		ui.Text(func() string { return feedNoticeText(m.notice.Get()) }).
			Style(s.FontSize(12.5), s.Grow(1), s.TextColor(brand), s.LineHeight(1.3))
		ui.ButtonBase().Label(locales.ActionDismiss()).Tooltip(locales.ActionDismiss()).Style(
			s.Of(iconButtonStyle, s.Background(brandWash), s.Width(36), s.Height(36), s.TextColor(brand)),
		).OnClick(m.DismissNotice).Children(func() {
			ui.Icon(iconClose).Style(s.Width(16), s.Height(16))
		})
	})
}

func feedSkeleton() {
	ui.ScrollView().Style(s.Grow(1)).Scrollbars(false).Children(func() {
		for i := range 7 {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Gap(12),
				s.Align(s.Start),
				s.Padding(16, 16),
			).Children(func() {
				ui.Box().Style(s.Width(20), s.Height(16), s.Radius(5), s.Background(s.Palette.SurfaceHover))
				ui.Column().Style(s.Grow(1), s.Gap(9)).Children(func() {
					w := []float32{90, 72, 82}[i%3]
					ui.Box().Style(s.Height(16), s.Width(s.Percent(w)), s.Radius(6), s.Background(s.Palette.SurfaceHover))
					if i%2 == 0 {
						ui.Box().Style(s.Height(16), s.Width(s.Percent(58)), s.Radius(6), s.Background(s.Palette.SurfaceHover))
					}
					ui.Box().Style(s.Height(10), s.Width(s.Percent(42)), s.Radius(4), s.Background(s.Palette.Surface))
				})
			})
		}
	})
}

func feedErrorView(m *feedModel) {
	ui.Column().Style(
		s.Grow(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(12),
		s.Padding(32, 32),
	).Children(func() {
		ui.Icon(iconCloudOff).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.FeedLoadErrorTitle()).Style(s.FontSize(19), s.FontWeight(s.Semibold))
		ui.Text(describeFeedError(m.err)).
			Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.LineHeight(1.4), s.MaxWidth(300))
		ui.Box().Style(s.Height(4))
		primaryAction(locales.ActionTryAgain(), nil, m.Retry)
	})
}

func feedEmptyView(m *feedModel) {
	ui.Column().Style(
		s.Grow(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(12),
		s.Padding(32, 32),
	).Children(func() {
		ui.Icon(iconChat).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.FeedEmptyTitle()).Style(s.FontSize(19), s.FontWeight(s.Semibold))
		ui.Text(locales.FeedEmptyBody()).
			Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.LineHeight(1.4), s.MaxWidth(300))
		ui.Box().Style(s.Height(4))
		primaryAction(locales.ActionReload(), nil, m.Reload)
	})
}

func (a *App) feedStoryRow(t *feedTab, row feedRow, now time.Time, locale string) {
	story := row.Story
	a.storyRowButton(story, row.Rank, now, locale, func() { a.openStory(t, story) })
}

// storyRowButton is one story in a list, shared by the feeds and the
// account's activity lists. The rank is its place in the list shown.
func (a *App) storyRowButton(story hn.Item, rank int, now time.Time, locale string, onClick func()) ui.Element {
	btn := ui.ButtonBase().
		Label(feedStoryLabel(story)).
		Style(feedRowButtonStyle).
		OnClick(onClick)
	btn.Children(func() {
		ui.Text(strconv.Itoa(rank)).Style(
			s.Width(26),
			s.FontSize(14.5),
			s.FontWeight(s.Bold),
			s.TextColor(brand),
			s.NoShrink(true),
			s.LineHeight(1.45),
		)
		ui.Column().Style(s.Grow(1), s.Gap(5)).Children(func() {
			title := story.Title
			if title == "" {
				title = locales.FeedUntitled()
			}
			ui.Text(title).Style(feedTitleText, s.MaxLines(3), s.Pretty(true))
			if domain := story.Domain(); domain != "" {
				ui.Text(domain).Style(metaText, s.FontSize(12), s.MaxLines(1))
			}
			ui.Text(feedStoryMeta(story, now, locale)).Style(metaText, s.MaxLines(2), s.LineHeight(1.35))
		})
	})
	return btn
}

func feedMoreRow(m *feedModel) {
	ui.Show(func() bool { return m.hasMore.Get() }, func() {
		btn := ui.ButtonBase().
			Label(locales.FeedLoadMore()).
			Style(feedMoreButtonStyle).
			Disabled(m.loadingMore).
			OnClick(m.LoadMore)
		btn.Children(func() {
			ui.Show(m.loadingMore, func() {
				ui.Text(locales.FeedLoadingMore()).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			}, func() {
				ui.Icon(iconChevronDown).Style(s.Width(18), s.Height(18), s.TextColor(brand))
				ui.Text(locales.FeedLoadMore()).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(brand))
			})
		})
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(7), s.Padding(22, 16, 28, 16)).Children(func() {
			ui.Icon(iconCheck).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Success))
			ui.Text(locales.FeedCaughtUp()).Style(metaText)
		})
	})
}

func feedStoryLabel(story hn.Item) string {
	title := story.Title
	if title == "" {
		title = locales.FeedUntitled()
	}
	parts := []string{title}
	if domain := story.Domain(); domain != "" {
		parts = append(parts, domain)
	}
	if story.Score > 0 {
		parts = append(parts, locales.FeedPoints(story.Score))
	}
	if story.By != "" {
		parts = append(parts, locales.FeedByAuthor(story.By))
	}
	parts = append(parts, locales.FeedComments(commentTotal(story)))
	return strings.Join(parts, ", ")
}

func feedStoryMeta(story hn.Item, now time.Time, locale string) string {
	var parts []string
	if story.Score > 0 {
		parts = append(parts, locales.FeedPoints(story.Score))
	}
	if story.By != "" {
		parts = append(parts, locales.FeedByAuthor(story.By))
	}
	if age := relativeAge(story.Time, now, locale); age != "" {
		parts = append(parts, age)
	}
	n := commentTotal(story)
	parts = append(parts, locales.FeedComments(n))
	return strings.Join(parts, " · ")
}

func commentTotal(story hn.Item) int {
	if story.Descendants > 0 {
		return story.Descendants
	}
	return len(story.Kids)
}

func feedNoticeText(n feedNotice) string {
	switch n.Kind {
	case feedNoticeRefreshFailed:
		return locales.FeedRefreshFailed()
	case feedNoticeLoadMoreFailed:
		return locales.FeedLoadMoreFailed()
	case feedNoticePartialFailed:
		return locales.FeedPartialFailed(n.Count)
	default:
		return ""
	}
}
