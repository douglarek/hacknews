package app

import (
	"strings"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	replyToggleStyle = s.Of(
		softButtonStyle,
		s.Padding(7, 10),
		s.MinHeight(38),
		s.Radius(10),
		s.FontSize(13),
	)
	inlineMoreStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Gap(6),
		s.Padding(8, 0),
		s.MinHeight(42),
		s.Background(s.Palette.Background),
		s.TextColor(brand),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
	rootMoreStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(7),
		s.Padding(20, 16),
		s.MinHeight(56),
		s.Background(s.Palette.Background),
		s.TextColor(brand),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
	inlineCodeRunStyle = s.Of(
		s.Font("monospace"),
		s.FontSize(13.5),
		s.Background(s.Palette.Surface),
		s.Padding(1, 4),
		s.Radius(4),
		// A long identifier in a sentence wraps instead of pushing the
		// paragraph past the edge; ordinary prose keeps its word breaks.
		s.BreakAll(true),
	)
	tagText = s.Of(
		s.FontSize(10),
		s.FontWeight(s.Semibold),
		s.Padding(1, 5),
		s.Radius(5),
		s.NoWrap(true),
	)
)

// commentRow makes one row of the discussion. Rails show how deep the
// comment sits; beyond commentRailDepth the rails stay put and a level tag
// names the depth, so the text never narrows to a strip.
func (d *storyDetail) commentRow(n *commentNode) {
	// Comments carry no horizontal rules: the room above a root comment's
	// author line sets it apart from the one before, and a reply is set
	// apart by its rails and indentation. Root comments get a little more
	// room than replies for that.
	padTop, padBottom, left := float32(12), float32(11), float32(8)
	if n.depth == 0 {
		padTop, padBottom, left = 16, 16, 0
	}
	ui.Row().Style(
		s.Width(s.Fill),
		s.Align(s.Stretch),
		s.Background(s.Palette.Background),
	).Children(func() {
		commentRails(n.depth)
		ui.Column().Style(
			s.Grow(1),
			s.Gap(5),
			s.Padding(padTop, 16, padBottom, left),
		).Children(func() {
			// A row asks for its item the first time it mounts. The list
			// only mounts rows near the viewport, so reading down a thread
			// fetches branches in the order they are reached.
			ui.Effect(func() {
				if n.status.Get() == commentLoading {
					d.store.want(n)
				}
			})
			ui.Show(func() bool { return n.status.Get() == commentReady }, func() {
				d.commentLoaded(n)
			}, func() {
				ui.Show(func() bool { return n.status.Get() == commentFailed }, func() {
					d.commentFailed(n)
				}, func() {
					commentSkeleton()
				})
			})
		})
	})
}

func commentRails(depth int) {
	// The rail column starts on the content inset, like the story header's
	// text and a root comment's; it does not hug the edge of the screen.
	ui.Box().Style(s.Width(contentInset), s.NoShrink(true))
	levels := min(depth, commentRailDepth)
	for level := range levels {
		color := s.Palette.BorderStrong.Alpha(0.45)
		if level == 0 {
			color = brand.Alpha(0.5)
		}
		ui.Box().Style(
			s.Width(12),
			s.NoShrink(true),
			s.BorderWidth(0, 0, 0, 1),
			s.BorderColor(color),
		)
	}
}

func (d *storyDetail) commentLoaded(n *commentNode) {
	ui.Dynamic(func() {
		n.rev.Get()
		d.commentLoadedBody(n)
	})
}

func (d *storyDetail) commentLoadedBody(n *commentNode) {
	d.commentHeader(n)
	ui.Show(func() bool { return n.collapsed.Get() }, func() {
		ui.Text(collapsedSummary(n)).Style(metaText, s.Italic(true), s.LineHeight(1.35))
	}, func() {
		d.commentBody(n)
		d.commentActionRow(n)
		if len(n.item.Kids) > 0 {
			ui.Show(func() bool { return !n.expanded.Get() }, func() {
				count := len(n.item.Kids)
				label := locales.CommentShowReplies(count)
				btn := softAction(label, iconChevronDown, func() { d.store.expandReplies(n) })
				btn.Style(replyToggleStyle, s.AlignSelf(s.Start))
			})
		}
	})
}

func (d *storyDetail) commentHeader(n *commentNode) {
	c := ui.Current()
	author := commentAuthor(n.item)
	age := relativeAge(n.item.Time, c.Now(), c.Locale())
	tr := d.commentTranslationView(n, c.Locale())

	header := ui.Row().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(6),
		s.MinHeight(32),
	).Children(func() {
		authorStyle := s.Of(commentAuthorText, s.TextColor(s.Palette.Text))
		if !commentHasAuthor(n.item) {
			authorStyle = s.Of(commentAuthorText, s.TextColor(s.Palette.TextMuted), s.Italic(true))
		}
		ui.Text(author).Style(authorStyle)
		if age != "" {
			ui.Text("·").Style(metaText)
			ui.Text(age).Style(metaText, s.NoWrap(true))
		}
		if commentHasAuthor(n.item) && n.item.By == d.story.Peek().By {
			ui.Text(locales.CommentOp()).Style(tagText, s.TextColor(brand), s.Background(brandWash))
		}
		if n.depth > commentRailDepth {
			ui.Text(locales.CommentLevel(n.depth+1)).Style(tagText, s.TextColor(s.Palette.TextMuted), s.Background(s.Palette.Surface))
		}
		ui.Box().Style(s.Grow(1))

		if tr.canTranslate && !n.item.Deleted && !n.item.Dead && !n.local {
			translationButton(
				iconButtonStyle,
				tr.phase,
				tr.showingOriginal,
				locales.TranslationCommentAction(),
				func() { d.commentTranslationAction(n) },
			)
		}
		if !n.local && len(n.item.Kids) > 0 && !(d.focused && n.id == d.focusRootID) {
			iconAction(iconFocus, locales.ActionFocusByAuthor(author), func() {
				d.app.openFocus(d, n)
			})
		}
		if !n.local {
			collapseButton(d, n)
		}
	})

	if n.local {
		return
	}
	header.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.ActionOpenOnHN()).OnClick(func() {
			d.app.openExternal(c, n.item.HackerNewsURL(), d.linkSourceForComment(d.story.Peek(), n,
				d.commentTranslationView(n, c.Locale()).blocks))
		})
		m.Item(locales.ActionCopyCommentLink()).OnClick(func() {
			c.WriteClipboard(n.item.HackerNewsURL())
			appToast(c, toastKindSuccess, locales.ActionLinkCopied())
		})
		if n.item.HasText() && !n.item.Deleted && !n.item.Dead {
			m.Item(locales.ActionCopyText()).OnClick(func() {
				c.WriteClipboard(hnhtml.Text(n.item.Text))
				appToast(c, toastKindSuccess, locales.ActionCommentCopied())
			})
		}
		if state := d.actions.states.Get()[n.id]; state.HasFlag() {
			m.Separator()
			label := locales.ActionFlagComment()
			if state.Flagged() {
				label = locales.ActionUnflagComment()
			}
			m.Item(label).
				Disabled(d.actions.pendingFor(n.id, itemActionFlag)).
				OnClick(func() { d.actions.ToggleFlag(c, n.id) })
		}
	})
}

func (d *storyDetail) commentBody(n *commentNode) {
	switch {
	case n.item.Deleted:
		ui.Text(locales.CommentDeleted()).Style(s.FontSize(14), s.Italic(true), s.TextColor(s.Palette.TextMuted))
	case n.item.Dead:
		ui.Text(locales.CommentFlagged()).Style(s.FontSize(14), s.Italic(true), s.TextColor(s.Palette.TextMuted))
	case n.item.HasText():
		body := ui.Column().Style(s.Width(s.Fill), s.Gap(8), bodyText)
		c := ui.Current()
		tr := d.commentTranslationView(n, c.Locale())
		body.Children(func() {
			renderBlocks(tr.blocks, func(raw string) {
				d.app.openExternal(c, raw, d.linkSourceForComment(d.story.Peek(), n,
					d.commentTranslationView(n, c.Locale()).blocks))
			})
		})
		body.Selectable()
		switch tr.phase {
		case translationReady:
			translationNote(
				translationNoteText(tr.sourceLanguage, tr.showingOriginal),
				translationNoteAction(tr.showingOriginal),
				func() { d.commentTranslationAction(n) },
			)
		case translationFailed:
			translationFailureRow(func() { d.commentTranslationAction(n) })
		}
	}
}

func collapseButton(d *storyDetail, n *commentNode) {
	label := func() string {
		if n.collapsed.Get() {
			return locales.ActionExpandComment()
		}
		return locales.ActionCollapseComment()
	}
	btn := ui.ButtonBase().
		Label(label).
		Tooltip(locales.ActionCollapseCommentTooltip()).
		Style(iconButtonStyle).
		OnClick(func() { d.store.toggleCollapsed(n) })
	btn.Children(func() {
		ui.Icon(iconChevronDown).Style(
			s.Width(20),
			s.Height(20),
			s.Dynamic(func() s.Attr {
				if n.collapsed.Get() {
					return s.Rotate(-90)
				}
				return s.Attr{}
			}),
		)
	})
}

func (d *storyDetail) commentFailed(n *commentNode) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingTop(4)).Children(func() {
		ui.Icon(iconCloudOff).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(n.errMsg).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.LineHeight(1.35))
		softAction(locales.ActionRetry(), nil, func() { d.store.retry(n) })
	})
}

func commentSkeleton() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(9), s.PaddingTop(4)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(78), s.Height(12), s.Radius(5), s.Background(s.Palette.SurfaceHover))
			ui.Box().Style(s.Width(30), s.Height(10), s.Radius(4), s.Background(s.Palette.Surface))
		})
		ui.Box().Style(s.Width(s.Percent(94)), s.Height(12), s.Radius(6), s.Background(s.Palette.SurfaceHover))
		ui.Box().Style(s.Width(s.Percent(80)), s.Height(12), s.Radius(6), s.Background(s.Palette.SurfaceHover))
		ui.Box().Style(s.Width(s.Percent(52)), s.Height(12), s.Radius(6), s.Background(s.Palette.Surface))
	})
}

func (d *storyDetail) moreRow(row threadRow) {
	levels := min(row.Depth, commentRailDepth)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Background(s.Palette.Background)).Children(func() {
		if levels > 0 {
			// A reply's rails start on the content inset, as in commentRow.
			ui.Box().Style(s.Width(contentInset), s.NoShrink(true))
		}
		for level := range levels {
			color := s.Palette.BorderStrong.Alpha(0.45)
			if level == 0 {
				color = brand.Alpha(0.5)
			}
			ui.Box().Style(
				s.Width(12),
				s.NoShrink(true),
				s.BorderWidth(0, 0, 0, 1),
				s.BorderColor(color),
			)
		}
		var label string
		if row.ID == 0 {
			label = locales.CommentMoreComments(row.More)
		} else {
			label = locales.CommentMoreReplies(row.More)
		}
		style := inlineMoreStyle
		columnPadding := s.Padding(3, 16, 6, 8)
		if row.Depth == 0 {
			style = rootMoreStyle
			columnPadding = s.Padding(0)
		}
		ui.Column().Style(s.Grow(1), columnPadding).Children(func() {
			btn := ui.ButtonBase().Label(label).Style(style).OnClick(func() { d.store.showMore(row) })
			btn.Children(func() {
				ui.Icon(iconChevronDown).Style(s.Width(16), s.Height(16), s.TextColor(brand), s.NoShrink(true))
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(brand), s.NoWrap(true))
			})
		})
	})
}

func commentAuthor(it hn.Item) string {
	switch {
	case it.Deleted:
		return locales.CommentDeleted()
	case it.Dead:
		return locales.CommentFlagged()
	case it.By == "":
		return locales.CommentUnknown()
	default:
		return it.By
	}
}

func commentHasAuthor(it hn.Item) bool {
	return !it.Deleted && !it.Dead && it.By != ""
}

func collapsedSummary(n *commentNode) string {
	count := len(n.item.Kids)
	if count == 0 {
		return locales.CommentCollapsed()
	}
	return locales.CommentCollapsedReplies(count)
}

// renderBlocks draws the parsed HTML of a comment or a self post as native
// text, links and code. It adds its elements to the current parent.
func renderBlocks(blocks []hnhtml.Block, open func(string)) {
	for _, block := range blocks {
		switch block.Kind {
		case hnhtml.Code:
			codeBlock(block.Code)
		case hnhtml.Quote:
			quoteBlock(block.Runs, open)
		default:
			richText(block.Runs, open)
		}
	}
}

func richText(runs []hnhtml.Run, open func(string)) {
	rt := ui.RichText(func() { addRuns(runs, open) })
	rt.Style(s.Width(s.Fill))
}

func quoteBlock(runs []hnhtml.Run, open func(string)) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(10)).Children(func() {
		ui.Box().Style(s.Width(3), s.Radius(2), s.Background(brand.Alpha(0.5)))
		rt := ui.RichText(func() { addRuns(runs, open) })
		rt.Style(s.Grow(1), s.TextColor(s.Palette.TextMuted))
	})
}

func addRuns(runs []hnhtml.Run, open func(string)) {
	for _, run := range runs {
		var el ui.Element
		var attrs []s.Attr
		if run.Link != "" {
			// A Hacker News item link belongs in this app: hand its
			// router path to Link, which opens that page instead of
			// sending the reader to the browser.
			href := run.Link
			if path, ok := inAppLink(run.Link); ok {
				href = path
			}
			el = ui.Link(run.Text, href)
			if href == run.Link && open != nil {
				target := run.Link
				el.OnClick(func() { open(target) })
			}
			if !strings.ContainsAny(run.Text, " \t\n") {
				// A URL shown as its own label has no spaces to wrap at.
				attrs = append(attrs, s.BreakAll(true))
			}
		} else {
			el = ui.Text(run.Text)
		}
		if run.Italic {
			attrs = append(attrs, s.Italic(true))
		}
		if run.Bold {
			attrs = append(attrs, s.FontWeight(s.Semibold))
		}
		if run.Code {
			attrs = append(attrs, inlineCodeRunStyle)
		}
		if len(attrs) > 0 {
			el.Style(attrs...)
		}
	}
}

func codeBlock(code string) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Background(s.Palette.Surface),
		s.Radius(10),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Overflow(s.ScrollX),
	).Scrollbars(false).Children(func() {
		ui.Text(code).Style(
			s.Font("monospace"),
			s.FontSize(13),
			s.LineHeight(1.45),
			s.TextColor(s.Palette.Text),
			s.NoWrap(true),
			s.TabSize(4),
			s.Padding(12, 14),
		)
	})
}
