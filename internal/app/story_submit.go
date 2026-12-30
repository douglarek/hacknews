package app

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const (
	storySubmitTimeout  = 30 * time.Second
	storyTitleMaxLength = 80
)

// storySubmitter owns the account's story-submission form and request.
// The form stays in its model while the sheet closes, so a failed submit
// keeps the draft for a retry and a reopen does not lose it.
type storySubmitter struct {
	app *App

	open       *ui.Signal[bool]
	title      *ui.Signal[string]
	link       *ui.Signal[string]
	text       *ui.Signal[string]
	submitting *ui.Signal[bool]
	errMsg     *ui.Signal[string]

	onSubmitted func(story hnweb.SubmittedStory, title, link, text string)
}

func newStorySubmitter(a *App) *storySubmitter {
	return &storySubmitter{
		app:        a,
		open:       ui.NewSignal(false),
		title:      ui.NewSignal(""),
		link:       ui.NewSignal(""),
		text:       ui.NewSignal(""),
		submitting: ui.NewSignal(false),
		errMsg:     ui.NewSignal(""),
	}
}

func (m *storySubmitter) Open() {
	if m == nil || m.submitting.Peek() {
		return
	}
	m.errMsg.Set("")
	m.open.Set(true)
}

func (m *storySubmitter) Close() {
	if m == nil || m.submitting.Peek() {
		return
	}
	m.open.Set(false)
}

// Submit sends the form to Hacker News and keeps the draft until the site
// accepts it. A successful submit clears the form and closes the sheet.
func (m *storySubmitter) Submit(c *ui.Context) {
	if m == nil || c == nil || m.submitting.Peek() {
		return
	}
	title := strings.TrimSpace(m.title.Peek())
	link := strings.TrimSpace(m.link.Peek())
	text := m.text.Peek()
	if message := storySubmitValidation(title, link, text); message != "" {
		m.errMsg.Set(message)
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
		ctx, cancel := context.WithTimeout(context.Background(), storySubmitTimeout)
		defer cancel()
		story, err := m.app.account.session.SubmitStory(ctx, cookies, title, link, text)
		c.Post(func() {
			m.submitting.Set(false)
			if err != nil {
				m.errMsg.Set(describeStorySubmitError(err))
				return
			}
			m.title.Set("")
			m.link.Set("")
			m.text.Set("")
			m.errMsg.Set("")
			m.open.Set(false)
			appToast(c, toastKindSuccess, locales.StorySubmitted())
			if m.onSubmitted != nil {
				m.onSubmitted(story, title, link, text)
			}
		})
	}()
}

func storySubmitValidation(title, link, text string) string {
	switch {
	case title == "":
		return locales.StorySubmitTitleRequired()
	case utf8.RuneCountInString(title) > storyTitleMaxLength:
		return locales.StorySubmitTitleTooLong()
	case link == "" && strings.TrimSpace(text) == "":
		return locales.StorySubmitTargetRequired()
	default:
		return ""
	}
}

func describeStorySubmitError(err error) string {
	if errors.Is(err, hnweb.ErrStoryNotSubmitted) {
		return locales.StorySubmitRejected()
	}
	return describeCommentActionError(err, locales.StorySubmitFailed())
}

// seedSubmittedStory makes the just-submitted story openable from the
// submissions list before the read API has caught up with the write.
func (a *App) seedSubmittedStory(item hnweb.ActivityItem, text string) {
	if a == nil || item.ID <= 0 {
		return
	}
	if _, ok := a.stories[item.ID]; ok {
		return
	}
	story := activityStory(item)
	if strings.TrimSpace(text) != "" {
		story.Text = commentPreviewHTML(text)
	}
	a.stories[item.ID] = storyRoute{story: story}
}
