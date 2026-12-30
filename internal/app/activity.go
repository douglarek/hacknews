package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const (
	activityTimeout       = 20 * time.Second
	activityDeleteTimeout = 30 * time.Second
)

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
	refreshing     *ui.Signal[bool]
	hasMore        *ui.Signal[bool]
	loadingMore    *ui.Signal[bool]
	loadMoreFailed *ui.Signal[bool]
	signedOut      *ui.Signal[bool]
	removing       *ui.Signal[map[int]bool]
	deleteOpen     *ui.Signal[bool]
	deleteTarget   *ui.Signal[int]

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
		refreshing:     ui.NewSignal(false),
		hasMore:        ui.NewSignal(false),
		loadingMore:    ui.NewSignal(false),
		loadMoreFailed: ui.NewSignal(false),
		signedOut:      ui.NewSignal(false),
		removing:       ui.NewSignalFunc[map[int]bool](nil, maps.Equal),
		deleteOpen:     ui.NewSignal(false),
		deleteTarget:   ui.NewSignal(0),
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
		case m.refreshing.Peek():
			m.launch("", false)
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
	m.refreshing.Set(false)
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
	if m.closed || m.c == nil || !m.hasMore.Peek() || m.loadingMore.Peek() || m.refreshing.Peek() {
		return
	}
	m.launch(m.more, true)
}

// Refresh reloads the list's first page and keeps the rows on screen
// while the request runs. A failed refresh leaves the existing rows in
// place and tells the reader to pull down again; an expired session
// still switches the list to its sign-in prompt.
func (m *activityModel) Refresh() {
	if m.closed || m.c == nil || m.status.Peek() != activityReady {
		// PullToRefresh sets refreshing before it calls this; never leave
		// its indicator spinning when there is nothing to refresh.
		m.refreshing.Set(false)
		return
	}
	m.loadingMore.Set(false)
	m.loadMoreFailed.Set(false)
	m.err = nil
	m.refreshing.Set(true)
	m.launch("", false)
}

// canRemove reports whether rows in this list can be taken out of it:
// the Upvoted list can unvote, and the Favorites list can unfavorite.
func (m *activityModel) canRemove() bool {
	return m.req.Kind == hnweb.ActivityUpvoted || m.req.Kind == hnweb.ActivityFavorites
}

func (m *activityModel) canDeleteStory() bool {
	return m.req.Kind == hnweb.ActivitySubmitted && !m.req.Comments
}

func (m *activityModel) canRemoveRow() bool {
	return m.canRemove() || m.canDeleteStory()
}

func (m *activityModel) removingFor(itemID int) bool {
	return m.removing.Get()[itemID]
}

func (m *activityModel) setRemoving(itemID int, value bool) {
	next := maps.Clone(m.removing.Peek())
	if next == nil {
		next = make(map[int]bool)
	}
	if value {
		next[itemID] = true
	} else {
		delete(next, itemID)
	}
	m.removing.Set(next)
}

// Remove takes an item out of the Upvoted or Favorites list by unvoting or
// unfavoriting it on Hacker News. The list's page does not expose the
// action links without their auth tokens, so the item's own page is read
// to find the action first.
func (m *activityModel) Remove(c *ui.Context, itemID int) {
	if m.closed || c == nil || itemID <= 0 || !m.canRemove() || m.removingFor(itemID) {
		return
	}
	cookies, err := m.session.Cookies()
	if err != nil || len(cookies) == 0 {
		m.toastRemoveError(c, hnweb.ErrSignedOut)
		return
	}
	m.setRemoving(itemID, true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), activityTimeout)
		defer cancel()
		states, err := m.session.ItemActionStates(ctx, cookies, itemID)
		if err != nil {
			c.Post(func() {
				m.setRemoving(itemID, false)
				m.toastRemoveError(c, err)
			})
			return
		}
		state := states[itemID]
		var link string
		switch m.req.Kind {
		case hnweb.ActivityUpvoted:
			if state.Voted() {
				link = state.VoteURL()
			}
		case hnweb.ActivityFavorites:
			if state.Favorited() {
				link = state.FavoriteURL()
			}
		}
		if link == "" {
			c.Post(func() {
				m.setRemoving(itemID, false)
				if m.req.Kind == hnweb.ActivityUpvoted {
					// Hacker News only offers an unvote link for an hour
					// after the vote. Older upvotes still appear in the
					// list but cannot be undone from the item page.
					appToast(c, toastKindWarning, locales.ActionUnvoteTooOld())
					return
				}
				if state.FavoriteKnown && !state.Favorited() {
					// The list was stale; the item is no longer favorited.
					m.removeItem(itemID)
					return
				}
				m.toastRemoveError(c, errors.New("action unavailable"))
			})
			return
		}
		referer := hnweb.DefaultBaseURL + "/item?id=" + strconv.Itoa(itemID)
		updated, err := m.session.PerformAction(ctx, cookies, link, referer)
		if err == nil {
			if _, ok := updated[itemID]; !ok {
				updated, err = m.session.ItemActionStates(ctx, cookies, itemID)
			}
		}
		c.Post(func() {
			m.setRemoving(itemID, false)
			if err != nil {
				m.toastRemoveError(c, err)
				return
			}
			state := updated[itemID]
			var removed bool
			switch m.req.Kind {
			case hnweb.ActivityUpvoted:
				removed = state.HasVote() && !state.Voted()
			case hnweb.ActivityFavorites:
				removed = state.HasFavorite() && !state.Favorited()
			}
			if !removed {
				m.toastRemoveError(c, errors.New("action not applied"))
				return
			}
			m.removeItem(itemID)
		})
	}()
}

// AskDeleteStory checks the story's item page before offering the
// confirmation. Hacker News only offers delete for recent stories without
// replies, so an old row explains why it cannot be deleted instead of
// asking for a confirmation that would fail.
func (m *activityModel) AskDeleteStory(c *ui.Context, storyID int) {
	if m.closed || c == nil || storyID <= 0 || !m.canDeleteStory() || m.removingFor(storyID) {
		return
	}
	cookies, err := m.session.Cookies()
	if err != nil || len(cookies) == 0 {
		m.toastDeleteStoryError(c, hnweb.ErrSignedOut)
		return
	}
	m.setRemoving(storyID, true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), activityTimeout)
		defer cancel()
		states, err := m.session.ItemActionStates(ctx, cookies, storyID)
		c.Post(func() {
			m.setRemoving(storyID, false)
			if err != nil {
				m.toastDeleteStoryError(c, err)
				return
			}
			if states[storyID].Delete == "" {
				appToast(c, toastKindWarning, locales.StoryDeleteUnavailable())
				return
			}
			m.deleteTarget.Set(storyID)
			m.deleteOpen.Set(true)
		})
	}()
}

func (m *activityModel) ConfirmDeleteStory(c *ui.Context) {
	if m.closed || c == nil {
		return
	}
	storyID := m.deleteTarget.Peek()
	if storyID <= 0 {
		return
	}
	m.deleteOpen.Set(false)
	m.DeleteStory(c, storyID)
}

// DeleteStory deletes a story after its confirmation. The row goes away
// as soon as Hacker News accepts the delete, rather than waiting for the
// read API to catch up.
func (m *activityModel) DeleteStory(c *ui.Context, storyID int) {
	if m.closed || c == nil || storyID <= 0 || !m.canDeleteStory() || m.removingFor(storyID) {
		return
	}
	cookies, err := m.session.Cookies()
	if err != nil || len(cookies) == 0 {
		m.toastDeleteStoryError(c, hnweb.ErrSignedOut)
		return
	}
	m.setRemoving(storyID, true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), activityDeleteTimeout)
		defer cancel()
		err := m.session.DeleteStory(ctx, cookies, storyID)
		c.Post(func() {
			m.setRemoving(storyID, false)
			if err != nil {
				m.toastDeleteStoryError(c, err)
				return
			}
			m.removeItem(storyID)
			appToast(c, toastKindSuccess, locales.StoryDeletedNotice())
		})
	}()
}

func (m *activityModel) toastDeleteStoryError(c *ui.Context, err error) {
	kind := writeErrorToastKind(err)
	if errors.Is(err, hnweb.ErrStoryDeleteUnavailable) {
		kind = toastKindWarning
	}
	appToast(c, kind, describeStoryDeleteError(err))
}

func describeStoryDeleteError(err error) string {
	switch {
	case errors.Is(err, hnweb.ErrStoryDeleteUnavailable):
		return locales.StoryDeleteUnavailable()
	case errors.Is(err, hnweb.ErrStoryDeleteRejected):
		return locales.StoryDeleteFailed()
	default:
		return describeCommentActionError(err, locales.StoryDeleteFailed())
	}
}

func (m *activityModel) removeItem(itemID int) {
	items := m.items.Peek()
	remaining := make([]hnweb.ActivityItem, 0, len(items))
	for _, item := range items {
		if item.ID != itemID {
			remaining = append(remaining, item)
		}
	}
	m.items.Set(remaining)
}

// Prepend puts a just-submitted story at the top of a loaded list. It
// reports false when the list is not ready and cannot show it yet.
func (m *activityModel) Prepend(item hnweb.ActivityItem) bool {
	if m.closed || item.ID <= 0 || m.status.Peek() != activityReady {
		return false
	}
	items := m.items.Peek()
	for _, existing := range items {
		if existing.ID == item.ID {
			return true
		}
	}
	next := make([]hnweb.ActivityItem, 0, len(items)+1)
	next = append(next, item)
	next = append(next, items...)
	m.items.Set(next)
	return true
}

// RefreshAfterSubmit asks a ready or failed list to load again when a
// submission could not be inserted locally.
func (m *activityModel) RefreshAfterSubmit() {
	if m.closed {
		return
	}
	switch m.status.Peek() {
	case activityError:
		m.Retry()
	case activityReady:
		if !m.refreshing.Peek() {
			m.Refresh()
		}
	}
}

func (m *activityModel) toastRemoveError(c *ui.Context, err error) {
	var message string
	switch {
	case errors.Is(err, hnweb.ErrSignedOut):
		message = locales.ActionSignInRequired()
	case errors.Is(err, hnweb.ErrRateLimited):
		message = locales.ActionRateLimited()
	case m.req.Kind == hnweb.ActivityUpvoted:
		message = locales.ActionUpvoteFailed()
	default:
		message = locales.ActionFavoriteFailed()
	}
	appToast(c, writeErrorToastKind(err), message)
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
	refreshing := m.refreshing.Peek()
	if refreshing {
		m.refreshing.Set(false)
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
		if refreshing {
			if errors.Is(err, hnweb.ErrSignedOut) {
				m.signedOut.Set(true)
				m.status.Set(activityError)
				return
			}
			m.signedOut.Set(false)
			// Keep the rows already shown; only report that the refresh
			// did not work.
			if m.c != nil {
				appToast(m.c, toastKindError, locales.FeedRefreshFailed())
			}
			return
		}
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
