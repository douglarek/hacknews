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

const commentPostTimeout = 30 * time.Second

// commentTarget names what a composer adds to: a story (a new root
// comment) or a comment (a reply).
type commentTarget struct {
	parent int
	author string
	story  bool
}

// commentComposer owns one page's comment drafts and submission state.
// A draft is kept per target, so cancelling or dismissing the sheet does
// not lose what the reader wrote; a failed post keeps it on screen.
type commentComposer struct {
	app     *App
	detail  *storyDetail
	storyID int

	open       *ui.Signal[bool]
	target     *ui.Signal[commentTarget]
	draft      *ui.Signal[string]
	submitting *ui.Signal[bool]
	errMsg     *ui.Signal[string]

	drafts map[int]string
}

func newCommentComposer(a *App, d *storyDetail, storyID int) *commentComposer {
	return &commentComposer{
		app:        a,
		detail:     d,
		storyID:    storyID,
		open:       ui.NewSignal(false),
		target:     ui.NewSignal(commentTarget{}),
		draft:      ui.NewSignal(""),
		submitting: ui.NewSignal(false),
		errMsg:     ui.NewSignal(""),
		drafts:     make(map[int]string),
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
	m.errMsg.Set("")
	m.target.Set(target)
	m.draft.Set(m.drafts[target.parent])
	m.open.Set(true)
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
	text := m.draft.Peek()
	if strings.TrimSpace(text) == "" {
		delete(m.drafts, target.parent)
		return
	}
	m.drafts[target.parent] = text
}

// Submit posts the editor's text to Hacker News. The draft stays on
// screen until the site accepts it, so a failure can be retried without
// retyping; a successful post refreshes the discussion.
func (m *commentComposer) Submit(c *ui.Context) {
	if m == nil || c == nil || m.submitting.Peek() {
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
	m.errMsg.Set("")
	m.submitting.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commentPostTimeout)
		defer cancel()
		err := m.app.account.session.PostComment(ctx, cookies, target.parent, m.storyID, text)
		c.Post(func() {
			m.submitting.Set(false)
			sameTarget := m.target.Peek().parent == target.parent
			if err != nil {
				message := describeCommentPostError(err)
				if sameTarget && m.open.Peek() {
					m.errMsg.Set(message)
				} else {
					c.Toast(message)
				}
				return
			}
			delete(m.drafts, target.parent)
			if sameTarget {
				m.draft.Set("")
				m.open.Set(false)
			}
			m.refreshAfterPost()
		})
	}()
}

func (m *commentComposer) refreshAfterPost() {
	if m.detail != nil {
		m.detail.refreshAfterPost()
	}
}

func describeCommentPostError(err error) string {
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
	if httpErr, ok := errors.AsType[*hnweb.HTTPError](err); ok {
		return locales.FeedErrHTTP(httpErr.Status)
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return locales.FeedErrTimeout()
	case errors.Is(err, context.Canceled):
		return locales.FeedErrCanceled()
	default:
		return locales.CommentPostFailed()
	}
}
