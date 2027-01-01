package app

import (
	"math"
	"strconv"
	"strings"

	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shellView is the window's root. "/" is the feed shell; story, Focus and
// account pages are pushed over it by the router. The system draws no
// top bar for this window: the feed shell draws its feed tabs here, and
// detail pages draw their own.
func (a *App) shellView() {
	a.browserSplit = ui.NewAnimated(0, browserSplitAnimation)
	a.browserDismiss = ui.NewAnimated(0, browserSplitAnimation)
	toastViewport()
	ui.Column().Style(pageStyle).Children(func() {
		a.router.View(func(r *ui.Route) {
			switch {
			case r.Match("/story/{story}/thread/{comment}"):
				story, err := strconv.Atoi(r.Param("story"))
				comment, commentErr := strconv.Atoi(r.Param("comment"))
				if err != nil || commentErr != nil || story <= 0 || comment <= 0 {
					r.Title(locales.StoryWindowThread)
					a.missingStoryPage()
					return
				}
				a.storyPage(r, story, comment)
			case r.Match("/story/{story}"):
				story, err := strconv.Atoi(r.Param("story"))
				if err != nil || story <= 0 {
					r.Title(locales.StoryWindowDiscussion)
					a.missingStoryPage()
					return
				}
				a.storyPage(r, story, 0)
			case r.Match("/account/login"):
				r.Title(locales.AccountSignInTitle())
				a.pageWithTopBar(locales.AccountSignInTitle, nil, func() { a.accountLoginPage(r) })
			case r.Match("/account/submissions"):
				r.Title(locales.AccountSubmissions())
				submit := newStorySubmitter(a)
				a.pageWithTopBar(locales.AccountSubmissions, func() {
					storySubmitterTopBarAction(submit)
				}, func() {
					a.accountActivityPage(r, hnweb.ActivitySubmitted, submit)
				})
			case r.Match("/account/comments"):
				r.Title(locales.AccountComments())
				a.pageWithTopBar(locales.AccountComments, nil, func() {
					a.accountActivityPage(r, hnweb.ActivityThreads, nil)
				})
			case r.Match("/account/upvoted"):
				r.Title(locales.AccountUpvoted())
				a.pageWithTopBar(locales.AccountUpvoted, nil, func() {
					a.accountActivityPage(r, hnweb.ActivityUpvoted, nil)
				})
			case r.Match("/account/favorites"):
				r.Title(locales.AccountFavorites())
				a.pageWithTopBar(locales.AccountFavorites, nil, func() {
					a.accountActivityPage(r, hnweb.ActivityFavorites, nil)
				})
			case r.Match("/account"):
				r.Title(locales.AccountWindowTitle())
				a.pageWithTopBar(locales.AccountWindowTitle, nil, func() { a.accountPage(r) })
			case r.Match("/"):
				r.Title(func() string {
					return feedWindowTitle(a.feeds[a.tab.Get()].feed)
				})
				ui.Watch(r.Active, func(active, _ bool) { a.rootActive.Set(active) })
				a.feedShell()
			default:
				r.Title(appTitle)
				a.feedShell()
			}
		})
		ui.Show(func() bool { return a.browser.Get() != nil }, func() {
			a.browser.Peek().view()
		})
	})
}

// feedShell keeps the five feeds mounted in one horizontal strip that
// snaps a page at a time, under the root's feed tabs and account entry. A
// swipe moves to the neighboring feed, and the top tabs follow the page
// that covers most of the viewport, even while a drag or snap is still in
// motion. Pages that do not overlap the viewport are hidden, so they are
// neither painted nor read by assistive technology nor present in test
// texts, but each keeps its List, loaded rows and state.
func (a *App) feedShell() {
	c := ui.Current()
	ui.Column().Style(pageStyle).Children(func() {
		a.feedHeader()
		strip := ui.Row().ScrollSnap(s.SnapPaged).TrackScroll(a.pages).Scrollbars(false)
		strip.Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Grow(1),
			s.Overflow(s.ScrollX),
		).Children(func() {
			for i, t := range a.feeds {
				index, tab := i, t
				ui.Box().Style(
					s.Width(func() float32 { return c.Size().Get().Width }),
					s.Height(s.Fill),
					s.NoShrink(true),
					s.SnapAlign(s.Start),
				).Children(func() {
					ui.Column().
						Style(s.Width(s.Fill), s.Height(s.Fill)).
						Hidden(func() bool { return !a.feedPageShown(c, index) }).
						Children(func() { a.feedView(tab) })
				})
			}
		})
		ui.Watch(func() int {
			width := c.Size().Get().Width
			if width <= 0 {
				return -1
			}
			// Follow the page that covers most of the viewport, so the
			// bar turns with the content rather than waiting for a snap
			// to come to rest.
			page := int(math.Round(float64(a.pages.X() / width)))
			if page < 0 || page >= len(a.feeds) {
				return -1
			}
			return page
		}, func(page, _ int) {
			if page >= 0 && page != a.tab.Peek() {
				a.tab.Set(page)
			}
		})
	})
}

// feedPageShown reports whether a feed's page overlaps the strip's
// viewport. The half-DIP slack keeps a page whose edge only touches the
// viewport hidden.
func (a *App) feedPageShown(c *ui.Context, index int) bool {
	width := c.Size().Get().Width
	if width <= 0 {
		return index == a.tab.Peek()
	}
	x := a.pages.X()
	start := float32(index) * width
	return x < start+width-0.5 && x+width > start+0.5
}

// feedHeader is the root's single navigation row: the feed tabs share its
// width when they fit and scroll horizontally when they do not, while the
// account entry stays fixed at the end. It uses HN orange for the selected
// tab and carries no title of its own, so it does not repeat the feed's
// content.
func (a *App) feedHeader() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(56),
		s.Align(s.Center),
		s.Gap(2),
		s.Padding(0, 8),
		s.Background(s.Palette.Background),
		s.NoShrink(true),
	).Children(func() {
		tabs := make([]ui.Element, len(a.feeds))
		tabRow := ui.Row().
			Style(
				s.Direction(s.Horizontal),
				s.Grow(1),
				s.Height(s.Fill),
				s.Align(s.Center),
				s.Justify(s.SpaceBetween),
				s.Gap(4),
				s.Overflow(s.ScrollX),
			).
			Role(ui.RoleTabList).
			FocusGroup(ui.Horizontal).
			Scrollbars(false)
		tabRow.Children(func() {
			for i, t := range a.feeds {
				index, tab := i, t
				on := func() bool { return a.tab.Get() == index }
				item := ui.Column().
					Style(
						s.Height(48),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.NoShrink(true),
						s.Cursor(s.CursorPointer),
					).
					Role(ui.RoleTab).
					Label(func() string { return feedTabTitle(tab.feed) }).
					Checked(on).
					Focusable().
					OnClick(func() { a.selectFeedTab(index) })
				item.Ref(&tabs[index])
				item.Children(func() {
					ui.Box().
						Style(s.Dynamic(func() s.Attr {
							base := s.Of(
								s.Height(36),
								s.Padding(0, 14),
								s.Radius(18),
								s.Align(s.Center),
								s.Justify(s.Center),
							)
							if on() {
								return s.Of(base, s.Background(brand.Alpha(0.16)))
							}
							return s.Of(base, s.Background(s.Transparent))
						})).
						Children(func() {
							ui.Text(func() string { return feedTabTitle(tab.feed) }).
								Style(s.Dynamic(func() s.Attr {
									if on() {
										return s.Of(
											s.FontSize(15),
											s.FontWeight(s.Semibold),
											s.TextColor(brand),
											s.NoWrap(true),
										)
									}
									return s.Of(
										s.FontSize(15),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.TextMuted),
										s.NoWrap(true),
									)
								}))
						})
				})
			}
		})
		iconAction(iconUser, locales.AccountWindowTitle(), func() {
			a.router.Push("/account")
		})
		ui.Watch(func() int { return a.tab.Get() }, func(index, _ int) {
			if index >= 0 && index < len(tabs) {
				tabs[index].ScrollIntoView(ui.ScrollIntoViewOptions{
					Animation:        &ui.Smooth,
					NearestContainer: true,
				})
			}
		})
	})
}

func (a *App) selectFeedTab(index int) {
	if index < 0 || index >= len(a.feeds) {
		return
	}
	if a.tab.Peek() != index {
		a.tab.Set(index)
		if width := ui.Current().Size().Get().Width; width > 0 {
			a.pages.ScrollTo(float32(index)*width, 0)
		}
		return
	}
	if tab := a.feeds[index]; tab.list != nil {
		tab.list.ScrollTo(0, s.Start, ui.Smooth)
	}
}

// storyPage is one story route. With a comment id it starts at that
// comment in Focus mode; otherwise it shows the story's own discussion.
// Stories the reader reached from the feed are already in App.stories; an
// item named only by a link is loaded here, then shown the same way.
func (a *App) storyPage(r *ui.Route, storyID, commentID int) {
	if storyID <= 0 {
		r.Title(locales.StoryWindowDiscussion)
		a.missingStoryPage()
		return
	}
	route, ok := a.stories[storyID]
	if !ok {
		a.linkedStoryPage(r, storyID, commentID, routeAnchor(r, commentID))
		return
	}
	a.storyBrowserBack(r)
	title := locales.StoryWindowDiscussion
	if commentID > 0 {
		title = locales.StoryWindowThread
	}
	r.Title(a.titleWithBrowser(title))
	d := newStoryDetail(a, route.tab, route.story)
	if commentID > 0 {
		d.roots = []int{commentID}
		d.focusRootID = commentID
		d.focused = true
	} else {
		d.roots = route.story.Kids
		d.anchor = routeAnchor(r, commentID)
	}
	a.storyPageWithTopBar(title, func() { storyTopBarActions(d) }, func() { a.storyView(d) })
}

// routeAnchor is the comment a full discussion route asks to bring into
// view. A Focus route names its comment in the path instead.
func routeAnchor(r *ui.Route, commentID int) int {
	if r == nil || commentID > 0 {
		return 0
	}
	id, err := strconv.Atoi(ui.Untrack(func() string { return r.Query("comment") }))
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// openFullStory takes a Focus page to the whole discussion. When the
// story page is the entry right below this Focus page, as it is for a
// Focus opened inside a story, going back reuses that page and its
// scroll and comment state. A Focus opened from My Activity or a comment
// link has no story below it, so the story is opened and remembered for
// its root comments and for Focus pages opened from it, anchored at the
// focused comment so the reader lands where they were reading.
func (a *App) openFullStory(d *storyDetail) {
	story := d.story.Peek()
	if story.ID <= 0 {
		return
	}
	path := "/story/" + strconv.Itoa(story.ID)
	if history := a.router.History(); len(history) >= 2 {
		previous := history[len(history)-2]
		if previous == path || strings.HasPrefix(previous, path+"?") {
			a.router.Back()
			return
		}
	}
	a.stories[story.ID] = storyRoute{story: story, tab: d.tab}
	if anchor := d.focusRootID; anchor > 0 {
		path += "?comment=" + strconv.Itoa(anchor)
	}
	a.router.Push(path)
}

func (a *App) missingStoryPage() {
	a.pageWithTopBar(locales.StoryWindowDiscussion, nil, func() {
		missingStoryBody()
	})
}

// missingStoryBody is what a story route shows when its item cannot be
// found: an id that names no item, or a link to one that is gone.
func missingStoryBody() {
	ui.Column().
		Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Padding(32, 32),
		).
		Children(func() {
			ui.Icon(iconCloudOff).Style(s.Width(40), s.Height(40), s.TextColor(s.Palette.TextMuted))
			ui.Text(locales.StoryMissing()).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		})
}

// pageWithTopBar stacks the app's own top bar over a page. It exists only
// where a back button and a title have a job: story and Focus screens.
func (a *App) pageWithTopBar(title func() string, actions func(), content func()) {
	ui.Column().Style(pageStyle).Children(func() {
		a.detailTopBar(title, actions)
		ui.Column().Style(s.Width(s.Fill), s.Grow(1)).Children(content)
	})
}

// storyPageWithTopBar is pageWithTopBar for a story. The browser opens over
// a story, so its top bar and content are the two halves that split apart
// to let the browser out and come together when it leaves. While the
// browser fills the window this page is hidden from paint and assistive
// technology, so only the browser is read.
func (a *App) storyPageWithTopBar(title func() string, actions func(), content func()) {
	split := a.browserSplit
	if split == nil {
		a.pageWithTopBar(title, actions, content)
		return
	}
	c := ui.Current()
	ui.Column().
		Style(pageStyle, s.Overflow(s.Clip)).
		Hidden(func() bool { return split.Get() >= 0.999 }).
		Children(func() {
			bar := a.detailTopBar(title, actions)
			bar.Style(
				ui.LivePose(func() s.Transform {
					return s.Transform{Y: -detailTopBarHeight * 0.25 * browserSplitTopBarProgress(split.Get())}
				}),
				ui.LiveOpacity(func() float32 {
					return 1 - browserSplitTopBarProgress(split.Get())
				}),
			)
			ui.Column().
				Style(s.Width(s.Fill), s.Grow(1)).
				Style(
					ui.LivePose(func() s.Transform {
						p := min(max(split.Get(), 0), 1)
						safe := c.SafeArea().Get()
						contentHeight := max(0, c.Size().Get().Height-safe.Top-safe.Bottom)
						return s.Transform{Y: max(0, contentHeight-detailTopBarHeight) * p}
					}),
					ui.LiveOpacity(func() float32 {
						p := min(max(split.Get(), 0), 1)
						if a.browserDismiss != nil && a.browserDismiss.Get() > 0 {
							// A handle drag to close reveals the story page
							// from under the browser; keep it opaque then.
							return 1
						}
						return browserSplitContentOpacity(p)
					}),
				).
				Children(content)
		})
}

// storyBrowserBack keeps the story route current while a browser is open.
// Android's back key and the router's back gestures then go back through
// the browser's own history, or close the browser.
func (a *App) storyBrowserBack(r *ui.Route) {
	r.PreventPop(func() bool { return a.browser.Get() != nil })
	r.OnPopAttempt(a.browserBack)
}

// titleWithBrowser names the story page while no browser is open and names
// the browser's page while it is, so the window title and the page's
// accessibility name follow what the reader is looking at.
func (a *App) titleWithBrowser(story func() string) func() string {
	return func() string {
		if s := a.browser.Get(); s != nil {
			return s.title()
		}
		return story()
	}
}

const detailTopBarHeight float32 = 56

func (a *App) detailTopBar(title func() string, actions func()) ui.Element {
	bar := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(detailTopBarHeight),
		s.Align(s.Center),
		s.Gap(2),
		s.Padding(0, 12, 0, 6),
		s.Background(s.Palette.Background),
		s.NoShrink(true),
	)
	bar.Children(func() {
		back := iconAction(iconChevronLeft, locales.ActionBack(), func() { a.router.Back() })
		back.Disabled(func() bool { return !a.router.CanGoBack() })
		ui.Text(title).Style(
			s.FontSize(20),
			s.FontWeight(s.Semibold),
			s.MaxLines(1),
			s.Grow(1),
		)
		if actions != nil {
			actions()
		}
	})
	return bar
}
