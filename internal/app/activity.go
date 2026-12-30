package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const activityTimeout = 20 * time.Second

type activityStatus uint8

const (
	activityLoading activityStatus = iota
	activityReady
	activityError
)

// activityModel owns one list of one account's activity: a page of
// submissions, comments, upvotes or favorites. It reads the account's
// Hacker News cookies on the UI thread, asks the web session for a page on
// a worker, and keeps the rows and next link in signals.
type activityModel struct {
	session accountSession
	req     hnweb.ActivityRequest

	items          *ui.Signal[[]hnweb.ActivityItem]
	status         *ui.Signal[activityStatus]
	hasMore        *ui.Signal[bool]
	loadingMore    *ui.Signal[bool]
	loadMoreFailed *ui.Signal[bool]
	signedOut      *ui.Signal[bool]

	c        *ui.Context
	ctx      context.Context
	stop     context.CancelFunc
	load     context.CancelFunc
	gen      int
	username string
	started  bool
	closed   bool
	more     string
	err      error
}

func newActivityModel(session accountSession, req hnweb.ActivityRequest) *activityModel {
	ctx, stop := context.WithCancel(context.Background())
	return &activityModel{
		session:        session,
		req:            req,
		items:          ui.NewSignalFunc[[]hnweb.ActivityItem](nil, nil),
		status:         ui.NewSignal(activityLoading),
		hasMore:        ui.NewSignal(false),
		loadingMore:    ui.NewSignal(false),
		loadMoreFailed: ui.NewSignal(false),
		signedOut:      ui.NewSignal(false),
		ctx:            ctx,
		stop:           stop,
	}
}

func (m *activityModel) Close() {
	if m.closed {
		return
	}
	m.closed = true
	if m.load != nil {
		m.load()
	}
	m.stop()
}

// Start loads the list for the account the page belongs to. Calling it
// again with the same account and view does nothing; after the window's
// view is remade it reconnects an in-flight load to the new Context.
func (m *activityModel) Start(c *ui.Context, username string) {
	if m.closed || c == nil || username == "" {
		return
	}
	if m.started && m.username == username {
		if m.c == c {
			if m.status.Peek() == activityError && m.signedOut.Peek() {
				// The account just signed in again; the old check found
				// the session expired. Retry with the new one.
				m.Retry()
			}
			return
		}
		m.c = c
		switch {
		case m.loadingMore.Peek():
			m.launch(m.more, true)
		case m.status.Peek() == activityLoading:
			m.launch("", false)
		}
		return
	}
	if m.load != nil {
		m.load()
	}
	m.started = true
	m.username = username
	m.c = c
	m.more = ""
	m.err = nil
	m.items.Set(nil)
	m.status.Set(activityLoading)
	m.hasMore.Set(false)
	m.loadingMore.Set(false)
	m.loadMoreFailed.Set(false)
	m.signedOut.Set(false)
	m.launch("", false)
}

func (m *activityModel) Retry() {
	if m.closed || m.c == nil || m.status.Peek() != activityError {
		return
	}
	m.status.Set(activityLoading)
	m.signedOut.Set(false)
	m.err = nil
	m.launch("", false)
}

func (m *activityModel) LoadMore() {
	if m.closed || m.c == nil || !m.hasMore.Peek() || m.loadingMore.Peek() {
		return
	}
	m.launch(m.more, true)
}

func (m *activityModel) launch(more string, appendRows bool) {
	if m.closed || m.c == nil {
		return
	}
	if m.load != nil {
		m.load()
	}
	ctx, cancel := context.WithTimeout(m.ctx, activityTimeout)
	m.load = cancel
	m.gen++
	gen := m.gen
	if appendRows {
		m.loadingMore.Set(true)
		m.loadMoreFailed.Set(false)
	}
	username := m.username
	req := m.req
	req.More = more
	// Reading the platform cookie store is a UI-thread operation; only
	// the HTTP request goes to the worker goroutine.
	cookies, cookieErr := m.session.Cookies()
	c := m.c
	go func() {
		var page hnweb.ActivityPage
		err := cookieErr
		switch {
		case err != nil:
		case len(cookies) == 0:
			err = hnweb.ErrSignedOut
		default:
			page, err = m.session.Activity(ctx, cookies, username, req)
		}
		cancel()
		c.Post(func() {
			m.apply(gen, appendRows, page, err)
		})
	}()
}

func (m *activityModel) apply(gen int, appendRows bool, page hnweb.ActivityPage, err error) {
	if m.closed || gen != m.gen {
		return
	}
	if appendRows {
		m.loadingMore.Set(false)
		if err != nil {
			if errors.Is(err, hnweb.ErrSignedOut) {
				m.err = err
				m.signedOut.Set(true)
				m.status.Set(activityError)
				return
			}
			m.loadMoreFailed.Set(true)
			return
		}
		items := slices.Clone(m.items.Peek())
		items = append(items, page.Items...)
		m.items.Set(items)
		m.more = page.More
		m.hasMore.Set(page.More != "")
		m.loadMoreFailed.Set(false)
		return
	}
	if err != nil {
		m.err = err
		m.signedOut.Set(errors.Is(err, hnweb.ErrSignedOut))
		m.status.Set(activityError)
		return
	}
	m.err = nil
	m.signedOut.Set(false)
	m.items.Set(page.Items)
	m.more = page.More
	m.hasMore.Set(page.More != "")
	m.status.Set(activityReady)
}

func describeActivityError(err error) string {
	var httpErr *hnweb.HTTPError
	switch {
	case errors.Is(err, hnweb.ErrSignedOut):
		return locales.ActivitySignedInBody()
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

func activityStory(item hnweb.ActivityItem) hn.Item {
	return hn.Item{
		ID:          item.ID,
		Type:        "story",
		Title:       item.Title,
		URL:         item.URL,
		Score:       item.Score,
		By:          item.By,
		Time:        item.Time,
		Descendants: item.Descendants,
	}
}

// openActivityComment opens a comment in its story's thread. A comment
// without a story falls back to its Hacker News page.
func (a *App) openActivityComment(item hnweb.ActivityItem) {
	if item.StoryID > 0 {
		a.router.Push("/story/" + strconv.Itoa(item.StoryID) + "/thread/" + strconv.Itoa(item.ID))
		return
	}
	if c := ui.Current(); c != nil {
		c.OpenURL("https://news.ycombinator.com/item?id=" + strconv.Itoa(item.ID))
	}
}
