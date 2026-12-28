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
}

type storyRowKind uint8

const (
	storyRowStory storyRowKind = iota
	storyRowFocusContext
	storyRowDiscussion
	storyRowComment
	storyRowMore
	storyRowEmpty
)

type storyRow struct {
	Key  string
	Kind storyRowKind
	Row  threadRow
}

func (a *App) storyView(d *storyDetail) {
	c := ui.Current()
	now := c.Now()
	d.store = newThreadStore(a.api, c, d.roots, d.focusRootID)
	ui.OnCleanup(d.store.Close)

	// The header, the discussion label and the thread's rows are one
	// virtualized list, so the story title scrolls away to give comments
	// the screen. Rows are keyed by what they show, and only the rows in
	// view are made.
	rows := ui.NewMemoFunc(func() []storyRow {
		threadRows := d.store.rows.Get()
		out := make([]storyRow, 0, len(threadRows)+3)
		if d.focused {
			out = append(out, storyRow{Key: "story", Kind: storyRowFocusContext})
		} else {
			out = append(out, storyRow{Key: "story", Kind: storyRowStory})
			out = append(out, storyRow{Key: "discussion", Kind: storyRowDiscussion})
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
			case storyRowDiscussion:
				discussionHeader(d)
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
	primaryLabel := locales.StoryReadArticle()
	if story.URL == "" {
		primaryLabel = locales.StoryViewOnHN()
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Background(brandWash),
		s.Padding(16, 18, 18, 18),
		s.Gap(10),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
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
			primary := primaryAction(primaryLabel, iconExternal, func() {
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
			primary.Style(s.Grow(1))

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

		if story.HasText() {
			body := ui.Column().Style(s.Width(s.Fill), s.Gap(8), bodyText)
			body.Children(func() {
				renderBlocks(hnhtml.Parse(story.Text))
			})
			body.Selectable()
		}
	})
}

func discussionHeader(d *storyDetail) {
	n := commentTotal(d.story)
	ui.Column().Style(
		s.Width(s.Fill),
		s.Background(s.Palette.Background),
		s.Padding(16, 16, 10, 16),
		s.Gap(4),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(locales.StoryDiscussion()).Style(s.FontSize(17), s.FontWeight(s.Bold))
			ui.Text(locales.FeedComments(n)).Style(metaText)
		})
		if n > 0 {
			ui.Text(locales.StoryDiscussionHint()).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4))
		}
	})
}

func focusContext(d *storyDetail) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Background(brandWash),
		s.Padding(10, 16, 12, 16),
		s.Gap(3),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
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
