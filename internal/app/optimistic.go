package app

import (
	"context"
	"slices"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/egoist/mygo/ui"
)

// postMatchGrace lets a just-posted comment match by exact text first. A
// different formatting rule may keep the read API's text from matching
// the preview, so after this grace period the newest new comment by the
// same author is used instead.
const postMatchGrace = 15 * time.Second

// pendingPost is one local comment inserted before Hacker News' read API
// returns it. Its temporary id lives only in this page's store.
type pendingPost struct {
	id       int
	parentID int
	author   string
	preview  string
	plain    string
	// baseline is the parent's kids before the post, used to keep new
	// real comments hidden until the compensation poll recognizes ours.
	baseline map[int]bool
}

// applyPostedComment inserts the just-posted comment at once and starts
// the poll that finds its real id. The local row is marked as syncing and
// gets no actions or context menu until it is real.
func (d *storyDetail) applyPostedComment(c *ui.Context, parentID int, author, text string, oldKids []int) {
	if d == nil || c == nil || parentID <= 0 {
		return
	}
	s := d.store
	if s == nil || s.closed {
		return
	}
	storyID := d.story.Peek().ID
	var parentNode *commentNode
	if parentID != storyID {
		parentNode = s.nodes[parentID]
		if parentNode == nil || parentNode.status.Peek() != commentReady {
			// The row should be there for any reachable reply button;
			// fall back to the non-optimistic compensation if it is not.
			d.compensateNewComment(c, parentID, oldKids)
			return
		}
	}

	preview := commentPreviewHTML(text)
	d.localCommentID--
	tempID := d.localCommentID
	depth, parent := 0, 0
	if parentNode != nil {
		depth, parent = parentNode.depth+1, parentID
	}
	node := &commentNode{
		id:        tempID,
		depth:     depth,
		parent:    parent,
		item:      hn.Item{ID: tempID, Type: "comment", Parent: parentID, By: author, Time: c.Now().Unix(), Text: preview},
		blocks:    hnhtml.Parse(preview),
		status:    ui.NewSignal(commentReady),
		errMsg:    ui.NewSignal(""),
		collapsed: ui.NewSignal(false),
		expanded:  ui.NewSignal(false),
		rev:       ui.NewSignal(0),
		shown:     s.childBatch,
		local:     true,
	}
	s.nodes[tempID] = node
	baseline := make(map[int]bool, len(oldKids))
	for _, id := range oldKids {
		baseline[id] = true
	}
	d.pendingPosts[tempID] = pendingPost{
		id:       tempID,
		parentID: parentID,
		author:   author,
		preview:  preview,
		plain:    hnhtml.Text(preview),
		baseline: baseline,
	}

	if parentNode == nil {
		story := d.story.Peek()
		story.Kids = append(slices.Clone(story.Kids), tempID)
		d.applyStoryItem(story)
		s.roots = append(s.roots, tempID)
		// A just-posted top-level comment should not hide behind the
		// "Show more comments" row, so reveal its root right away.
		s.rootShown = len(s.roots)
	} else {
		parentNode.item.Kids = append(slices.Clone(parentNode.item.Kids), tempID)
		parentNode.shown = len(parentNode.item.Kids)
		parentNode.expanded.Set(true)
		parentNode.collapsed.Set(false)
		parentNode.rev.Set(parentNode.rev.Peek() + 1)
	}
	s.sync()
	d.jumpTo.Set(tempID)
	d.watchPostedComment(c, tempID)
}

// keepPendingPosts preserves this page's optimistic comments and hides
// API children that arrived while a post is still being recognized.
// Otherwise a manual refresh could show a duplicate or drop the local
// placeholder before its real comment is identified.
func (d *storyDetail) keepPendingPosts(parentID int, kids []int) []int {
	if len(d.pendingPosts) == 0 {
		return kids
	}
	allowed := make(map[int]bool)
	var temps []int
	for _, post := range d.pendingPosts {
		if post.parentID != parentID {
			continue
		}
		temps = append(temps, post.id)
		allowed[post.id] = true
		for id := range post.baseline {
			allowed[id] = true
		}
	}
	if len(temps) == 0 {
		return kids
	}
	// Temporary ids count down, so descending id order is oldest first.
	slices.Sort(temps)
	slices.Reverse(temps)
	out := make([]int, 0, len(kids)+len(temps))
	seen := make(map[int]bool, len(kids)+len(temps))
	for _, id := range kids {
		if !allowed[id] || seen[id] {
			continue
		}
		out = append(out, id)
		seen[id] = true
	}
	for _, id := range temps {
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out
}

// watchPostedComment finds the real comment behind one optimistic post,
// swaps the placeholder for it, and then refreshes the discussion.
func (d *storyDetail) watchPostedComment(c *ui.Context, postID int) {
	if d == nil || c == nil || d.app == nil || d.app.api == nil {
		return
	}
	post, ok := d.pendingPosts[postID]
	if !ok {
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
		real, ok := waitForPostedComment(ctx, d.app.api, post.parentID, post.baseline, post.author, post.plain, delays)
		if !ok {
			return
		}
		c.Post(func() {
			if d.store == nil || d.store.closed {
				return
			}
			current, ok := d.pendingPosts[postID]
			if !ok {
				return
			}
			d.finalizePostedComment(current, real)
		})
	}()
}

// waitForPostedComment polls the parent's fresh item and its new children
// until one is the just-posted comment. An exact text match wins; a new
// comment by the same author is the fallback when HN reformats the text.
func waitForPostedComment(ctx context.Context, api API, parentID int, baseline map[int]bool, author, plain string, delays []time.Duration) (hn.Item, bool) {
	start := time.Now()
	for attempt := 0; ; attempt++ {
		if attempt > 0 && !waitForCompensation(ctx, compensationDelay(attempt, delays)) {
			return hn.Item{}, false
		}
		parent, err := api.ItemFresh(ctx, parentID)
		if err != nil {
			if ctx.Err() != nil {
				return hn.Item{}, false
			}
			continue
		}
		var fallback hn.Item
		hasFallback := false
		for _, kid := range parent.Kids {
			if baseline[kid] {
				continue
			}
			item, err := api.ItemFresh(ctx, kid)
			if err != nil {
				continue
			}
			if item.Deleted || (author != "" && item.By != author) {
				continue
			}
			if hnhtml.Text(item.Text) == plain {
				return item, true
			}
			if author != "" && (!hasFallback || item.Time > fallback.Time) {
				fallback, hasFallback = item, true
			}
		}
		if hasFallback && time.Since(start) >= postMatchGrace {
			return fallback, true
		}
		if ctx.Err() != nil {
			return hn.Item{}, false
		}
	}
}

func (d *storyDetail) finalizePostedComment(post pendingPost, real hn.Item) {
	s := d.store
	if s == nil || s.closed {
		return
	}
	old := s.nodes[post.id]
	delete(d.pendingPosts, post.id)
	if old == nil {
		d.refreshAfterPost()
		return
	}
	if post.parentID == d.story.Peek().ID {
		story := d.story.Peek()
		story.Kids = replaceCommentID(story.Kids, post.id, real.ID)
		d.applyStoryItem(story)
		s.roots = replaceCommentID(s.roots, post.id, real.ID)
		s.rootShown = min(s.rootShown, len(s.roots))
	} else if parent, ok := s.nodes[post.parentID]; ok {
		parent.item.Kids = replaceCommentID(parent.item.Kids, post.id, real.ID)
		parent.shown = min(parent.shown, len(parent.item.Kids))
		parent.rev.Set(parent.rev.Peek() + 1)
	}

	realNode, ok := s.nodes[real.ID]
	if !ok {
		realNode = &commentNode{
			id:        real.ID,
			depth:     old.depth,
			parent:    old.parent,
			status:    ui.NewSignal(commentReady),
			errMsg:    ui.NewSignal(""),
			collapsed: ui.NewSignal(false),
			expanded:  ui.NewSignal(old.depth < commentAutoExpandDepth),
			rev:       ui.NewSignal(0),
			shown:     s.childBatch,
		}
		s.nodes[real.ID] = realNode
	}
	realNode.item = real
	realNode.blocks = hnhtml.Parse(real.Text)
	realNode.status.Set(commentReady)
	realNode.errMsg.Set("")
	realNode.loading = false
	realNode.local = false
	if ok {
		realNode.rev.Set(realNode.rev.Peek() + 1)
	}
	delete(s.nodes, post.id)
	s.sync()
	d.jumpTo.Set(real.ID)
	d.refreshAfterPost()
}

// replaceCommentID swaps a local placeholder id for the real comment id,
// keeping one copy of the real id if it is already present.
func replaceCommentID(ids []int, oldID, newID int) []int {
	out := make([]int, 0, len(ids))
	seenNew := false
	for _, id := range ids {
		switch id {
		case oldID:
			if !seenNew {
				out = append(out, newID)
				seenNew = true
			}
		case newID:
			if !seenNew {
				out = append(out, id)
				seenNew = true
			}
		default:
			out = append(out, id)
		}
	}
	if !seenNew {
		out = append(out, newID)
	}
	return out
}

// applyCommentDeleted hides a leaf or keeps a deleted placeholder at once,
// before the read API reports it deleted.
func (d *storyDetail) applyCommentDeleted(commentID int) {
	if d == nil || commentID <= 0 {
		return
	}
	d.pendingDeletes[commentID] = true
	delete(d.pendingEdits, commentID)
	s := d.store
	if s == nil || s.closed {
		return
	}
	n, ok := s.nodes[commentID]
	if !ok || n.status.Peek() != commentReady {
		return
	}
	n.item.Deleted = true
	n.item.Text = ""
	n.item.By = ""
	n.blocks = nil
	n.rev.Set(n.rev.Peek() + 1)
	s.sync()
}
