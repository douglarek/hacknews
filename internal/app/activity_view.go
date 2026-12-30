package app

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

var (
	activityCardStyle = s.Of(
		s.Width(s.Fill),
		s.Background(s.Palette.Surface),
		s.Radius(16),
		s.Overflow(s.Clip),
	)
	activityRowStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(12),
		s.Padding(14, 14),
		s.MinHeight(52),
		s.Background(s.Transparent),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
	activityCommentStyle = s.Of(
		s.Width(s.Fill),
		s.Background(s.Palette.Background),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)
	activityCommentHeaderStyle = s.Of(
		s.Direction(s.Vertical),
		s.Width(s.Fill),
		s.Align(s.Start),
		s.Padding(12, 16, 6, 16),
		s.Background(s.Palette.Background),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
	activityRemoveButtonStyle = s.Of(
		s.Width(40),
		s.Height(40),
		s.Padding(0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(20),
		s.Margin(0, 6, 0, 0),
		s.Background(s.Palette.Background),
		s.TextColor(brandSolid),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
)

func activitySignedIn(state accountState) bool {
	return state.kind == accountSignedIn || state.kind == accountSignOutFailed
}

// accountActivitySection is the account page's list of the four lists of
// Hacker News activity, shown once the reader is signed in.
func (a *App) accountActivitySection() {
	rows := []struct {
		label string
		icon  *ui.SVG
		path  string
	}{
		{locales.AccountSubmissions(), iconText, "/account/submissions"},
		{locales.AccountComments(), iconChat, "/account/comments"},
		{locales.AccountUpvoted(), iconArrowUp, "/account/upvoted"},
		{locales.AccountFavorites(), iconStar, "/account/favorites"},
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(locales.AccountActivityTitle()).Style(
			s.FontSize(14),
			s.FontWeight(s.Semibold),
		)
		ui.Column().Style(activityCardStyle).Children(func() {
			for i, row := range rows {
				row := row
				if i > 0 {
					separator()
				}
				btn := ui.ButtonBase().
					Label(row.label).
					Style(activityRowStyle).
					OnClick(func() { a.router.Push(row.path) })
				btn.Children(func() {
					ui.Icon(row.icon).Style(s.Width(20), s.Height(20), s.TextColor(brand), s.NoShrink(true))
					ui.Text(row.label).Style(
						s.FontSize(15),
						s.FontWeight(s.Medium),
						s.Grow(1),
					)
					ui.Icon(iconChevronRight).Style(
						s.Width(18),
						s.Height(18),
						s.TextColor(s.Palette.TextMuted),
						s.NoShrink(true),
					)
				})
			}
		})
	})
}

type activityWatchState struct {
	active   bool
	signedIn bool
	username string
	tab      int
}

// accountActivityPage shows one of the four activity lists. The lists that
// hold both submissions and comments show those as two pages that swipe
// left and right, with a segmented control that follows the visible page.
// The others show their one list directly. Both models belong to the page
// and stay alive while it is in the router's history, so switching pages
// or opening a story and coming back keeps what was loaded.
func (a *App) accountActivityPage(r *ui.Route, kind hnweb.ActivityKind, submit *storySubmitter) {
	c := ui.Current()
	tabs := kind == hnweb.ActivityUpvoted || kind == hnweb.ActivityFavorites
	initialTab := 0
	if kind == hnweb.ActivityThreads {
		initialTab = 1
	}
	tab := ui.NewSignal(initialTab)
	pages := ui.NewScrollState()
	mSub := newActivityModel(a.account.session, hnweb.ActivityRequest{Kind: kind})
	mCom := newActivityModel(a.account.session, hnweb.ActivityRequest{Kind: kind, Comments: true})
	if kind == hnweb.ActivitySubmitted && submit != nil {
		submit.onSubmitted = func(story hnweb.SubmittedStory, title, link, text string) {
			if mSub.closed {
				return
			}
			if story.ID <= 0 {
				mSub.RefreshAfterSubmit()
				return
			}
			item := hnweb.ActivityItem{
				ID:          story.ID,
				Title:       story.Title,
				URL:         story.URL,
				Score:       story.Score,
				By:          story.By,
				Time:        story.Time,
				Descendants: story.Descendants,
			}
			if item.Title == "" {
				item.Title = title
			}
			if item.URL == "" {
				item.URL = link
			}
			if item.By == "" {
				if state := a.account.state.Peek(); activitySignedIn(state) {
					item.By = state.username
				}
			}
			if item.Time == 0 {
				item.Time = time.Now().Unix()
			}
			a.seedSubmittedStory(item, text)
			if !mSub.Prepend(item) {
				mSub.RefreshAfterSubmit()
			}
		}
	}
	ui.OnCleanup(func() {
		mSub.Close()
		mCom.Close()
	})

	// The account page below may not have checked the session yet if this
	// page was opened directly; check it, and check again whenever it
	// becomes the front page, as the account page does.
	a.account.Start(c)
	ui.Watch(r.Active, func(active, _ bool) {
		if active {
			a.account.Start(c)
		}
	})

	start := func(state activityWatchState) {
		if !state.active || !state.signedIn || state.username == "" {
			return
		}
		if tabs {
			// Both pages are reachable by a swipe without a tap first, so
			// both start loading as soon as the page opens.
			mSub.Start(c, state.username)
			mCom.Start(c, state.username)
			return
		}
		if state.tab == 1 {
			mCom.Start(c, state.username)
		} else {
			mSub.Start(c, state.username)
		}
	}
	if state := a.account.state.Peek(); activitySignedIn(state) {
		start(activityWatchState{
			active:   true,
			signedIn: true,
			username: state.username,
			tab:      tab.Peek(),
		})
	}
	ui.Watch(func() activityWatchState {
		state := a.account.state.Get()
		return activityWatchState{
			active:   r.Active(),
			signedIn: activitySignedIn(state),
			username: state.username,
			tab:      tab.Get(),
		}
	}, func(cur, _ activityWatchState) {
		start(cur)
	})

	ui.Dynamic(func() {
		state := a.account.state.Get()
		switch state.kind {
		case accountChecking:
			accountCheckingView()
		case accountSignedOut:
			a.accountSignedOutView()
		case accountCheckFailed:
			a.accountCheckFailedView()
		case accountSignedIn, accountSignOutFailed:
			a.accountActivityBody(kind, tabs, tab, pages, mSub, mCom)
		}
	})
	if submit != nil {
		ui.Show(func() bool {
			return activitySignedIn(a.account.state.Get())
		}, func() {
			a.storySubmitterSheet(c, submit)
		})
	}
}

func (a *App) accountActivityBody(kind hnweb.ActivityKind, tabs bool, tab *ui.Signal[int], pages *ui.ScrollState, mSub, mCom *activityModel) {
	c := ui.Current()
	ui.Column().Style(pageStyle).Children(func() {
		if tabs {
			ui.Column().
				Style(
					s.Width(s.Fill),
					s.Gap(8),
					s.Padding(12, 16, 10, 16),
				).
				Children(func() {
					options := []struct {
						index int
						label string
					}{
						{0, locales.AccountSubmissions()},
						{1, locales.AccountComments()},
					}
					choice := ui.SegmentedBase(tab)
					choice.Group.Label(locales.ActivityListGroup()).Style(settingsTrackStyle).Children(func() {
						for _, option := range options {
							option := option
							choice.Segment().Label(option.label).Style(settingsOptionStyle).Children(func() {
								ui.Show(func() bool { return tab.Get() == option.index }, func() {
									ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.TextColor(brand), s.NoShrink(true))
								})
								ui.Text(option.label).Style(
									s.FontSize(14),
									s.NoWrap(true),
									s.Dynamic(func() s.Attr {
										if tab.Get() == option.index {
											return s.FontWeight(s.Semibold)
										}
										return s.FontWeight(s.Medium)
									}),
								)
							})
						}
					})
					if kind == hnweb.ActivityFavorites {
						ui.Text(locales.ActivityFavoritesHint()).Style(
							metaText,
							s.LineHeight(1.35),
						)
					}
				})
		}
		if tabs {
			// Keep both lists mounted side by side in one paged strip, the
			// same way the feeds page, so a swipe moves between submissions
			// and comments. The segmented control and the strip point at
			// the same page in both directions.
			lastPage := tab.Peek()
			strip := ui.Row().ScrollSnap(s.SnapPaged).TrackScroll(pages).Scrollbars(false)
			strip.Style(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Grow(1),
				s.Overflow(s.ScrollX),
			).Children(func() {
				for index, model := range []*activityModel{mSub, mCom} {
					ui.Box().Style(
						s.Width(func() float32 { return c.Size().Get().Width }),
						s.Height(s.Fill),
						s.NoShrink(true),
						s.SnapAlign(s.Start),
					).Children(func() {
						ui.Column().
							Style(s.Width(s.Fill), s.Height(s.Fill)).
							Hidden(func() bool { return !activityPageShown(c, pages, index, tab) }).
							Children(func() { a.activityListView(model) })
					})
				}
			})
			ui.Watch(func() int {
				width := c.Size().Get().Width
				if width <= 0 {
					return -1
				}
				// Follow the page that covers most of the viewport, so the
				// segments turn with the content rather than waiting for a
				// snap to come to rest.
				page := int(math.Round(float64(pages.X() / width)))
				if page < 0 || page > 1 {
					return -1
				}
				return page
			}, func(page, _ int) {
				if page >= 0 {
					lastPage = page
					if page != tab.Peek() {
						tab.Set(page)
					}
				}
			})
			ui.Watch(func() int { return tab.Get() }, func(index, _ int) {
				if index == lastPage || (index != 0 && index != 1) {
					return
				}
				lastPage = index
				if width := c.Size().Get().Width; width > 0 {
					pages.ScrollTo(float32(index)*width, 0)
				}
			})
		} else {
			ui.Dynamic(func() {
				if tab.Get() == 1 {
					a.activityListView(mCom)
				} else {
					a.activityListView(mSub)
				}
			})
		}
	})
}

// activityPageShown reports whether an activity list's page overlaps its
// strip's viewport. The half-DIP slack keeps a page whose edge only touches
// the viewport hidden.
func activityPageShown(c *ui.Context, pages *ui.ScrollState, index int, tab *ui.Signal[int]) bool {
	width := c.Size().Get().Width
	if width <= 0 {
		return index == tab.Peek()
	}
	x := pages.X()
	start := float32(index) * width
	return x < start+width-0.5 && x+width > start+0.5
}

type activityListRowKind uint8

const (
	activityListStory activityListRowKind = iota
	activityListComment
	activityListMore
)

type activityListRow struct {
	Key  string
	Kind activityListRowKind
	Item hnweb.ActivityItem
	Rank int
}

func (a *App) activityListView(m *activityModel) {
	c := ui.Current()
	now := c.Now()
	locale := c.Locale()
	rows := ui.NewMemoFunc(func() []activityListRow {
		items := m.items.Get()
		out := make([]activityListRow, 0, len(items)+1)
		for i, item := range items {
			kind, prefix := activityListStory, "story:"
			if item.Comment {
				kind, prefix = activityListComment, "comment:"
			}
			out = append(out, activityListRow{
				Key:  prefix + strconv.Itoa(item.ID),
				Kind: kind,
				Item: item,
				Rank: i + 1,
			})
		}
		switch {
		case len(items) == 0:
		case m.hasMore.Get() || m.loadingMore.Get() || m.loadMoreFailed.Get():
			out = append(out, activityListRow{Key: "more", Kind: activityListMore})
		}
		return out
	}, nil)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Show(func() bool { return m.status.Get() == activityLoading }, func() {
			feedSkeleton()
		}, func() {
			ui.Show(func() bool { return m.status.Get() == activityError }, func() {
				ui.Show(func() bool { return m.signedOut.Get() }, func() {
					a.activitySignedOutView()
				}, func() {
					activityErrorView(m)
				})
			}, func() {
				ui.Show(func() bool {
					return len(m.items.Get()) == 0 &&
						!m.hasMore.Get() && !m.loadingMore.Get() && !m.loadMoreFailed.Get()
				}, func() {
					// A list with nothing in it still accepts a pull, so an
					// empty page can be refreshed for new activity.
					scroll := ui.ScrollView().
						Style(s.Width(s.Fill), s.Height(s.Fill)).
						Scrollbars(false).
						PullToRefresh(m.refreshing, func() { m.Refresh() })
					scroll.Children(func() { activityEmptyView(m) })
				}, func() {
					list := ui.List(rows, func(r activityListRow) string { return r.Key }, func(r activityListRow, _ ui.ListRow) {
						switch r.Kind {
						case activityListStory:
							story := activityStory(r.Item)
							if m.canRemoveRow() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
									btn := a.storyRowButton(story, r.Rank, now, locale, func() { a.openActivityStory(story.ID) })
									btn.Style(s.Grow(1))
									a.activityRemoveButton(m, c, r.Item, false)
								})
							} else {
								a.storyRowButton(story, r.Rank, now, locale, func() { a.openActivityStory(story.ID) })
							}
						case activityListComment:
							a.activityCommentRow(m, r.Item, now, locale)
						case activityListMore:
							activityMoreRow(m)
						}
					}).Style(s.Grow(1)).Overscan(3).EstimatedRowHeight(130)
					list.Scrollbars(false)
					list.PullToRefresh(m.refreshing, func() { m.Refresh() })
				})
			})
		})
	})
	m.deleteStorySheet(c)
}

// openActivityStory opens a story from the user's activity lists. Those
// pages carry the story's title and metadata but not its kids, so the
// story is opened through the linked-story route, which loads the full
// item and its comments from the API. Opening the partial activity item
// directly would show a story with no comments until it was refreshed.
func (a *App) openActivityStory(storyID int) {
	if storyID <= 0 {
		return
	}
	a.router.Push("/story/" + strconv.Itoa(storyID))
}

func (a *App) activityCommentRow(m *activityModel, item hnweb.ActivityItem, now time.Time, locale string) {
	c := ui.Current()
	storyTitle := strings.TrimSpace(item.StoryTitle)
	if storyTitle == "" {
		storyTitle = "Hacker News"
	}
	age := relativeAge(item.Time, now, locale)
	ui.Column().Style(activityCommentStyle).Children(func() {
		btn := ui.ButtonBase().
			Label(activityCommentLabel(item, storyTitle)).
			Style(activityCommentHeaderStyle).
			OnClick(func() { a.openActivityComment(item) })
		btn.Children(func() {
			ui.Text(storyTitle).Style(
				s.FontSize(13),
				s.FontWeight(s.Semibold),
				s.TextColor(s.Palette.TextMuted),
				s.MaxLines(1),
			)
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(item.By).Style(commentAuthorText)
				if age != "" {
					ui.Text("·").Style(metaText)
					ui.Text(age).Style(metaText, s.NoWrap(true))
				}
				ui.Box().Style(s.Grow(1))
				ui.Icon(iconChevronRight).Style(
					s.Width(16),
					s.Height(16),
					s.TextColor(s.Palette.TextMuted),
					s.NoShrink(true),
				)
			})
		})
		body := ui.Column().Style(
			s.Width(s.Fill),
			s.Gap(8),
			s.Padding(0, 16, 14, 16),
			bodyText,
		)
		body.Children(func() {
			renderBlocks(hnhtml.Parse(item.Text), func(raw string) {
				a.openExternal(c, raw, activityCommentSource(item))
			})
		})
		body.Selectable()
		if m.canRemove() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Justify(s.End),
				s.Padding(0, 0, 6, 8),
			).Children(func() {
				a.activityRemoveButton(m, c, item, true)
			})
		}
	})
}

func activityRemoveLabel(m *activityModel, item hnweb.ActivityItem, comment bool) string {
	if m.req.Kind == hnweb.ActivitySubmitted {
		return locales.ActionDeleteStory()
	}
	unvote := m.req.Kind == hnweb.ActivityUpvoted
	if comment {
		if item.By == "" {
			if unvote {
				return locales.ActionUnvote()
			}
			return locales.ActionUnfavorite()
		}
		if unvote {
			return locales.ActionUnvoteComment(item.By)
		}
		return locales.ActionUnfavoriteComment(item.By)
	}
	if unvote {
		return locales.ActionUnvoteStory()
	}
	return locales.ActionUnfavoriteStory()
}

func (a *App) activityRemoveButton(m *activityModel, c *ui.Context, item hnweb.ActivityItem, comment bool) ui.Element {
	pending := func() bool { return m.removingFor(item.ID) }
	label := activityRemoveLabel(m, item, comment)
	icon := iconStar
	color := brandSolid
	if m.req.Kind == hnweb.ActivityUpvoted {
		icon = iconVoteUp
	} else if m.req.Kind == hnweb.ActivitySubmitted {
		icon = iconDelete
		color = s.Palette.Danger
	}
	btn := ui.ButtonBase().
		Label(label).
		Tooltip(label).
		Style(activityRemoveButtonStyle).
		Disabled(pending).
		OnClick(func() {
			if m.canDeleteStory() {
				m.AskDeleteStory(c, item.ID)
				return
			}
			m.Remove(c, item.ID)
		})
	btn.Children(func() {
		ui.Show(pending, func() {
			ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(color))
		})
	})
	return btn
}

func (m *activityModel) deleteStorySheet(c *ui.Context) {
	if !m.canDeleteStory() {
		return
	}
	mobile.ActionSheet(m.deleteOpen, mobile.ActionSheetOptions{
		Title:  locales.StoryDeleteTitle(),
		Cancel: locales.ActionCancel(),
	}, mobile.Action{
		Label:       locales.ActionDelete(),
		Destructive: true,
		OnTap:       func() { m.ConfirmDeleteStory(c) },
	})
}

func activityCommentLabel(item hnweb.ActivityItem, storyTitle string) string {
	text := strings.TrimSpace(hnhtml.Text(item.Text))
	return locales.ActivityCommentLabel(item.By, storyTitle, text)
}

func activityCommentSource(item hnweb.ActivityItem) linkSource {
	body := clipLinkSourceText(strings.TrimSpace(hnhtml.Text(item.Text)))
	title := strings.TrimSpace(item.StoryTitle)
	return linkSource{
		kind:       linkSourceComment,
		author:     item.By,
		title:      title,
		body:       body,
		shareURL:   "https://news.ycombinator.com/item?id=" + strconv.Itoa(item.ID),
		shareTitle: title,
	}
}

func activityMoreRow(m *activityModel) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(8),
		s.Padding(14, 16),
	).Children(func() {
		ui.Show(func() bool { return m.loadingMore.Get() }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Spinner().Style(s.Width(16), s.Height(16))
				ui.Text(locales.ActivityLoadingMore()).Style(metaText)
			})
		}, func() {
			ui.Show(func() bool { return m.loadMoreFailed.Get() }, func() {
				ui.Text(locales.ActivityLoadMoreFailed()).Style(metaText, s.TextAlign(s.Center))
				softAction(locales.ActionTryAgain(), iconRefresh, m.LoadMore).
					Style(s.AlignSelf(s.Center))
			}, func() {
				btn := ui.ButtonBase().
					Label(locales.ActivityLoadMore()).
					Style(feedMoreButtonStyle).
					OnClick(m.LoadMore)
				btn.Children(func() {
					ui.Icon(iconChevronDown).Style(s.Width(18), s.Height(18), s.TextColor(brand))
					ui.Text(locales.ActivityLoadMore()).Style(
						s.FontSize(13.5),
						s.FontWeight(s.Semibold),
						s.TextColor(brand),
					)
				})
			})
		})
	})
}

func activityEmptyView(m *activityModel) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.MinHeight(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(12),
		s.Padding(32, 32),
	).Children(func() {
		ui.Icon(activityListIcon(m.req)).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.FeedEmptyTitle()).Style(s.FontSize(19), s.FontWeight(s.Semibold))
		ui.Text(activityEmptyBody(m.req)).Style(
			s.FontSize(14),
			s.TextColor(s.Palette.TextMuted),
			s.TextAlign(s.Center),
			s.LineHeight(1.4),
			s.MaxWidth(300),
		)
	})
}

func activityListIcon(req hnweb.ActivityRequest) *ui.SVG {
	if req.Kind == hnweb.ActivityThreads || req.Comments {
		return iconChat
	}
	switch req.Kind {
	case hnweb.ActivityUpvoted:
		return iconArrowUp
	case hnweb.ActivityFavorites:
		return iconStar
	default:
		return iconText
	}
}

func activityEmptyBody(req hnweb.ActivityRequest) string {
	switch req.Kind {
	case hnweb.ActivitySubmitted:
		return locales.ActivityEmptySubmissions()
	case hnweb.ActivityThreads:
		return locales.ActivityEmptyComments()
	case hnweb.ActivityUpvoted:
		return locales.ActivityEmptyUpvoted()
	default:
		return locales.ActivityEmptyFavorites()
	}
}

func (a *App) activitySignedOutView() {
	ui.Column().Style(
		s.Grow(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(12),
		s.Padding(32, 32),
	).Children(func() {
		ui.Icon(iconCloudOff).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.AccountSignInLead()).Style(
			s.FontSize(19),
			s.FontWeight(s.Semibold),
			s.TextAlign(s.Center),
		)
		ui.Text(locales.ActivitySignedInBody()).Style(
			s.FontSize(14),
			s.TextColor(s.Palette.TextMuted),
			s.TextAlign(s.Center),
			s.LineHeight(1.4),
			s.MaxWidth(300),
		)
		ui.Box().Style(s.Height(4))
		primaryAction(locales.AccountSignInTitle(), nil, func() {
			a.router.Push("/account/login")
		})
	})
}

func activityErrorView(m *activityModel) {
	ui.Column().Style(
		s.Grow(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(12),
		s.Padding(32, 32),
	).Children(func() {
		ui.Icon(iconCloudOff).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.ActivityLoadErrorTitle()).Style(s.FontSize(19), s.FontWeight(s.Semibold))
		ui.Text(describeActivityError(m.err)).Style(
			s.FontSize(14),
			s.TextColor(s.Palette.TextMuted),
			s.TextAlign(s.Center),
			s.LineHeight(1.4),
			s.MaxWidth(300),
		)
		ui.Box().Style(s.Height(4))
		primaryAction(locales.ActionTryAgain(), nil, m.Retry)
	})
}
