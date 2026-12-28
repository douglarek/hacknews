package app

import (
	"net/url"
	"strings"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// storyDetail is one discussion screen. A focus screen is the same type
// with focused set and its thread rooted at a single comment.
type storyDetail struct {
	app   *App
	tab   *feedTab
	story hn.Item
	roots []int

	focusRootID int
	focused     bool

	store *threadStore

	// textExpanded says whether the story's own text shows under its header.
	// It stays folded until the reader asks for it, so every story header
	// is the same height, and lives with the page so scrolling the header
	// row out of the list and back keeps the reader's choice.
	textExpanded *ui.Signal[bool]

	// scroll follows the discussion list, so the back-to-top button can
	// show once the reader is far enough down and return it to the top.
	scroll *ui.ScrollState
}

type storyRowKind uint8

const (
	storyRowStory storyRowKind = iota
	storyRowFocusContext
	storyRowComment
	storyRowMore
	storyRowEmpty
)

// contentInset is the left and right margin of a discussion page: the story
// header, the Focus strip, root comments and the thread rails all start on
// this line.
const contentInset = 18

// backToTopAfter is how far down, in DIPs, the discussion must be before
// the back-to-top button appears: a little less than one phone screen, so
// the reader has lost the story header but can still see the comments.
const backToTopAfter = 600

type storyRow struct {
	Key  string
	Kind storyRowKind
	Row  threadRow
}

func (a *App) storyView(d *storyDetail) {
	c := ui.Current()
	now := c.Now()
	d.store = newThreadStore(a.api, c, d.roots, d.focusRootID)
	d.scroll = ui.NewScrollState()
	ui.OnCleanup(d.store.Close)

	// The header, the discussion label and the thread's rows are one
	// virtualized list, so the story title scrolls away to give comments
	// the screen. Rows are keyed by what they show, and only the rows in
	// view are made.
	rows := ui.NewMemoFunc(func() []storyRow {
		threadRows := d.store.rows.Get()
		out := make([]storyRow, 0, len(threadRows)+2)
		if d.focused {
			out = append(out, storyRow{Key: "story", Kind: storyRowFocusContext})
		} else {
			out = append(out, storyRow{Key: "story", Kind: storyRowStory})
		}
		for _, r := range threadRows {
			kind := storyRowComment
			if r.Kind == threadRowMore {
				kind = storyRowMore
			}
			out = append(out, storyRow{Key: r.Key, Kind: kind, Row: r})
		}
		if len(threadRows) == 0 && !d.focused {
			out = append(out, storyRow{Key: "empty", Kind: storyRowEmpty})
		}
		return out
	}, nil)

	ui.Column().Style(pageStyle).Children(func() {
		list := ui.List(rows, func(r storyRow) string { return r.Key }, func(r storyRow, _ ui.ListRow) {
			switch r.Kind {
			case storyRowStory:
				storyHeader(d, now)
			case storyRowFocusContext:
				focusContext(d)
			case storyRowComment:
				if n, ok := d.store.nodes[r.Row.ID]; ok {
					d.commentRow(n)
				}
			case storyRowMore:
				d.moreRow(r.Row)
			case storyRowEmpty:
				commentsEmpty()
			}
		}).Style(s.Grow(1)).Overscan(3).EstimatedRowHeight(200)
		list.Scrollbars(false)
		list.TrackScroll(d.scroll)
		ui.Show(func() bool { return d.scroll.Y() > backToTopAfter }, func() {
			ui.Box().Style(
				s.Position(s.Absolute),
				s.Right(contentInset),
				s.Bottom(24),
			).Children(func() {
				backToTopButton(func() { list.ScrollTo(0, s.Start, ui.Smooth) })
			})
		})
	})
}

func storyHeader(d *storyDetail, now time.Time) {
	story := d.story
	c := ui.Current()
	target := storyTarget(story)
	kicker := "HACKER NEWS"
	if d.tab != nil {
		kicker += " · " + strings.ToUpper(feedTabTitle(d.tab.feed))
	}
	hasText := story.HasText()
	textOnButton := hasText && story.URL == ""
	primaryLabel := locales.StoryReadArticle()
	if story.URL == "" && !hasText {
		primaryLabel = locales.StoryViewOnHN()
	}
	if d.textExpanded == nil {
		d.textExpanded = ui.NewSignal(false)
	}
	expanded := d.textExpanded

	ui.Column().Style(
		s.Width(s.Fill),
		s.Background(brandWash),
		s.Padding(16, contentInset, 18, contentInset),
		s.Gap(10),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(kicker).Style(kickerText)
			ui.Box().Style(s.Grow(1))
			if age := relativeAge(story.Time, now, c.Locale()); age != "" {
				ui.Text(age).Style(metaText, s.NoWrap(true))
			}
		})

		title := story.Title
		if title == "" {
			title = locales.FeedUntitled()
		}
		ui.Text(title).Style(largeTitleText)

		if domain := story.Domain(); domain != "" {
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Icon(iconExternal).Style(s.Width(13), s.Height(13), s.TextColor(brand), s.NoShrink(true))
				ui.Text(domain).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
			})
		}

		ui.Text(storyMetaLine(story, now, c.Locale())).Style(metaText, s.LineHeight(1.4))

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.PaddingTop(2)).Children(func() {
			var primary ui.Element
			if textOnButton {
				// A text post has no article to read: its main action
				// opens the post's own text under the header.
				primary = textToggleAction(expanded)
			} else {
				primary = primaryAction(primaryLabel, iconExternal, func() {
					// A story submitted with a link to another Hacker News
					// item opens that discussion here. Self posts keep
					// View on HN going to the web page.
					if story.URL != "" {
						if path, ok := inAppLink(story.URL); ok {
							d.app.router.Push(path)
							return
						}
					}
					c.OpenURL(target)
				})
			}
			primary.Style(s.Grow(1))

			if hasText && !textOnButton {
				// A link post that also carries text keeps its article as
				// the main action; the text has an icon of its own in the
				// same row, so the header keeps its height.
				textToggleIcon(expanded)
			}

			share := iconAction(iconShare, locales.ActionShareStory(), func() {
				if err := d.app.share(d.app.win, mygo.ShareOptions{URL: target, Title: story.Title}); err != nil {
					c.Toast(locales.StoryShareUnavailable())
				}
			})
			share.Style(storyIconButtonStyle)

			more := iconAction(iconDots, locales.ActionMoreStory(), nil)
			more.Style(storyIconButtonStyle)
			more.Menu(func(m *ui.Menu) {
				m.Item(locales.ActionOpenOnHN()).OnClick(func() { c.OpenURL(story.HackerNewsURL()) })
				m.Item(locales.ActionCopyLink()).OnClick(func() {
					c.WriteClipboard(target)
					c.Toast(locales.ActionLinkCopied())
				})
				m.Item(locales.ActionCopyHNLink()).OnClick(func() {
					c.WriteClipboard(story.HackerNewsURL())
					c.Toast(locales.ActionLinkCopied())
				})
			})
		})

		if hasText {
			// The body stays folded until asked for: everything below the
			// action row waits for the reader, so a story header is the
			// same height whatever its text.
			ui.Show(expanded, func() {
				body := ui.Column().Style(s.Width(s.Fill), s.Gap(8), bodyText)
				body.Children(func() { renderBlocks(hnhtml.Parse(story.Text)) })
				body.Selectable()
			})
		}
	})
}

// textLabel names the control that folds or unfolds a story's own text.
func textLabel(expanded *ui.Signal[bool]) func() string {
	return func() string {
		if expanded.Get() {
			return locales.StoryHideFullText()
		}
		return locales.StoryShowFullText()
	}
}

// textToggleAction is the main action of a text post: it opens the post's
// text under the header and folds it away again.
func textToggleAction(expanded *ui.Signal[bool]) ui.Element {
	label := textLabel(expanded)
	btn := ui.ButtonBase().
		Label(label).
		Style(primaryActionStyle).
		OnClick(func() { expanded.Set(!expanded.Peek()) })
	btn.Children(func() {
		ui.Icon(iconChevronDown).Style(
			s.Width(18),
			s.Height(18),
			s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				if expanded.Get() {
					return s.Rotate(180)
				}
				return s.Attr{}
			}),
		)
		ui.Text(label).Style(s.FontSize(14.5), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	return btn
}

// textToggleIcon folds and unfolds the text of a link post that has some,
// beside the Read article action it keeps.
func textToggleIcon(expanded *ui.Signal[bool]) ui.Element {
	label := textLabel(expanded)
	btn := ui.ButtonBase().
		Label(label).
		Tooltip(label).
		Style(storyIconButtonStyle).
		OnClick(func() { expanded.Set(!expanded.Peek()) })
	btn.Children(func() {
		ui.Icon(iconText).Style(
			s.Width(20),
			s.Height(20),
			s.Dynamic(func() s.Attr {
				if expanded.Get() {
					return s.TextColor(brand)
				}
				return s.Attr{}
			}),
		)
	})
	return btn
}

func focusContext(d *storyDetail) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Background(brandWash),
		s.Padding(10, contentInset, 12, contentInset),
		s.Gap(3),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(locales.StoryFocusKicker()).Style(kickerText)
			ui.Box().Style(s.Grow(1))
			ui.Text("Hacker News").Style(metaText)
		})
		if d.story.Title != "" {
			ui.Text(d.story.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.MaxLines(2), s.LineHeight(1.32))
		}
	})
}

func commentsEmpty() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(28, 24, 48, 24),
	).Children(func() {
		ui.Icon(iconChat).Style(s.Width(34), s.Height(34), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.StoryNoComments()).Style(s.FontSize(16), s.FontWeight(s.Semibold))
		ui.Text(locales.StoryNoCommentsBody()).
			Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.LineHeight(1.4))
	})
}

// storyTarget is where the main action goes: the article when the story
// has a safe http(s) URL, otherwise its Hacker News page.
func storyTarget(story hn.Item) string {
	if story.URL != "" {
		if u, err := url.Parse(story.URL); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
			return story.URL
		}
	}
	return story.HackerNewsURL()
}

func storyMetaLine(story hn.Item, now time.Time, locale string) string {
	var parts []string
	if story.Score > 0 {
		parts = append(parts, locales.FeedPoints(story.Score))
	}
	if story.By != "" {
		parts = append(parts, locales.FeedByAuthor(story.By))
	}
	if age := relativeAge(story.Time, now, locale); age != "" {
		parts = append(parts, age)
	}
	n := commentTotal(story)
	parts = append(parts, locales.FeedComments(n))
	return strings.Join(parts, " · ")
}
