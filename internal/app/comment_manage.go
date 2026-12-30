package app

import (
	"context"

	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

type commentDeleteTarget struct {
	id int
}

// commentDeleter confirms deleting one of the reader's own comments and
// performs the request. The comment itself stays in the thread so a
// successful request can refresh it; HN's read API may take a moment to
// show the deletion.
type commentDeleter struct {
	app     *App
	detail  *storyDetail
	storyID int
	open    *ui.Signal[bool]
	target  *ui.Signal[commentDeleteTarget]
	busy    *ui.Signal[bool]
}

func newCommentDeleter(a *App, d *storyDetail, storyID int) *commentDeleter {
	return &commentDeleter{
		app:     a,
		detail:  d,
		storyID: storyID,
		open:    ui.NewSignal(false),
		target:  ui.NewSignal(commentDeleteTarget{}),
		busy:    ui.NewSignal(false),
	}
}

func (m *commentDeleter) Open(target commentDeleteTarget) {
	if m == nil || target.id <= 0 || m.busy.Peek() {
		return
	}
	m.target.Set(target)
	m.open.Set(true)
}

func (m *commentDeleter) Confirm(c *ui.Context) {
	if m == nil || c == nil || m.busy.Peek() {
		return
	}
	target := m.target.Peek()
	if target.id <= 0 {
		return
	}
	cookies, err := m.app.account.session.Cookies()
	if err != nil || len(cookies) == 0 {
		appToast(c, toastKindWarning, locales.ActionSignInRequired())
		return
	}
	m.busy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commentRequestTimeout)
		defer cancel()
		err := m.app.account.session.DeleteComment(ctx, cookies, target.id, m.storyID)
		c.Post(func() {
			m.busy.Set(false)
			if err != nil {
				appToast(c, writeErrorToastKind(err), describeCommentDeleteError(err))
				return
			}
			appToast(c, toastKindInfo, locales.CommentDeletedNotice())
			m.detail.applyCommentDeleted(target.id)
			m.detail.compensateDeletedComment(c, target.id)
		})
	}()
}
