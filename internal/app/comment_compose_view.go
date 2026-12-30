package app

import (
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

var (
	commentComposerBodyStyle = s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.Gap(10),
		s.Padding(6, 16, 12, 16),
	)
	commentComposeInputStyle = s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.MinWidth(0),
		s.MinHeight(120),
		s.Padding(10, 12),
		s.Radius(12),
		s.FontSize(15),
		s.LineHeight(1.45),
		s.TextColor(s.Palette.Text),
		s.Background(s.Palette.Surface),
		s.Focused(s.BorderColor(brand)),
	)
	commentComposeErrorStyle = s.Of(
		s.FontSize(13),
		s.TextColor(s.Palette.Danger),
		s.LineHeight(1.35),
	)
	commentCancelButtonStyle = s.Of(
		softButtonStyle,
		s.Grow(1),
		s.MinHeight(44),
		s.Disabled(s.Opacity(0.55)),
	)
	commentPostButtonStyle = s.Of(
		primaryActionStyle,
		s.Grow(1),
		s.MinHeight(44),
		s.Disabled(s.Opacity(0.55)),
	)
)

// commentComposerSheet makes the page's editor sheet. It stays mounted
// under the story list; opening or closing it animates the sheet over the
// discussion without changing the page's scroll or comment state.
func (d *storyDetail) commentComposerSheet(c *ui.Context) {
	m := d.composer
	if m == nil {
		return
	}
	ui.Watch(m.open.Get, func(open, _ bool) {
		if !open {
			m.saveDraft()
		}
	})
	mobile.Sheet(m.open, mobile.SheetOptions{
		Detents: []float32{0.85},
		Label:   locales.CommentComposerLabel(),
	}, func() {
		m.composerBody(c)
	})
}

func (m *commentComposer) composerBody(c *ui.Context) {
	storyTitle := func() string { return m.detail.story.Get().Title }
	submitLabel := func() string {
		if m.target.Get().edit {
			return locales.ActionSaveComment()
		}
		return locales.ActionPostComment()
	}
	ui.Column().Style(commentComposerBodyStyle).Children(func() {
		ui.Text(func() string {
			target := m.target.Get()
			if target.edit {
				return locales.ActionEditComment()
			}
			if target.story {
				return locales.ActionAddComment()
			}
			return locales.ActionReplyTo(target.author)
		}).Style(
			s.FontSize(17),
			s.FontWeight(s.Semibold),
			s.MaxLines(1),
		)
		ui.Show(func() bool { return storyTitle() != "" }, func() {
			ui.Text(storyTitle).Style(metaText, s.MaxLines(2), s.LineHeight(1.35))
		})
		ui.Show(m.editLoading, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				ui.Spinner().Style(s.Width(20), s.Height(20))
				ui.Text(locales.CommentEditLoading()).Style(metaText)
			})
		}, func() {
			area := ui.TextArea(m.draft).
				Placeholder(locales.CommentComposePlaceholder()).
				OnChange(func() {
					if m.errMsg.Peek() != "" {
						m.errMsg.Set("")
					}
				}).
				Label(locales.CommentInputLabel()).
				AutoFocus()
			area.Style(commentComposeInputStyle).Disabled(m.submitting)
			ui.Show(func() bool { return m.errMsg.Get() != "" }, func() {
				ui.Text(func() string { return m.errMsg.Get() }).Style(commentComposeErrorStyle)
			})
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
			post := ui.ButtonBase().
				Label(submitLabel).
				Style(commentPostButtonStyle).
				Disabled(func() bool { return m.submitting.Get() || m.editLoading.Get() }).
				OnClick(func() { m.Submit(c) })
			post.Children(func() {
				ui.Show(m.submitting, func() {
					ui.Spinner().Style(s.Width(18), s.Height(18), s.TextColor(onBrand))
				}, func() {
					ui.Text(submitLabel).Style(
						s.FontSize(14.5),
						s.FontWeight(s.Semibold),
						s.NoWrap(true),
					)
				})
			})
		})
	})
}

// storyTopBarActions puts the story's comment action beside the refresh
// button. Focus pages reach reply through the comment itself, so they keep
// only the refresh button.
func storyTopBarActions(d *storyDetail) {
	if d == nil {
		return
	}
	reply := d.replyShown(d.story.Peek().ID)
	ui.Show(func() bool {
		return !d.focused && d.composer != nil &&
			activitySignedIn(d.app.account.state.Get()) && reply()
	}, func() {
		label := locales.ActionAddComment()
		btn := ui.ButtonBase().Label(label).Tooltip(label).Style(iconButtonStyle)
		btn.OnClick(func() {
			story := d.story.Peek()
			if story.ID <= 0 {
				return
			}
			d.composer.Open(commentTarget{parent: story.ID, story: true})
		})
		btn.Children(func() {
			ui.Icon(iconChat).Style(s.Width(20), s.Height(20))
		})
	})
	refreshCommentsButton(d)
}

// commentReplyButton opens the composer as a reply to n.
func (d *storyDetail) commentReplyButton(n *commentNode) {
	if d.composer == nil {
		return
	}
	author := commentAuthor(n.item)
	label := locales.ActionReplyTo(author)
	btn := ui.ButtonBase().
		Label(label).
		Style(commentActionButtonStyle).
		OnClick(func() {
			d.composer.Open(commentTarget{parent: n.id, author: author})
		})
	btn.Children(func() {
		ui.Icon(iconChat).Style(s.Width(17), s.Height(17), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.ActionReply()).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.TextMuted),
		)
	})
}
