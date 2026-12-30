package app

import (
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

// commentDeleteSheet asks the reader to confirm one deletion. The actual
// request runs after the sheet closes, so a failure is reported with a
// toast and leaves the comment in the thread.
func (d *storyDetail) commentDeleteSheet(c *ui.Context) {
	m := d.deleter
	if m == nil {
		return
	}
	mobile.ActionSheet(m.open, mobile.ActionSheetOptions{
		Title:  locales.CommentDeleteTitle(),
		Cancel: locales.ActionCancel(),
	}, mobile.Action{
		Label:       locales.ActionDelete(),
		Destructive: true,
		OnTap:       func() { m.Confirm(c) },
	})
}

func (d *storyDetail) commentEditButton(n *commentNode, c *ui.Context) {
	if d.composer == nil {
		return
	}
	btn := ui.ButtonBase().
		Label(locales.ActionEditComment()).
		Style(commentActionButtonStyle).
		OnClick(func() { d.composer.OpenEdit(c, n.id) })
	btn.Children(func() {
		ui.Icon(iconEdit).Style(s.Width(17), s.Height(17), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.ActionEdit()).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.TextMuted),
		)
	})
}

func (d *storyDetail) commentDeleteButton(n *commentNode) {
	if d.deleter == nil {
		return
	}
	btn := ui.ButtonBase().
		Label(locales.ActionDeleteComment()).
		Style(commentActionButtonStyle).
		Disabled(d.deleter.busy).
		OnClick(func() { d.deleter.Open(commentDeleteTarget{id: n.id}) })
	btn.Children(func() {
		ui.Icon(iconDelete).Style(s.Width(17), s.Height(17), s.TextColor(s.Palette.Danger))
		ui.Text(locales.ActionDelete()).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Medium),
			s.TextColor(s.Palette.Danger),
		)
	})
}
