package app

import (
	"context"
	"slices"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/egoist/mygo/ui"
)

const refreshCompensationTimeout = 2 * time.Minute

// freshItemRetryDelays is the backoff used while waiting for the read API
// to catch up with a write. The first read happens immediately.
var freshItemRetryDelays = []time.Duration{
	time.Second,
	2 * time.Second,
	4 * time.Second,
	8 * time.Second,
	10 * time.Second,
}

type pendingEdit struct {
	// preview is the local HTML shown until HN's read API catches up.
	preview string
	// plain is the text of preview, used to recognize the API's render.
	plain string
	// base is the API text from before the pending edit.
	base string
	// gen identifies the latest edit for this comment.
	gen int
}

func editTextReady(apiText, base, plain string) bool {
	return apiText != base && hnhtml.Text(apiText) == plain
}

// waitForFreshItem polls the fresh read endpoint until ready accepts an
// item or ctx ends. Hacker News applies writes on its website immediately,
// but its read API can keep returning the old item for a while.
func waitForFreshItem(ctx context.Context, api API, id int, ready func(hn.Item) bool, delays []time.Duration) (hn.Item, bool) {
	if delays == nil || len(delays) == 0 {
		delays = freshItemRetryDelays
	}
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			if !waitForCompensation(ctx, compensationDelay(attempt, delays)) {
				return hn.Item{}, false
			}
		}
		item, err := api.ItemFresh(ctx, id)
		if err == nil && ready(item) {
			return item, true
		}
		if ctx.Err() != nil {
			return hn.Item{}, false
		}
	}
}

func compensationDelay(attempt int, delays []time.Duration) time.Duration {
	if len(delays) == 0 {
		delays = freshItemRetryDelays
	}
	if attempt-1 < len(delays) {
		return delays[attempt-1]
	}
	return delays[len(delays)-1]
}

func waitForCompensation(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// watchFreshItem runs one compensation poll in the background and applies
// the item on the UI thread. The poll stops when the page goes away.
func (d *storyDetail) watchFreshItem(c *ui.Context, id int, ready func(hn.Item) bool, apply func(hn.Item)) {
	if d == nil || c == nil || id <= 0 || d.app == nil || d.app.api == nil {
		return
	}
	parent := context.Background()
	if d.ctx != nil {
		parent = d.ctx
	}
	ctx, cancel := context.WithTimeout(parent, refreshCompensationTimeout)
	delays := d.freshRetryDelays
	go func() {
		defer cancel()
		item, ok := waitForFreshItem(ctx, d.app.api, id, ready, delays)
		if !ok {
			return
		}
		c.Post(func() {
			if d.store == nil || d.store.closed {
				return
			}
			apply(item)
		})
	}()
}

// commentKids snapshots the children the reader currently sees under a
// comment or the story before a new comment is posted.
func (d *storyDetail) commentKids(commentID int) []int {
	if d == nil || commentID <= 0 {
		return nil
	}
	story := d.story.Peek()
	if story.ID == commentID {
		return slices.Clone(story.Kids)
	}
	if d.store == nil || d.store.closed {
		return nil
	}
	if n, ok := d.store.nodes[commentID]; ok && n.status.Peek() == commentReady {
		return slices.Clone(n.item.Kids)
	}
	return nil
}

// compensateNewComment waits until the parent's kids include an id that
// was not there before the post, then refreshes the discussion.
func (d *storyDetail) compensateNewComment(c *ui.Context, parentID int, oldKids []int) {
	if d == nil || parentID <= 0 {
		return
	}
	known := make(map[int]bool, len(oldKids))
	for _, id := range oldKids {
		known[id] = true
	}
	ready := func(it hn.Item) bool {
		for _, id := range it.Kids {
			if !known[id] {
				return true
			}
		}
		return false
	}
	d.watchFreshItem(c, parentID, ready, func(hn.Item) {
		d.refreshAfterPost()
	})
}

// compensateDeletedComment waits until the read API reports the deleted
// comment, then updates the thread and refreshes the story quietly.
func (d *storyDetail) compensateDeletedComment(c *ui.Context, commentID int) {
	if d == nil || commentID <= 0 {
		return
	}
	d.watchFreshItem(c, commentID, func(it hn.Item) bool {
		return it.Deleted
	}, func(it hn.Item) {
		d.applyCommentItem(commentID, it)
		d.refreshAfterDelete()
	})
}

// applyCommentEdit shows the reader's edit at once as a preview and waits
// for the read API to return the same text. The preview survives manual
// refreshes while the API still answers with the old text.
func (d *storyDetail) applyCommentEdit(c *ui.Context, commentID int, text string) {
	if d == nil || commentID <= 0 {
		return
	}
	preview := commentPreviewHTML(text)
	plain := hnhtml.Text(preview)
	base := ""
	if previous, ok := d.pendingEdits[commentID]; ok {
		base = previous.base
	}
	var n *commentNode
	if s := d.store; s != nil && !s.closed {
		if node, ok := s.nodes[commentID]; ok && node.status.Peek() == commentReady {
			n = node
		}
	}
	if base == "" && n != nil {
		base = n.item.Text
	}
	d.editGen++
	gen := d.editGen
	if d.pendingEdits == nil {
		d.pendingEdits = make(map[int]pendingEdit)
	}
	d.pendingEdits[commentID] = pendingEdit{preview: preview, plain: plain, base: base, gen: gen}
	if n != nil {
		n.item.Text = preview
		n.blocks = hnhtml.Parse(preview)
		n.rev.Set(n.rev.Peek() + 1)
	}
	ready := func(it hn.Item) bool {
		return it.Deleted || editTextReady(it.Text, base, plain)
	}
	d.watchFreshItem(c, commentID, ready, func(it hn.Item) {
		pending, ok := d.pendingEdits[commentID]
		if !ok || pending.gen != gen {
			return
		}
		delete(d.pendingEdits, commentID)
		d.applyCommentItem(commentID, it)
	})
}

// applyCommentItem replaces one loaded comment from a fresh read, bumping
// its revision so the mounted row redraws.
func (d *storyDetail) applyCommentItem(commentID int, item hn.Item) {
	s := d.store
	if s == nil || s.closed {
		return
	}
	if d.pendingDeletes[commentID] {
		if item.Deleted {
			delete(d.pendingDeletes, commentID)
		} else {
			item.Deleted = true
			item.Text = ""
			item.By = ""
		}
	}
	if item.Deleted {
		delete(d.pendingEdits, commentID)
	}
	item.Kids = d.keepPendingPosts(item.ID, item.Kids)
	n, ok := s.nodes[commentID]
	if !ok || n.status.Peek() != commentReady || sameItem(n.item, item) {
		return
	}
	n.item = item
	n.blocks = hnhtml.Parse(item.Text)
	n.rev.Set(n.rev.Peek() + 1)
	s.sync()
}

// compensateAction repairs read-API data after a write confirmed by the
// item page. The story's own score is the one affected field: voting a
// comment or favoriting an item changes no read-API data the app shows.
func (d *storyDetail) compensateAction(c *ui.Context, itemID int, kind itemActionKind, desired bool) {
	if d == nil || kind != itemActionVote || itemID != d.story.Peek().ID {
		return
	}
	oldScore := d.story.Peek().Score
	d.voteGen++
	gen := d.voteGen
	ready := func(it hn.Item) bool {
		if desired {
			return it.Score > oldScore
		}
		return it.Score < oldScore
	}
	d.watchFreshItem(c, itemID, ready, func(it hn.Item) {
		if gen != d.voteGen {
			return
		}
		d.applyStoryItem(it)
	})
}

func (d *storyDetail) applyStoryItem(item hn.Item) {
	if d == nil || item.ID != d.story.Peek().ID {
		return
	}
	item.Kids = d.keepPendingPosts(item.ID, item.Kids)
	d.story.Set(item)
	route, ok := d.app.stories[item.ID]
	if !ok || route.tab == nil {
		route.tab = d.tab
	}
	route.story = item
	d.app.stories[item.ID] = route
}
