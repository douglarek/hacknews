package app

import (
	"math"
	"strconv"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shellView is the window's root. "/" is the feed shell; story and Focus
// pages are pushed over it by the router. The system draws no top bar for
// this window: detail pages draw their own, feed pages have none.
func (a *App) shellView() {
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
	})
}

// feedShell keeps the five feeds mounted in one horizontal strip that
// snaps a page at a time. A swipe moves to the neighboring feed, and the
// bottom bar selects the page once it settles. Pages that do not overlap
// the viewport are hidden, so they are neither painted nor read by
// assistive technology nor present in test texts, but each keeps its
// List, loaded rows and state.
func (a *App) feedShell() {
	c := ui.Current()
	ui.Column().Style(pageStyle).Children(func() {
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
			// A page is where the strip rests on a page boundary; while a
			// finger drags it or it snaps, the bar keeps the page it had.
			if a.pages.Scrolling() {
				return -1
			}
			width := c.Size().Get().Width
			if width <= 0 {
				return -1
			}
			x := a.pages.X()
			page := int(math.Round(float64(x / width)))
			if page < 0 || page >= len(a.feeds) || math.Abs(float64(x)-float64(page)*float64(width)) > 0.5 {
				return -1
			}
			return page
		}, func(page, _ int) {
			if page >= 0 && page != a.tab.Peek() {
				a.tab.Set(page)
			}
		})
		a.bottomBar()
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

// bottomBar is the app's own five destinations. It uses HN orange for the
// selected destination instead of the system's Material accent, and its
// background reaches under the system's navigation area.
func (a *App) bottomBar() {
	safe := ui.Current().SafeArea()
	bar := ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	).Role(ui.RoleTabList).FocusGroup(ui.Horizontal)
	bar.Children(func() {
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(
				s.Position(s.Absolute),
				s.Left(0),
				s.Right(0),
				s.Top(s.Percent(100)),
				s.Height(safe.Get().Bottom),
				s.Background(s.Palette.Surface),
			)
		}))
		for i, t := range a.feeds {
			index, tab := i, t
			on := func() bool { return a.tab.Get() == index }
			item := ui.Column().
				Style(
					s.Grow(1),
					s.Height(64),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(2),
					s.Cursor(s.CursorPointer),
				).
				Role(ui.RoleTab).
				Label(func() string { return feedTabTitle(tab.feed) }).
				Checked(on).
				Focusable().
				OnClick(func() {
					if a.tab.Peek() != index {
						a.tab.Set(index)
						if width := ui.Current().Size().Get().Width; width > 0 {
							a.pages.ScrollTo(float32(index)*width, 0)
						}
						return
					}
					if tab.list != nil {
						tab.list.ScrollTo(0, s.Start, ui.Smooth)
					}
				})
			item.Children(func() {
				ui.Box().Style(s.Dynamic(func() s.Attr {
					base := s.Of(
						s.Width(56),
						s.Height(30),
						s.Radius(15),
						s.Align(s.Center),
						s.Justify(s.Center),
					)
					if on() {
						return s.Of(base, s.Background(brand.Alpha(0.16)))
					}
					return s.Of(base, s.Background(s.Transparent))
				})).Children(func() {
					ui.Icon(tabIcon(tab.feed)).Style(s.Dynamic(func() s.Attr {
						color := s.Palette.TextMuted
						if on() {
							color = brand
						}
						return s.Of(s.Width(23), s.Height(23), s.TextColor(color))
					}))
				})
				ui.Text(func() string { return feedTabTitle(tab.feed) }).Style(s.Dynamic(func() s.Attr {
					if on() {
						return s.Of(
							s.FontSize(12),
							s.FontWeight(s.Semibold),
							s.TextColor(brand),
							s.NoWrap(true),
						)
					}
					return s.Of(
						s.FontSize(12),
						s.FontWeight(s.Medium),
						s.TextColor(s.Palette.TextMuted),
						s.NoWrap(true),
					)
				}))
			})
		}
	})
}

func tabIcon(feed hn.Feed) *ui.SVG {
	switch feed {
	case hn.FeedTop:
		return iconTabTop
	case hn.FeedNew:
		return iconTabNew
	case hn.FeedBest:
		return iconTabBest
	case hn.FeedAsk:
		return iconTabAsk
	case hn.FeedShow:
		return iconTabShow
	default:
		return iconTabTop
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
		a.linkedStoryPage(r, storyID, commentID)
		return
	}
	if commentID > 0 {
		r.Title(locales.StoryWindowThread)
	} else {
		r.Title(locales.StoryWindowDiscussion)
	}
	d := newStoryDetail(a, route.tab, route.story)
	title := locales.StoryWindowDiscussion
	if commentID > 0 {
		d.roots = []int{commentID}
		d.focusRootID = commentID
		d.focused = true
		title = locales.StoryWindowThread
	} else {
		d.roots = route.story.Kids
	}
	a.pageWithTopBar(title, func() { refreshCommentsButton(d) }, func() { a.storyView(d) })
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

func (a *App) detailTopBar(title func() string, actions func()) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(56),
		s.Align(s.Center),
		s.Gap(2),
		s.Padding(0, 12, 0, 6),
		s.Background(s.Palette.Background),
		s.NoShrink(true),
	).Children(func() {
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
}
