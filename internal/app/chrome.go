package app

import (
	"strconv"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// contentInset is the left margin of a story page's text: the story header,
// the Focus strip and the detail top bar all start their content on this
// line.
const contentInset = 18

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

// feedShell keeps the five feeds mounted and switches which one shows
// with the bottom bar. Hidden pages keep their List, scroll position and
// loaded rows, so switching tabs does not rebuild or refetch them.
func (a *App) feedShell() {
	ui.Column().Style(pageStyle).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			for i, t := range a.feeds {
				index, tab := i, t
				pane := ui.Column().
					Style(s.Width(s.Fill), s.Grow(1)).
					Hidden(func() bool { return a.tab.Get() != index })
				pane.Children(func() { a.feedView(tab) })
			}
		})
		a.bottomBar()
	})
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
	d := &storyDetail{
		app:   a,
		tab:   route.tab,
		story: route.story,
	}
	title := locales.StoryWindowDiscussion
	if commentID > 0 {
		d.roots = []int{commentID}
		d.focusRootID = commentID
		d.focused = true
		title = locales.StoryWindowThread
	} else {
		d.roots = route.story.Kids
	}
	a.pageWithTopBar(title, func() { a.storyView(d) })
}

func (a *App) missingStoryPage() {
	a.pageWithTopBar(locales.StoryWindowDiscussion, func() {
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
func (a *App) pageWithTopBar(title func() string, content func()) {
	ui.Column().Style(pageStyle).Children(func() {
		a.detailTopBar(title)
		ui.Column().Style(s.Width(s.Fill), s.Grow(1)).Children(content)
	})
}

// backButtonStyle is the back control of the detail top bar. Its box is the
// 20 DIP chevron itself, whose ink touches the box's left edge, so it sits
// on the content inset without a compensating padding; HitSlop gives it a
// 40 by 48 DIP touch target.
var backButtonStyle = s.Of(
	s.Width(20),
	s.Height(40),
	s.Padding(0),
	s.Align(s.Center),
	s.Justify(s.Center),
	s.Radius(10),
	s.Background(s.Transparent),
	s.TextColor(s.Palette.TextMuted),
	s.Hover(s.TextColor(s.Palette.Text)),
	s.Pressed(s.TextColor(s.Palette.Text)),
	s.Cursor(s.CursorPointer),
	s.NoShrink(true),
	s.HitSlop(4, 10),
)

func (a *App) detailTopBar(title func() string) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(56),
		s.Align(s.Center),
		s.Gap(10),
		s.Padding(0, 12, 0, contentInset),
		s.Background(s.Palette.Background),
		s.NoShrink(true),
	).Children(func() {
		back := ui.ButtonBase().
			Label(locales.ActionBack()).
			Tooltip(locales.ActionBack()).
			Style(backButtonStyle).
			OnClick(func() { a.router.Back() })
		back.Disabled(func() bool { return !a.router.CanGoBack() })
		back.Children(func() {
			ui.Icon(iconChevronLeft).Style(s.Width(20), s.Height(20))
		})
		ui.Text(title).Style(
			s.FontSize(20),
			s.FontWeight(s.Semibold),
			s.MaxLines(1),
			s.Grow(1),
		)
	})
}
