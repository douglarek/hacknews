package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const commentRequestTimeout = 30 * time.Second

// commentTarget names what a composer adds to: a story (a new root
// comment), a comment (a reply), or an existing comment being edited.
type commentTarget struct {
	parent int
	author string
	story  bool
	edit   bool
}

type commentDraftKey struct {
	parent int
	edit   bool
}

// commentComposer owns one page's comment drafts and submission state.
// A draft is kept per target, so cancelling or dismissing the sheet does
// not lose what the reader wrote; a failed post keeps it on screen.
type commentComposer struct {
	app     *App
	detail  *storyDetail
	storyID int

	open        *ui.Signal[bool]
	target      *ui.Signal[commentTarget]
	draft       *ui.Signal[string]
	submitting  *ui.Signal[bool]
	editLoading *ui.Signal[bool]
	errMsg      *ui.Signal[string]

	drafts      map[commentDraftKey]string
	editLoadGen int
}

func newCommentComposer(a *App, d *storyDetail, storyID int) *commentComposer {
	return &commentComposer{
		app:         a,
		detail:      d,
		storyID:     storyID,
		open:        ui.NewSignal(false),
		target:      ui.NewSignal(commentTarget{}),
		draft:       ui.NewSignal(""),
		submitting:  ui.NewSignal(false),
		editLoading: ui.NewSignal(false),
		errMsg:      ui.NewSignal(""),
		drafts:      make(map[commentDraftKey]string),
	}
}

// Open shows the editor for target, restoring a draft left for it.
func (m *commentComposer) Open(target commentTarget) {
	if m == nil || target.parent <= 0 {
		return
	}
	if m.open.Peek() {
		m.saveDraft()
	}
	m.editLoadGen++
	m.editLoading.Set(false)
	m.errMsg.Set("")
	m.target.Set(target)
	m.draft.Set(m.drafts[commentDraftKey{parent: target.parent}])
	m.open.Set(true)
}

// OpenEdit shows the editor for one of the reader's comments. HN's edit
// form carries the raw text, so it is loaded from HN before editing; a
// draft left from an earlier failed edit is shown instead.
func (m *commentComposer) OpenEdit(c *ui.Context, commentID int) {
	if m == nil || c == nil || commentID <= 0 {
		return
	}
	if m.open.Peek() {
		m.saveDraft()
	}
	m.editLoadGen++
	gen := m.editLoadGen
	m.editLoading.Set(false)
	m.errMsg.Set("")
	target := commentTarget{parent: commentID, edit: true}
	key := commentDraftKey{parent: commentID, edit: true}
	if text, ok := m.drafts[key]; ok {
		m.target.Set(target)
		m.draft.Set(text)
		m.open.Set(true)
		return
	}
	cookies, err := m.app.account.session.Cookies()
	if err != nil || len(cookies) == 0 {
		appToast(c, toastKindWarning, locales.ActionSignInRequired())
		return
	}
	m.target.Set(target)
	m.draft.Set("")
	m.editLoading.Set(true)
	m.open.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commentRequestTimeout)
		defer cancel()
		text, err := m.app.account.session.CommentEditText(ctx, cookies, commentID)
		c.Post(func() {
			if gen != m.editLoadGen || m.target.Peek() != target {
				return
			}
			m.editLoading.Set(false)
			if err != nil {
				if m.open.Peek() {
					m.open.Set(false)
					appToast(c, writeErrorToastKind(err), describeCommentEditError(err))
				}
				return
			}
			if m.open.Peek() {
				m.draft.Set(text)
			}
		})
	}()
}

func (m *commentComposer) Close() {
	if m == nil {
		return
	}
	m.open.Set(false)
}

// saveDraft keeps the editor's text for its current target. It is called
// when the sheet goes away, including when the reader dismisses it by
// dragging it down.
func (m *commentComposer) saveDraft() {
	if m == nil {
		return
	}
	target := m.target.Peek()
	if target.parent <= 0 {
		return
	}
	key := commentDraftKey{parent: target.parent, edit: target.edit}
	text := m.draft.Peek()
	if strings.TrimSpace(text) == "" {
		delete(m.drafts, key)
		return
	}
	m.drafts[key] = text
}

// Submit posts the editor's text to Hacker News. The draft stays on
// screen until the site accepts it, so a failure can be retried without
// retyping; a successful post refreshes the discussion.
func (m *commentComposer) Submit(c *ui.Context) {
	if m == nil || c == nil || m.submitting.Peek() || m.editLoading.Peek() {
		return
	}
	target := m.target.Peek()
	if target.parent <= 0 {
		return
	}
	text := m.draft.Peek()
	if strings.TrimSpace(text) == "" {
		m.errMsg.Set(locales.CommentComposeEmpty())
		return
	}
	cookies, err := m.app.account.session.Cookies()
	if err != nil || len(cookies) == 0 {
		m.errMsg.Set(locales.ActionSignInRequired())
		return
	}
	var oldKids []int
	if !target.edit && m.detail != nil {
		// Snapshot before the write starts: a concurrent refresh must not
		// make the new comment look like it was already there.
		oldKids = m.detail.commentKids(target.parent)
	}
	m.errMsg.Set("")
	m.submitting.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commentRequestTimeout)
		defer cancel()
		var err error
		if target.edit {
			err = m.app.account.session.EditComment(ctx, cookies, target.parent, text)
		} else {
			err = m.app.account.session.PostComment(ctx, cookies, target.parent, m.storyID, text)
		}
		c.Post(func() {
			m.submitting.Set(false)
			sameTarget := m.target.Peek() == target
			if err != nil {
				message := describeCommentPostError(err)
				if target.edit {
					message = describeCommentEditError(err)
				}
				if sameTarget && m.open.Peek() {
					m.errMsg.Set(message)
				} else {
					appToast(c, writeErrorToastKind(err), message)
				}
				return
			}
			delete(m.drafts, commentDraftKey{parent: target.parent, edit: target.edit})
			if sameTarget {
				m.draft.Set("")
				m.open.Set(false)
			}
			if m.detail != nil {
				if target.edit {
					m.detail.applyCommentEdit(c, target.parent, text)
				} else {
					m.detail.applyPostedComment(c, target.parent, m.app.account.state.Peek().username, text, oldKids)
				}
			}
		})
	}()
}

func describeCommentPostError(err error) string {
	return describeCommentActionError(err, locales.CommentPostFailed())
}

func describeCommentEditError(err error) string {
	return describeCommentActionError(err, locales.CommentEditFailed())
}

func describeCommentDeleteError(err error) string {
	return describeCommentActionError(err, locales.CommentDeleteFailed())
}

func describeCommentActionError(err error, fallback string) string {
	if errors.Is(err, hnweb.ErrSignedOut) {
		return locales.ActionSignInRequired()
	}
	if errors.Is(err, hnweb.ErrRateLimited) {
		return locales.ActionRateLimited()
	}
	if errors.Is(err, hnweb.ErrCommentNotPosted) {
		return locales.CommentPostRejected()
	}
	if errors.Is(err, hnweb.ErrCommentUnavailable) {
		return locales.CommentUnavailable()
	}
	if errors.Is(err, hnweb.ErrCommentEditUnavailable) {
		return locales.CommentEditUnavailable()
	}
	if errors.Is(err, hnweb.ErrCommentDeleteUnavailable) {
		return locales.CommentDeleteUnavailable()
	}
	if errors.Is(err, hnweb.ErrCommentEditRejected) {
		return locales.CommentEditFailed()
	}
	if errors.Is(err, hnweb.ErrCommentDeleteRejected) {
		return locales.CommentDeleteFailed()
	}
	if httpErr, ok := errors.AsType[*hnweb.HTTPError](err); ok {
		return locales.FeedErrHTTP(httpErr.Status)
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return locales.FeedErrTimeout()
	case errors.Is(err, context.Canceled):
		return locales.FeedErrCanceled()
	default:
		return fallback
	}
}
