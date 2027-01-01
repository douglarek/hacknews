package app

import (
	"context"
	"errors"
	"strconv"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// inAppLink turns a Hacker News item link into the router path that shows
// the item natively: its discussion, or the comment the link anchors. Every
// other link keeps opening in the browser.
func inAppLink(raw string) (string, bool) {
	link, ok := hn.ParseItemURL(raw)
	if !ok {
		return "", false
	}
	path := "/story/" + strconv.Itoa(link.Item)
	if link.Comment > 0 {
		path += "/thread/" + strconv.Itoa(link.Comment)
	}
	return path, true
}

// linkedParentLimit bounds how far up a comment permalink walks its parent
// links to find the story. Real threads are a few dozen levels at most; the
// bound is only there so malformed data cannot loop forever.
const linkedParentLimit = 64

type linkedStatus uint8

const (
	linkedLoading linkedStatus = iota
	linkedReady
	linkedFailed
)

// linkedStory loads the item behind an in-app Hacker News link that is not
// one of App.stories yet: a linked discussion, or a comment permalink. A
// story opens its own discussion. A comment is not a page of its own, so it
// is shown as a focused thread of the story it was posted to, found by
// walking its parent links up to the story.
type linkedStory struct {
	app     *App
	c       *ui.Context
	ctx     context.Context
	cancel  context.CancelFunc
	closed  bool
	loading bool

	itemID    int // the item named by the link
	commentID int // the thread the link anchors, 0 for none
	anchor    int // the comment a full discussion should bring into view

	status  *ui.Signal[linkedStatus]
	missing bool
	err     error
	focused bool
	detail  *storyDetail
}

func newLinkedStory(a *App, c *ui.Context, itemID, commentID, anchor int) *linkedStory {
	ctx, cancel := context.WithCancel(context.Background())
	l := &linkedStory{
		app:       a,
		c:         c,
		ctx:       ctx,
		cancel:    cancel,
		itemID:    itemID,
		commentID: commentID,
		anchor:    anchor,
		status:    ui.NewSignal(linkedLoading),
	}
	l.fetch()
	return l
}

func (l *linkedStory) close() {
	if l.closed {
		return
	}
	l.closed = true
	l.cancel()
}

// fetch reads the linked item and, when the link names a comment, its story.
// Only the main thread changes l; the request runs in a goroutine and posts
// its answer back through the view's Context.
func (l *linkedStory) fetch() {
	if l.closed || l.loading {
		return
	}
	l.loading = true
	itemID, commentID := l.itemID, l.commentID
	go func() {
		root, target, focused, missing, err := l.resolve(itemID, commentID)
		l.c.Post(func() { l.apply(root, target, focused, missing, err) })
	}()
}

// resolve reads the linked item. A story is its own page; a comment is
// shown as a focused thread of the story it belongs to. When the link
// anchors a comment of the story, the anchor is focused instead.
func (l *linkedStory) resolve(itemID, commentID int) (root hn.Item, target int, focused, missing bool, err error) {
	it, err := l.app.api.Item(l.ctx, itemID)
	if err != nil {
		if errors.Is(err, hn.ErrNotFound) {
			return hn.Item{}, 0, false, true, nil
		}
		return hn.Item{}, 0, false, false, err
	}
	root = it
	// A comment permalink has no title of its own: walk its parent links
	// up to the story, which is the page the comment belongs to.
	for depth := 0; root.Title == "" && depth < linkedParentLimit; depth++ {
		if root.Parent <= 0 || root.Parent == root.ID {
			break
		}
		parent, err := l.app.api.Item(l.ctx, root.Parent)
		if err != nil {
			if errors.Is(err, hn.ErrNotFound) {
				return hn.Item{}, 0, false, true, nil
			}
			return hn.Item{}, 0, false, false, err
		}
		if parent.ID == root.ID {
			break
		}
		root = parent
	}
	if root.Title == "" {
		return hn.Item{}, 0, false, true, nil
	}
	if root.ID == it.ID {
		// A story (or job, or poll): its own discussion, or the comment
		// the link anchors in it.
		if commentID > 0 && commentID != root.ID {
			return root, commentID, true, false, nil
		}
		return root, 0, false, false, nil
	}
	// A comment permalink: focus the linked comment, or the anchor when
	// the link carried one.
	target = it.ID
	if commentID > 0 && commentID != it.ID {
		target = commentID
	}
	return root, target, true, false, nil
}

func (l *linkedStory) apply(root hn.Item, target int, focused, missing bool, err error) {
	if l.closed {
		return
	}
	l.loading = false
	switch {
	case missing:
		l.missing = true
		l.err = nil
		l.focused = false
		l.status.Set(linkedFailed)
	case err != nil:
		l.missing = false
		l.err = err
		l.focused = false
		l.status.Set(linkedFailed)
	default:
		route, ok := l.app.stories[root.ID]
		if !ok {
			route = storyRoute{tab: nil}
		}
		route.story = root
		// Remember the story so Focus pages opened from it can find it,
		// and so coming back through the link shows it without loading
		// it again.
		l.app.stories[root.ID] = route
		d := newStoryDetail(l.app, route.tab, root)
		if focused {
			d.roots = []int{target}
			d.focusRootID = target
			d.focused = true
		} else {
			d.roots = root.Kids
			d.anchor = l.anchor
		}
		l.focused = focused
		l.detail = d
		l.missing = false
		l.err = nil
		l.status.Set(linkedReady)
	}
}

// retry loads the item again after a failure that was not a missing item.
func (l *linkedStory) retry() {
	if l.closed || l.loading || l.missing || l.status.Peek() != linkedFailed {
		return
	}
	l.err = nil
	l.status.Set(linkedLoading)
	l.fetch()
}

// title names the page while and after the item loads. Until it is known
// the page reads as a discussion; a comment link then reads as a thread, as
// the Focus pages do.
func (l *linkedStory) title() string {
	if l.status.Get() == linkedReady && l.focused {
		return locales.StoryWindowThread()
	}
	return locales.StoryWindowDiscussion()
}

// linkedStoryPage shows an item link that is not one of the feed's stories
// yet: a skeleton while the item loads, its discussion once it arrives, or
// why it is not there with a way to try again.
func (a *App) linkedStoryPage(r *ui.Route, itemID, commentID, anchor int) {
	l := newLinkedStory(a, ui.Current(), itemID, commentID, anchor)
	a.storyBrowserBack(r)
	ui.OnCleanup(l.close)
	r.Title(a.titleWithBrowser(l.title))
	a.storyPageWithTopBar(l.title, func() {
		ui.Show(func() bool { return l.status.Get() == linkedReady && l.detail != nil }, func() {
			storyTopBarActions(l.detail)
		})
	}, func() {
		ui.Show(func() bool { return l.status.Get() == linkedLoading }, func() {
			linkedStorySkeleton()
		}, func() {
			ui.Show(func() bool { return l.status.Get() == linkedFailed }, func() {
				l.errorView()
			}, func() {
				a.storyView(l.detail)
			})
		})
	})
}

func (l *linkedStory) errorView() {
	if l.missing {
		missingStoryBody()
		return
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(12),
		s.Padding(32, 32),
	).Children(func() {
		ui.Icon(iconCloudOff).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.StoryLoadFailed()).Style(s.FontSize(19), s.FontWeight(s.Semibold), s.TextAlign(s.Center))
		ui.Text(describeFeedError(l.err)).
			Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.LineHeight(1.4), s.MaxWidth(300))
		ui.Box().Style(s.Height(4))
		primaryAction(locales.ActionTryAgain(), nil, l.retry)
	})
}

// linkedStorySkeleton is the placeholder for a linked story while its item
// and, for a comment link, the story it belongs to load. It follows the
// story header's shape and, like it, draws no bottom border, so the page
// does not jump when the real one arrives.
func linkedStorySkeleton() {
	ui.Column().Style(pageStyle).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.Background(brandWash),
			s.Padding(16, 18, 18, 18),
			s.Gap(10),
		).Children(func() {
			ui.Box().Style(s.Width(130), s.Height(11), s.Radius(4), s.Background(s.Palette.SurfaceHover))
			ui.Box().Style(s.Width(s.Percent(88)), s.Height(22), s.Radius(6), s.Background(s.Palette.SurfaceHover))
			ui.Box().Style(s.Width(s.Percent(60)), s.Height(22), s.Radius(6), s.Background(s.Palette.SurfaceHover))
			ui.Box().Style(s.Width(s.Percent(46)), s.Height(12), s.Radius(4), s.Background(s.Palette.Surface))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.PaddingTop(2)).Children(func() {
				ui.Box().Style(s.Height(48), s.Grow(1), s.Radius(12), s.Background(s.Palette.SurfaceHover))
				ui.Box().Style(s.Width(40), s.Height(40), s.Radius(20), s.Background(s.Palette.Surface))
				ui.Box().Style(s.Width(40), s.Height(40), s.Radius(20), s.Background(s.Palette.Surface))
			})
		})
		ui.Column().Style(s.Padding(16, 16), s.Gap(12)).Children(func() {
			for range 4 {
				ui.Box().Style(s.Width(s.Percent(94)), s.Height(13), s.Radius(6), s.Background(s.Palette.SurfaceHover))
				ui.Box().Style(s.Width(s.Percent(78)), s.Height(13), s.Radius(6), s.Background(s.Palette.SurfaceHover))
				ui.Box().Style(s.Width(s.Percent(42)), s.Height(10), s.Radius(4), s.Background(s.Palette.Surface))
			}
		})
	})
}
