package app

import (
	"context"
	"slices"
	"sync"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// refreshWorkerLimit bounds how many comments one refresh fetches at a time.
// The client allows eight requests at once, so refreshing with half of them
// leaves room for the comments the reader scrolls to while it runs.
const refreshWorkerLimit = 4

type refreshedComment struct {
	id   int
	item hn.Item
	err  error
}

// refresh fetches the story and every comment already loaded on the page
// again through the fresh endpoints, bypassing the client cache. It runs off
// the main thread and posts the answers back to applyRefresh.
func (d *storyDetail) refresh() {
	d.startRefresh(false)
}

func (d *storyDetail) startRefresh(quiet bool) {
	s := d.store
	if s == nil || s.closed || d.fetching {
		return
	}
	story := d.story.Peek()
	if story.ID <= 0 {
		return
	}
	d.refreshQuiet = quiet
	ids := s.refreshable()
	d.fetching = true
	d.refreshing.Set(true)
	go func() {
		fresh, storyErr := d.app.api.ItemFresh(s.ctx, story.ID)
		var comments []refreshedComment
		if storyErr == nil {
			comments = fetchFreshComments(s.ctx, d.app.api, ids)
		}
		s.c.Post(func() { d.applyRefresh(fresh, storyErr, comments) })
	}()
}

// refreshAfterPost refreshes the thread after the reader posts a comment.
// If a refresh is already in flight, the post's refresh waits for it.
func (d *storyDetail) refreshAfterPost() {
	if d.store == nil || d.store.closed {
		return
	}
	if d.fetching {
		d.refreshQueued = true
		d.refreshQueuedQuiet = false
		return
	}
	d.startRefresh(false)
}

// refreshAfterDelete refreshes the thread after the reader deletes a
// comment. Its result is quiet because the caller shows the deletion
// notice; the notice already explains that Hacker News may lag.
func (d *storyDetail) refreshAfterDelete() {
	if d.store == nil || d.store.closed {
		return
	}
	if d.fetching {
		d.refreshQueued = true
		d.refreshQueuedQuiet = true
		return
	}
	d.startRefresh(true)
}

// fetchFreshComments reads the given comments through the fresh endpoint,
// with a bounded number of requests in flight. Answers keep their input
// order; one failure does not stop the rest.
func fetchFreshComments(ctx context.Context, api API, ids []int) []refreshedComment {
	out := make([]refreshedComment, len(ids))
	if len(ids) == 0 {
		return out
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(refreshWorkerLimit, len(ids)) {
		wg.Go(func() {
			for i := range jobs {
				item, err := api.ItemFresh(ctx, ids[i])
				out[i] = refreshedComment{id: ids[i], item: item, err: err}
			}
		})
	}
	for i := range ids {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return out
}

// applyRefresh puts the answers of one refresh into the page on the main
// thread: story counts and title follow the fresh story, loaded comments
// update in place, and the shape the reader chose stays as it was. New
// comments land where HN appends them: after the comments already shown,
// or behind the existing "show more" rows.
func (d *storyDetail) applyRefresh(fresh hn.Item, storyErr error, comments []refreshedComment) {
	s := d.store
	d.fetching = false
	d.refreshing.Set(false)
	queued := d.refreshQueued
	d.refreshQueued = false
	queuedQuiet := d.refreshQueuedQuiet
	d.refreshQueuedQuiet = false
	quiet := d.refreshQuiet
	d.refreshQuiet = false
	if s == nil || s.closed {
		return
	}
	if queued {
		defer d.startRefresh(queuedQuiet)
	}
	if storyErr != nil {
		if !quiet {
			appToast(s.c, toastKindError, locales.StoryRefreshFailed())
		}
		return
	}
	fresh.Kids = d.keepPendingPosts(fresh.ID, fresh.Kids)
	oldStory := d.story.Peek()
	newIDs := make(map[int]bool)
	if d.focusRootID == 0 {
		oldRoots := make(map[int]bool, len(oldStory.Kids))
		for _, id := range oldStory.Kids {
			oldRoots[id] = true
		}
		for _, id := range fresh.Kids {
			if !oldRoots[id] {
				newIDs[id] = true
			}
		}
	}
	failed := 0
	for _, fetched := range comments {
		n, ok := s.nodes[fetched.id]
		if !ok {
			continue
		}
		wasReady := n.status.Peek() == commentReady
		if fetched.err != nil {
			// Keep what the reader already has; only the refresh failed.
			if !wasReady {
				n.errMsg.Set(describeCommentError(fetched.err))
				n.status.Set(commentFailed)
			}
			failed++
			continue
		}
		if d.pendingDeletes[fetched.id] {
			if fetched.item.Deleted {
				delete(d.pendingDeletes, fetched.id)
			} else {
				// The read API still returns the pre-delete item; keep the
				// local deleted leaf or placeholder until it catches up.
				fetched.item.Deleted = true
				fetched.item.Text = ""
				fetched.item.By = ""
			}
		}
		if pending, ok := d.pendingEdits[fetched.id]; ok {
			if fetched.item.Deleted || editTextReady(fetched.item.Text, pending.base, pending.plain) {
				delete(d.pendingEdits, fetched.id)
			} else {
				// The read API still answers with the old text; keep the
				// local preview the reader just saved.
				fetched.item.Text = pending.preview
			}
		}
		fetched.item.Kids = d.keepPendingPosts(fetched.id, fetched.item.Kids)
		if wasReady && sameItem(n.item, fetched.item) {
			// Nothing changed: leave the mounted row and its signals alone.
			continue
		}
		oldKids := n.item.Kids
		n.item = fetched.item
		n.blocks = hnhtml.Parse(fetched.item.Text)
		n.status.Set(commentReady)
		n.errMsg.Set("")
		n.loading = false
		if !wasReady {
			continue
		}
		oldSet := make(map[int]bool, len(oldKids))
		for _, id := range oldKids {
			oldSet[id] = true
		}
		n.rev.Set(n.rev.Peek() + 1)
		for _, id := range fetched.item.Kids {
			if !oldSet[id] {
				newIDs[id] = true
			}
		}
		if n.shown >= len(oldKids) {
			// The reader had already reached the end of this branch, so
			// replies that arrived now join it instead of hiding behind
			// a "show more" row.
			n.shown = max(n.shown, len(fetched.item.Kids))
		}
	}
	d.story.Set(fresh)
	route, ok := d.app.stories[fresh.ID]
	if !ok || route.tab == nil {
		route.tab = d.tab
	}
	route.story = fresh
	d.app.stories[fresh.ID] = route
	if d.focusRootID == 0 {
		allShown := s.rootShown >= len(s.roots)
		s.roots = slices.Clone(fresh.Kids)
		if allShown {
			s.rootShown = len(s.roots)
		} else {
			s.rootShown = min(s.rootShown, len(s.roots))
		}
	}
	s.sync()
	count := len(newIDs)
	if d.focusRootID == 0 && fresh.Descendants > oldStory.Descendants {
		// The story's own count also includes comments under branches that
		// were not loaded or were skipped here, so it is the total the
		// reader is told about; the anchor below is the first one we can
		// actually open and scroll to.
		count = max(count, fresh.Descendants-oldStory.Descendants)
	}
	anchor := 0
	if count > 0 {
		anchor = s.firstNewComment(newIDs)
	}
	if anchor != 0 {
		d.newComments.Set(count)
		d.newAnchor = anchor
	} else {
		d.newComments.Set(0)
		d.newAnchor = 0
	}
	if !quiet {
		switch {
		case failed > 0:
			appToast(s.c, toastKindWarning, locales.StoryRefreshPartial())
		case count > 0 && anchor != 0:
			appToast(s.c, toastKindSuccess, locales.StoryRefreshedNew(count))
		default:
			appToast(s.c, toastKindSuccess, locales.StoryRefreshed())
		}
	}
}

// jumpToNew reveals the first new comment and asks the list watcher to
// glide to its row. The pill goes away as soon as it is tapped.
func (d *storyDetail) jumpToNew() {
	if d.store == nil || d.newAnchor == 0 {
		return
	}
	target := d.newAnchor
	if !d.store.reveal(target) {
		d.newComments.Set(0)
		d.newAnchor = 0
		return
	}
	d.newComments.Set(0)
	d.newAnchor = 0
	d.jumpTo.Set(target)
}

// refreshCommentsButton is the top bar action that fetches the story and
// its loaded comments again. It turns into a spinner while working.
func refreshCommentsButton(d *storyDetail) {
	if d == nil {
		return
	}
	label := locales.ActionRefreshComments()
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(iconButtonStyle)
	btn.Disabled(func() bool { return d.refreshing.Get() })
	btn.OnClick(func() { d.refresh() })
	btn.Children(func() {
		ui.Show(func() bool { return d.refreshing.Get() }, func() {
			ui.Spinner().Style(s.Width(18), s.Height(18))
		}, func() {
			ui.Icon(iconRefresh).Style(s.Width(20), s.Height(20))
		})
	})
}

// newCommentsPill floats over the top of the discussion after a refresh
// finds comments that were not there before. Tapping it opens the thread
// down to the first one.
func newCommentsPill(d *storyDetail) {
	label := func() string { return locales.StoryNewComments(d.newComments.Get()) }
	btn := ui.ButtonBase().Label(label).Style(newCommentsPillStyle)
	btn.Disabled(func() bool { return d.refreshing.Get() })
	btn.OnClick(d.jumpToNew)
	btn.Children(func() {
		ui.Icon(iconChevronDown).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Rotate(180))
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}
