package app

import (
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

var (
	storySubmitBodyStyle = s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.Gap(10),
		s.Padding(6, 16, 12, 16),
	)
	storySubmitFieldBaseStyle = s.Of(
		s.Width(s.Fill),
		s.MinHeight(44),
		s.Padding(10, 12),
		s.Radius(12),
		s.FontSize(15),
		s.TextColor(s.Palette.Text),
		s.Background(s.Palette.Surface),
		s.Focused(s.BorderColor(brand)),
	)
	storySubmitTextAreaStyle = s.Of(
		storySubmitFieldBaseStyle,
		s.MinHeight(110),
		s.LineHeight(1.45),
	)
)

// storySubmitterTopBarAction puts the submit control in the submissions
// page's top bar. Hacker News only accepts submissions from a signed-in
// session, so the control appears once the page knows the reader is in.
func storySubmitterTopBarAction(m *storySubmitter) {
	if m == nil {
		return
	}
	ui.Show(func() bool {
		return activitySignedIn(m.app.account.state.Get())
	}, func() {
		iconAction(iconPlus, locales.ActionSubmitStory(), m.Open)
	})
}

// storySubmitterSheet keeps the submission form mounted under the
// submissions list. The model owns its fields, so closing the sheet or
// reopening it keeps the draft.
func (a *App) storySubmitterSheet(c *ui.Context, m *storySubmitter) {
	if m == nil {
		return
	}
	mobile.Sheet(m.open, mobile.SheetOptions{
		Detents: []float32{0.92},
		Label:   locales.ActionSubmitStory(),
	}, func() {
		m.submitBody(c)
	})
}

func (m *storySubmitter) submitBody(c *ui.Context) {
	clearError := func() {
		if m.errMsg.Peek() != "" {
			m.errMsg.Set("")
		}
	}
	ui.Column().Style(storySubmitBodyStyle).Children(func() {
		ui.Text(locales.ActionSubmitStory()).Style(
			s.FontSize(17),
			s.FontWeight(s.Semibold),
			s.MaxLines(1),
		)
		ui.Text(locales.StorySubmitHint()).Style(
			metaText,
			s.LineHeight(1.35),
		)
		ui.ScrollView().
			Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).
			Scrollbars(false).
			Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					title := ui.TextInput(m.title).
						Placeholder(locales.StorySubmitTitlePlaceholder()).
						Label(locales.StorySubmitTitleLabel()).
						OnChange(clearError).
						AutoFocus()
					title.Style(storySubmitFieldBaseStyle).Disabled(m.submitting)

					link := ui.TextInput(m.link).
						Placeholder(locales.StorySubmitURLPlaceholder()).
						Keyboard(ui.KeyboardURL).
						OnChange(clearError).
						Label(locales.StorySubmitURLLabel())
					link.Style(storySubmitFieldBaseStyle).Disabled(m.submitting)

					text := ui.TextArea(m.text).
						Placeholder(locales.StorySubmitTextPlaceholder()).
						Label(locales.StorySubmitTextLabel()).
						OnChange(clearError)
					text.Style(storySubmitTextAreaStyle).Disabled(m.submitting)
				})
			})
		ui.Show(func() bool { return m.errMsg.Get() != "" }, func() {
			ui.Text(func() string { return m.errMsg.Get() }).Style(
				commentComposeErrorStyle,
				s.NoShrink(true),
			)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.NoShrink(true)).Children(func() {
			cancel := ui.ButtonBase().
				Label(locales.ActionCancel()).
				Style(commentCancelButtonStyle).
				Disabled(m.submitting).
				OnClick(m.Close)
			cancel.Children(func() {
				ui.Text(locales.ActionCancel()).Style(
					s.FontSize(14.5),
					s.FontWeight(s.Semibold),
					s.NoWrap(true),
				)
			})
			submit := ui.ButtonBase().
				Label(locales.StorySubmitButton()).
				Style(commentPostButtonStyle).
				Disabled(m.submitting).
				OnClick(func() { m.Submit(c) })
			submit.Children(func() {
				ui.Show(m.submitting, func() {
					ui.Spinner().Style(s.Width(18), s.Height(18), s.TextColor(onBrand))
				}, func() {
					ui.Text(locales.StorySubmitButton()).Style(
						s.FontSize(14.5),
						s.FontWeight(s.Semibold),
						s.NoWrap(true),
					)
				})
			})
		})
	})
}
