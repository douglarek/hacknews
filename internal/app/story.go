package app

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var focusStoryLinkStyle = s.Of(
	s.Direction(s.Horizontal),
	s.Align(s.Center),
	s.Justify(s.Center),
	s.Gap(2),
	s.Padding(0, 4),
	s.MinHeight(28),
	s.Radius(8),
	s.Background(s.Transparent),
	s.TextColor(brand),
	s.Hover(s.Background(s.Palette.SurfaceHover)),
	s.Pressed(s.Background(s.Palette.SurfacePressed)),
	s.Cursor(s.CursorPointer),
	s.NoShrink(true),
)

// storyDetail is one discussion screen. A focus screen is the same type
// with focused set and its thread rooted at a single comment.
type storyDetail struct {
	app *App
	tab *feedTab
	// story is the item the page shows. A refresh replaces it, and the
	// header and Focus strip follow the signal.
	story *ui.Signal[hn.Item]
	roots []int

	focusRootID int
	focused     bool
	// anchor is a comment the open full discussion should reveal and
	// glide to. A Focus page hands over the comment it was focused on.
	anchor int
	// anchorTarget is the comment the list is still taking into view.
	// AfterFrame retries the glide until its row is actually visible, so a
	// row added above it while the list lays out cannot leave it offscreen.
	anchorTarget int
	anchorTries  int

	store *threadStore

	// textExpanded says whether the story's own text shows under its header.
	// It stays folded until the reader asks for it, so every story header
	// is the same height, and lives with the page so scrolling the header
	// row out of the list and back keeps the reader's choice.
	textExpanded *ui.Signal[bool]

	// scroll follows the discussion list, so the back-to-top button can
	// show once the reader is far enough down and return it to the top.
	scroll *ui.ScrollState

	// refreshing drives the top-bar spinner and pull-to-refresh indicator.
	// fetching guards one refresh at a time; refreshing is the signal so a
	// pull can set it before asking for the refresh.
	refreshing    *ui.Signal[bool]
	fetching      bool
	refreshQueued bool
	// refreshQuiet suppresses the next refresh's own toast when a
	// successful delete already told the reader what happened.
	refreshQuiet       bool
	refreshQueuedQuiet bool

	// pendingEdits keeps the reader's edit preview on screen until the
	// read API returns the new text. editGen and voteGen make late
	// compensation results from an older write harmless.
	pendingEdits   map[int]pendingEdit
	pendingDeletes map[int]bool
	pendingPosts   map[int]pendingPost
	editGen        int
	voteGen        int
	localCommentID int

	// freshRetryDelays overrides the read-compensation backoff in tests.
	freshRetryDelays []time.Duration

	// newComments is how many comments the last successful refresh found
	// that were not there before, and newAnchor the first of them in
	// display order. jumpTo carries an anchor to the list watcher once its
	// row exists.
	newComments *ui.Signal[int]
	newAnchor   int
	jumpTo      *ui.Signal[int]

	// translation holds this story's translated title and self text.
	translation    translationState
	translationRev *ui.Signal[int]

	// actions holds the vote and favorite links Hacker News renders for
	// this story and its comments. They are per-session and come from the
	// website's item page, not from the read-only API.
	actions *itemActionsModel

	// composer owns this page's comment drafts and submission state.
	composer *commentComposer

	// deleter confirms and performs deletion of the reader's own comment.
	deleter *commentDeleter

	// ctx is canceled when the page is discarded. Translation requests
	// derive from it, so a page the reader left stops waiting.
	ctx    context.Context
	cancel context.CancelFunc
}

// newStoryDetail makes the model of one story or Focus page. The route's
// story seeds the signal a refresh replaces.
func newStoryDetail(a *App, tab *feedTab, story hn.Item) *storyDetail {
	d := &storyDetail{
		app:            a,
		tab:            tab,
		story:          ui.NewSignalFunc(story, sameItem),
		refreshing:     ui.NewSignal(false),
		newComments:    ui.NewSignal(0),
		jumpTo:         ui.NewSignal(0),
		translationRev: ui.NewSignal(0),
		actions:        newItemActionsModel(a.account.session, story.ID),
		pendingEdits:   make(map[int]pendingEdit),
		pendingDeletes: make(map[int]bool),
		pendingPosts:   make(map[int]pendingPost),
	}
	d.composer = newCommentComposer(a, d, story.ID)
	d.deleter = newCommentDeleter(a, d, story.ID)
	d.actions.onApplied = d.compensateAction
	return d
}

// sameItem compares two items by their fields, including the kids list,
// which makes hn.Item hold slices and so not comparable with ==.
func sameItem(a, b hn.Item) bool {
	return a.ID == b.ID &&
		a.Deleted == b.Deleted &&
		a.Type == b.Type &&
		a.By == b.By &&
		a.Time == b.Time &&
		a.Text == b.Text &&
		a.Dead == b.Dead &&
		a.Parent == b.Parent &&
		a.Poll == b.Poll &&
		slices.Equal(a.Kids, b.Kids) &&
		a.URL == b.URL &&
		a.Score == b.Score &&
		a.Title == b.Title &&
		a.Descendants == b.Descendants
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

type storyRow struct {
	Key  string
	Kind storyRowKind
	Row  threadRow
}

func (a *App) storyView(d *storyDetail) {
	c := ui.Current()
	now := c.Now()
	d.beginTranslationPage()
	d.store = newThreadStore(a.api, c, d.roots, d.focusRootID)
	d.scroll = ui.NewScrollState()
	ui.OnCleanup(d.store.Close)
	// The account state is checked when the account page opens; a reader
	// who starts on a story needs it too so the vote and favorite controls
	// appear once the session is known.
	state := a.account.state.Peek()
	if state.kind == accountChecking {
		a.account.Start(c)
	}
	if activitySignedIn(state) {
		d.actions.Start(c, state.username)
	}
	ui.Watch(func() string {
		state := a.account.state.Get()
		if !activitySignedIn(state) {
			return ""
		}
		return state.username
	}, func(username, _ string) {
		if username != "" {
			d.actions.Start(c, username)
		}
	})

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
		list.PullToRefresh(d.refreshing, func() { d.refresh() })
		if d.anchor > 0 || d.anchorTarget > 0 {
			ui.AfterFrame(func() { d.followAnchor(list) })
		}
		ui.Watch(func() int {
			target := d.jumpTo.Get()
			if target == 0 {
				return -1
			}
			for i, r := range d.store.rows.Get() {
				if r.Kind == threadRowComment && r.ID == target {
					// The list's first row is the story header or the
					// Focus context strip, so a thread row sits one
					// place later in it.
					return i + 1
				}
			}
			return -1
		}, func(index, _ int) {
			if index < 0 {
				return
			}
			list.ScrollTo(index, s.Start, ui.Smooth)
			d.jumpTo.Set(0)
		})
		ui.Show(func() bool { return d.newComments.Get() > 0 }, func() {
			ui.Row().Style(
				s.Position(s.Absolute),
				s.Top(10),
				s.Left(0),
				s.Right(0),
				s.Justify(s.Center),
			).Children(func() {
				newCommentsPill(d)
			})
		})
		ui.Show(func() bool { return d.scroll.Y() > backToTopAfter }, func() {
			ui.Box().Style(
				s.Position(s.Absolute),
				s.Right(contentInset),
				s.Bottom(24),
			).Children(func() {
				backToTopButton(func() { list.ScrollTo(0, s.Start, ui.Smooth) })
			})
		})
		d.commentComposerSheet(c)
		d.commentDeleteSheet(c)
	})
	if d.anchor > 0 {
		d.locateAnchor(d.anchor)
	}
}

// locateAnchor opens the branch of a comment the route asked to show and
// glides the list to it. A comment reached from My Activity or a permalink
// can sit under branches the full discussion has not loaded; walking its
// parents through the API finds the path without opening every sibling.
func (d *storyDetail) locateAnchor(id int) {
	store := d.store
	if store == nil || id <= 0 {
		return
	}
	d.anchor = 0
	if store.reveal(id) {
		d.anchorTarget = id
		d.anchorTries = 0
		return
	}
	ctx := d.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	storyID := d.story.Peek().ID
	go func() {
		items, ok := commentPath(ctx, d.app.api, storyID, id)
		if !ok {
			return
		}
		store.c.Post(func() {
			if store.closed {
				return
			}
			if !store.showPath(items) {
				return
			}
			d.anchorTarget = id
			d.anchorTries = 0
		})
	}()
}

// anchorMaxTries bounds how often the anchor glide is retried when a row
// above it keeps moving it while the list lays out.
const anchorMaxTries = 5

// followAnchor takes a requested comment into view once the list has laid
// its rows out. It runs after each frame: the glide starts from the rows
// that were just laid out, and repeats after the glide ends if a row
// inserted above the target still left it offscreen.
func (d *storyDetail) followAnchor(list *ui.ListElement[storyRow, string]) {
	store := d.store
	if store == nil || store.closed || d.anchorTarget == 0 {
		return
	}
	index := -1
	for i, r := range store.rows.Peek() {
		if r.Kind == threadRowComment && r.ID == d.anchorTarget {
			index = i + 1
			break
		}
	}
	if index < 0 {
		d.anchorTarget = 0
		return
	}
	if d.scroll != nil && d.scroll.Scrolling() {
		return
	}
	if d.anchorTries > 0 {
		first, last := list.Visible()
		if first <= index && index <= last {
			d.anchorTarget = 0
			return
		}
		if d.anchorTries >= anchorMaxTries {
			d.anchorTarget = 0
			return
		}
	}
	d.anchorTries++
	list.ScrollTo(index, s.Start, ui.Smooth)
}

// commentPath walks from a comment up to its story through parent ids and
// returns the items from the top-level comment down to the target. It
// reports false when the comment is not under that story.
func commentPath(ctx context.Context, api API, storyID, id int) ([]hn.Item, bool) {
	path := make([]hn.Item, 0, 8)
	seen := make(map[int]bool, 8)
	for cur := id; cur > 0 && !seen[cur] && len(path) <= linkedParentLimit; {
		seen[cur] = true
		it, err := api.Item(ctx, cur)
		if err != nil {
			return nil, false
		}
		path = append(path, it)
		if it.Parent == storyID {
			slices.Reverse(path)
			return path, true
		}
		if it.Parent <= 0 || it.Parent == it.ID {
			return nil, false
		}
		cur = it.Parent
	}
	return nil, false
}

func storyHeader(d *storyDetail, now time.Time) {
	c := ui.Current()
	ui.Watch(func() bool { return d.storyAutoPending(c) }, func(pending, _ bool) {
		if pending {
			d.autoTranslateStory()
		}
	})
	ui.Dynamic(func() {
		d.translationRev.Get()
		storyHeaderBody(d, now, c)
	})
}

func storyHeaderBody(d *storyDetail, now time.Time, c *ui.Context) {
	story := d.story.Get()
	tr := d.storyTranslationView(story, c.Locale())
	target := storyTarget(story)
	source := func() linkSource {
		return d.linkSourceForStory(story, d.storyTranslationView(story, c.Locale()).title)
	}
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
	// A link post with text has one more icon in its action row. Its icons
	// are a little tighter so the whole row still fits beside the main
	// action on a phone.
	iconStyle, iconGap := storyIconButtonStyle, float32(2)
	if hasText && !textOnButton {
		iconStyle, iconGap = storyCompactIconButtonStyle, 1
	}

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

		title := tr.title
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

		ui.Row().Style(s.Width(s.Fill), s.Gap(iconGap), s.Align(s.Center), s.PaddingTop(2)).Children(func() {
			if textOnButton {
				// A text post has no article to read: its main action
				// opens the post's own text under the header.
				textToggleAction(expanded)
			} else {
				storyPrimaryAction(primaryLabel, iconExternal, func() {
					// A story submitted with a link to another Hacker News
					// item opens that discussion here. Self posts keep
					// View on HN going to the web page.
					if story.URL != "" {
						if path, ok := inAppLink(story.URL); ok {
							d.app.router.Push(path)
							return
						}
					}
					d.app.openExternal(c, target, source())
				})
			}
			ui.Show(d.voteShown(story.ID, story.By), func() {
				d.storyVoteButton(story, c, iconStyle)
			})
			ui.Show(d.favoriteShown(story.ID), func() {
				d.storyFavoriteButton(story, c, iconStyle)
			})

			if hasText && !textOnButton {
				// A link post that also carries text keeps its article as
				// the main action; the text has an icon of its own in the
				// same row, so the header keeps its height.
				textToggleIcon(expanded, iconStyle)
			}

			if tr.canTranslate {
				translationButton(
					iconStyle,
					tr.phase,
					tr.showingOriginal,
					locales.TranslationStoryAction(),
					d.storyTranslationAction,
				)
			}

			share := iconAction(iconShare, locales.ActionShareStory(), func() {
				if err := d.app.share(d.app.win, mygo.ShareOptions{URL: target, Title: story.Title}); err != nil {
					appToast(c, toastKindError, locales.StoryShareUnavailable())
				}
			})
			share.Style(iconStyle)

			more := iconAction(iconDotsVertical, locales.ActionMoreStory(), nil)
			more.Style(iconStyle)
			more.Menu(func(m *ui.Menu) {
				m.Item(locales.ActionOpenOnHN()).OnClick(func() {
					d.app.openExternal(c, story.HackerNewsURL(), source())
				})
				m.Item(locales.ActionCopyLink()).OnClick(func() {
					c.WriteClipboard(target)
					appToast(c, toastKindSuccess, locales.ActionLinkCopied())
				})
				m.Item(locales.ActionCopyHNLink()).OnClick(func() {
					c.WriteClipboard(story.HackerNewsURL())
					appToast(c, toastKindSuccess, locales.ActionLinkCopied())
				})
				state := d.actions.states.Get()[story.ID]
				if state.HasFlag() || state.HasHide() {
					m.Separator()
				}
				if state.HasFlag() {
					label := locales.ActionFlagStory()
					if state.Flagged() {
						label = locales.ActionUnflagStory()
					}
					m.Item(label).
						Disabled(d.actions.pendingFor(story.ID, itemActionFlag)).
						OnClick(func() { d.actions.ToggleFlag(c, story.ID) })
				}
				if state.HasHide() {
					label := locales.ActionHideStory()
					if state.Hidden() {
						label = locales.ActionUnhideStory()
					}
					m.Item(label).
						Disabled(d.actions.pendingFor(story.ID, itemActionHide)).
						OnClick(func() { d.actions.ToggleHide(c, story.ID) })
				}
			})
		})

		if hasText {
			// The body stays folded until asked for: everything below the
			// action row waits for the reader, so a story header is the
			// same height whatever its text.
			ui.Show(expanded, func() {
				body := ui.Column().Style(s.Width(s.Fill), s.Gap(8), bodyText)
				body.Children(func() {
					renderBlocks(tr.blocks, func(raw string) {
						d.app.openExternal(c, raw, source())
					})
				})
				body.Selectable()
			})
		}

		if tr.phase == translationFailed && !tr.automatic {
			translationFailureRow(d.storyTranslationAction)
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
		Style(storyPrimaryActionStyle).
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
		ui.Text(label).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.MaxLines(1), s.Ellipsis("…"))
	})
	return btn
}

// textToggleIcon folds and unfolds the text of a link post that has some,
// beside the Read article action it keeps.
func textToggleIcon(expanded *ui.Signal[bool], style s.Attr) ui.Element {
	label := textLabel(expanded)
	btn := ui.ButtonBase().
		Label(label).
		Tooltip(label).
		Style(style).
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
	ui.Dynamic(func() { focusContextBody(d) })
}

func focusContextBody(d *storyDetail) {
	story := d.story.Get()
	ui.Column().Style(
		s.Width(s.Fill),
		s.Background(brandWash),
		s.Padding(10, contentInset, 12, contentInset),
		s.Gap(3),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(locales.StoryFocusKicker()).Style(kickerText)
			ui.Box().Style(s.Grow(1))
			btn := ui.ButtonBase().
				Label(locales.ActionViewFullDiscussion()).
				Style(focusStoryLinkStyle).
				OnClick(func() { d.app.openFullStory(d) })
			btn.Children(func() {
				ui.Text(locales.ActionViewFullDiscussion()).Style(
					s.FontSize(12.5),
					s.FontWeight(s.Semibold),
					s.TextColor(brand),
					s.NoWrap(true),
				)
				ui.Icon(iconChevronRight).Style(
					s.Width(15),
					s.Height(15),
					s.TextColor(brand),
					s.NoShrink(true),
				)
			})
		})
		if story.Title != "" {
			ui.Text(story.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.MaxLines(2), s.LineHeight(1.32))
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
