package app

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strconv"
	"time"

	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const itemActionTimeout = 20 * time.Second

// errActionNotApplied reports that Hacker News answered the action request
// but the item page still showed the previous state (an old vote it no
// longer lets the reader undo, or a vote its filtering ignored).
var errActionNotApplied = errors.New("action not applied")

type itemActionKind uint8

const (
	itemActionVote itemActionKind = iota
	itemActionDownvote
	itemActionFavorite
	itemActionFlag
	itemActionHide
)

type itemActionKey struct {
	itemID int
	kind   itemActionKind
}

// itemActionsModel keeps the vote and favorite state Hacker News rendered
// for the items on a story page and performs those actions with the
// account's web session. The Hacker News API has no write endpoints or
// viewer state, so the item page's own links are the source of truth.
type itemActionsModel struct {
	session accountSession
	pageID  int

	states  *ui.Signal[map[int]hnweb.ItemActions]
	pending *ui.Signal[map[itemActionKey]bool]
	loaded  *ui.Signal[bool]

	c        *ui.Context
	username string
	gen      int
	loading  bool

	// onApplied tells the story page that the item page confirmed a write.
	// Its read-API data may still need refreshing.
	onApplied func(c *ui.Context, itemID int, kind itemActionKind, desired bool)
}

func newItemActionsModel(session accountSession, pageID int) *itemActionsModel {
	return &itemActionsModel{
		session: session,
		pageID:  pageID,
		states:  ui.NewSignalFunc[map[int]hnweb.ItemActions](nil, maps.Equal),
		pending: ui.NewSignalFunc[map[itemActionKey]bool](nil, maps.Equal),
		loaded:  ui.NewSignal(false),
	}
}

// Start reads the item page's action links once the reader is signed in.
// Calling it again after the window's view is remade retries a prefetch
// that did not finish, while a successful prefetch is kept.
func (m *itemActionsModel) Start(c *ui.Context, username string) {
	if c == nil || username == "" {
		return
	}
	if m.username != username {
		m.username = username
		m.states.Set(nil)
		m.pending.Set(nil)
		m.loaded.Set(false)
		m.loading = false
		m.gen++
	}
	if c == m.c && (m.loaded.Peek() || m.loading) {
		return
	}
	m.c = c
	if m.loaded.Peek() {
		return
	}
	m.loading = true
	m.gen++
	gen := m.gen
	m.fetchStates(c, gen, m.pageID)
}

func (m *itemActionsModel) fetchStates(c *ui.Context, gen, pageID int) {
	cookies, err := m.session.Cookies()
	if err != nil || len(cookies) == 0 {
		m.loading = false
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), itemActionTimeout)
		defer cancel()
		states, err := m.session.ItemActionStates(ctx, cookies, pageID)
		c.Post(func() {
			if gen != m.gen {
				return
			}
			m.loading = false
			if err != nil {
				return
			}
			m.merge(states, pageID == m.pageID)
			m.loaded.Set(true)
		})
	}()
}

func (m *itemActionsModel) merge(states map[int]hnweb.ItemActions, withThreadInfo bool) {
	if len(states) == 0 {
		return
	}
	current := m.states.Peek()
	next := maps.Clone(current)
	if next == nil {
		next = make(map[int]hnweb.ItemActions, len(states))
	}
	changed := false
	for id, state := range states {
		if !withThreadInfo {
			// Only the story's own discussion page carries the reply forms
			// and comment management links. A lazy comment page or an action
			// answer must not erase what that page said.
			if old, ok := next[id]; ok {
				state.Reply = old.Reply
				state.ReplyKnown = old.ReplyKnown
				if state.Edit == "" {
					state.Edit = old.Edit
				}
				if state.Delete == "" {
					state.Delete = old.Delete
				}
			} else {
				state.Reply = false
				state.ReplyKnown = false
			}
		}
		if old, ok := next[id]; !ok || old != state {
			next[id] = state
			changed = true
		}
	}
	if changed {
		m.states.Set(next)
	}
}

func (m *itemActionsModel) pendingFor(itemID int, kind itemActionKind) bool {
	return m.pending.Get()[itemActionKey{itemID: itemID, kind: kind}]
}

func (m *itemActionsModel) setPending(key itemActionKey, value bool) {
	next := maps.Clone(m.pending.Peek())
	if next == nil {
		next = make(map[itemActionKey]bool)
	}
	if value {
		next[key] = true
	} else {
		delete(next, key)
	}
	m.pending.Set(next)
}

func (m *itemActionsModel) clearPending(key itemActionKey) {
	m.setPending(key, false)
}

func (m *itemActionsModel) ToggleVote(c *ui.Context, itemID int) {
	m.act(c, itemID, itemActionVote)
}

func (m *itemActionsModel) ToggleFavorite(c *ui.Context, itemID int) {
	m.act(c, itemID, itemActionFavorite)
}

func (m *itemActionsModel) ToggleDownvote(c *ui.Context, itemID int) {
	m.act(c, itemID, itemActionDownvote)
}

func (m *itemActionsModel) ToggleFlag(c *ui.Context, itemID int) {
	m.act(c, itemID, itemActionFlag)
}

func (m *itemActionsModel) ToggleHide(c *ui.Context, itemID int) {
	m.act(c, itemID, itemActionHide)
}

func (m *itemActionsModel) act(c *ui.Context, itemID int, kind itemActionKind) {
	if c == nil || itemID <= 0 {
		return
	}
	key := itemActionKey{itemID: itemID, kind: kind}
	if m.pendingFor(itemID, kind) {
		return
	}
	cookies, err := m.session.Cookies()
	if err != nil || len(cookies) == 0 {
		m.toastError(c, kind, hnweb.ErrSignedOut)
		return
	}
	m.setPending(key, true)
	current, known := m.states.Peek()[itemID]
	if known {
		if link, ok := actionToggleLink(kind, current); ok {
			m.perform(c, cookies, itemID, kind, link, actionToggleDesired(kind, current), key)
			return
		}
	}
	// The story page had no link for this item (a comment beyond its first
	// page, or a comment's favorite which Hacker News shows only on the
	// comment's own page). Ask for that item's page before acting.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), itemActionTimeout)
		defer cancel()
		fetched, err := m.session.ItemActionStates(ctx, cookies, itemID)
		c.Post(func() {
			if err != nil {
				m.clearPending(key)
				m.toastError(c, kind, err)
				return
			}
			m.merge(fetched, false)
			state := m.states.Peek()[itemID]
			link, ok := actionToggleLink(kind, state)
			if !ok {
				m.clearPending(key)
				m.toastError(c, kind, errors.New("action unavailable"))
				return
			}
			if !actionToggleDesired(kind, state) {
				// The first look at an unknown item found it already in
				// the state a tap would ask for; keep it that way instead
				// of undoing it on the first tap.
				m.clearPending(key)
				return
			}
			m.perform(c, cookies, itemID, kind, link, true, key)
		})
	}()
}

// actionToggleLink returns the link that changes the item's state in kind,
// when the page offered one.
func actionToggleLink(kind itemActionKind, state hnweb.ItemActions) (string, bool) {
	switch kind {
	case itemActionVote:
		if !state.HasVote() {
			return "", false
		}
		return state.VoteURL(), true
	case itemActionDownvote:
		if !state.HasDownvote() {
			return "", false
		}
		return state.DownvoteURL(), true
	case itemActionFavorite:
		if !state.FavoriteKnown || !state.HasFavorite() {
			return "", false
		}
		return state.FavoriteURL(), true
	case itemActionFlag:
		if !state.HasFlag() {
			return "", false
		}
		return state.FlagURL(), true
	case itemActionHide:
		if !state.HasHide() {
			return "", false
		}
		return state.HideURL(), true
	default:
		return "", false
	}
}

// actionToggleDesired is the state a toggle from state would ask for.
func actionToggleDesired(kind itemActionKind, state hnweb.ItemActions) bool {
	switch kind {
	case itemActionVote:
		return !state.Voted()
	case itemActionDownvote:
		return !state.Downvoted()
	case itemActionFavorite:
		return !state.Favorited()
	case itemActionFlag:
		return !state.Flagged()
	case itemActionHide:
		return !state.Hidden()
	default:
		return false
	}
}

func (m *itemActionsModel) perform(c *ui.Context, cookies []*http.Cookie, itemID int, kind itemActionKind, link string, desired bool, key itemActionKey) {
	referer := hnweb.DefaultBaseURL + "/item?id=" + strconv.Itoa(itemID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), itemActionTimeout)
		defer cancel()
		updated, err := m.session.PerformAction(ctx, cookies, link, referer)
		var fetched map[int]hnweb.ItemActions
		if err == nil {
			if _, ok := updated[itemID]; !ok {
				// A vote link carries a goto back to an item page, but a
				// favorite may answer without one. Confirm the state on
				// the item page if the answer did not include it.
				fetched, err = m.session.ItemActionStates(ctx, cookies, itemID)
			}
		}
		c.Post(func() {
			if err != nil {
				m.clearPending(key)
				m.toastError(c, kind, err)
				return
			}
			m.merge(updated, false)
			m.merge(fetched, false)
			state := m.states.Peek()[itemID]
			if !actionStateReached(kind, state, desired) {
				m.clearPending(key)
				m.toastError(c, kind, errActionNotApplied)
				return
			}
			m.clearPending(key)
			m.toastApplied(c, kind, desired)
			if m.onApplied != nil {
				m.onApplied(c, itemID, kind, desired)
			}
		})
	}()
}

func actionStateReached(kind itemActionKind, state hnweb.ItemActions, desired bool) bool {
	switch kind {
	case itemActionVote:
		if desired {
			return state.Voted()
		}
		return state.HasVote() && !state.Voted()
	case itemActionDownvote:
		if desired {
			return state.Downvoted()
		}
		return state.HasDownvote() && !state.Downvoted()
	case itemActionFavorite:
		if desired {
			return state.Favorited()
		}
		return state.HasFavorite() && !state.Favorited()
	case itemActionFlag:
		if desired {
			return state.Flagged()
		}
		return state.HasFlag() && !state.Flagged()
	case itemActionHide:
		if desired {
			return state.Hidden()
		}
		return state.HasHide() && !state.Hidden()
	default:
		return false
	}
}

func (m *itemActionsModel) toastApplied(c *ui.Context, kind itemActionKind, desired bool) {
	switch kind {
	case itemActionFlag:
		if desired {
			appToast(c, toastKindSuccess, locales.ActionFlaggedNotice())
		} else {
			appToast(c, toastKindSuccess, locales.ActionUnflaggedNotice())
		}
	case itemActionHide:
		if desired {
			appToast(c, toastKindSuccess, locales.ActionHiddenNotice())
		} else {
			appToast(c, toastKindSuccess, locales.ActionUnhiddenNotice())
		}
	}
}

func (m *itemActionsModel) toastError(c *ui.Context, kind itemActionKind, err error) {
	var message string
	switch {
	case errors.Is(err, hnweb.ErrSignedOut):
		message = locales.ActionSignInRequired()
	case errors.Is(err, hnweb.ErrRateLimited):
		message = locales.ActionRateLimited()
	case errors.Is(err, errActionNotApplied) && kind == itemActionVote:
		message = locales.ActionVoteNotApplied()
	case errors.Is(err, errActionNotApplied) && kind == itemActionDownvote:
		message = locales.ActionDownvoteNotApplied()
	case errors.Is(err, errActionNotApplied) && kind == itemActionFlag:
		message = locales.ActionFlagNotApplied()
	case errors.Is(err, errActionNotApplied) && kind == itemActionHide:
		message = locales.ActionHideNotApplied()
	case kind == itemActionVote:
		message = locales.ActionUpvoteFailed()
	case kind == itemActionDownvote:
		message = locales.ActionDownvoteFailed()
	case kind == itemActionFlag:
		message = locales.ActionFlagFailed()
	case kind == itemActionHide:
		message = locales.ActionHideFailed()
	default:
		message = locales.ActionFavoriteFailed()
	}
	appToast(c, writeErrorToastKind(err), message)
}
