package app

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const (
	// commentRootBatch is how many top-level comments join the list at
	// first, and how many more each "Show more comments" adds.
	commentRootBatch = 8
	// commentChildBatch is how many direct replies of one comment are
	// revealed at a time. A comment's remaining replies wait behind their
	// own button, so a thread with a thousand replies still starts small.
	commentChildBatch = 6
	// commentAutoExpandDepth is the depth below which replies open by
	// themselves. Top-level comments and their direct replies show their
	// children; deeper replies wait for a tap or for Focus mode, which
	// keeps the flat list manageable on a phone.
	commentAutoExpandDepth = 2
	// commentRailDepth is the deepest indentation drawn with thread rails.
	// Beyond it the rails stay put and a level chip in the header takes
	// over, instead of squeezing the text into a narrow column.
	commentRailDepth = 4
)

type commentStatus uint8

const (
	commentLoading commentStatus = iota
	commentReady
	commentFailed
)

// commentNode is one comment in a thread tree. Its children are the ids in
// item.Kids, once the item has arrived. The signals are the parts the UI
// follows; every mutation happens on the main thread.
type commentNode struct {
	id     int
	depth  int
	parent int

	item   hn.Item
	blocks []hnhtml.Block

	// translation holds this comment's translated blocks and which text they
	// belong to. It is read through rev, like the item and blocks.
	translation translationState

	status    *ui.Signal[commentStatus]
	errMsg    *ui.Signal[string]
	collapsed *ui.Signal[bool]
	expanded  *ui.Signal[bool]
	// rev bumps when a refresh replaces item and blocks, so a mounted row
	// rebuilds its author line, body and reply count.
	rev *ui.Signal[int]

	// local marks a comment shown optimistically before the read API
	// returns it. Its actions and menu wait for the real comment.
	local bool

	shown   int
	loading bool
}

type threadRowKind uint8

const (
	threadRowComment threadRowKind = iota
	threadRowMore
)

// threadRow is one visual row of a story's discussion. A comment row
// points at a node; a more row is the "Show N more replies" button below
// a comment, or the "Show more comments" button at the end of the roots.
type threadRow struct {
	Key   string
	Kind  threadRowKind
	ID    int // comment id, or the owner of a more row (0 for roots)
	Depth int
	More  int
}

// threadStore owns the comment tree of one screen. It is not shared between
// screens: Focus mode opens its own store rooted at the focused comment, so
// its indentation starts from zero and its loading state is independent.
//
// The list is flattened from three pieces: which roots are revealed, which
// nodes are expanded, and which kids of each expanded node have been shown.
// emit walks that shape, loading a child node only when it is about to be
// drawn as a row. Rows later mount and request their own item.
type threadStore struct {
	api    API
	c      *ui.Context
	ctx    context.Context
	cancel context.CancelFunc
	closed bool

	roots      []int
	rootShown  int
	rootBatch  int
	childBatch int
	focusRoot  int

	nodes map[int]*commentNode
	rows  *ui.Signal[[]threadRow]
}

func newThreadStore(api API, c *ui.Context, roots []int, focusRoot int) *threadStore {
	ctx, cancel := context.WithCancel(context.Background())
	s := &threadStore{
		api:        api,
		c:          c,
		ctx:        ctx,
		cancel:     cancel,
		roots:      append([]int(nil), roots...),
		rootBatch:  commentRootBatch,
		childBatch: commentChildBatch,
		focusRoot:  focusRoot,
		nodes:      make(map[int]*commentNode),
		rows:       ui.NewSignalFunc[[]threadRow](nil, nil),
	}
	s.rootShown = min(s.rootBatch, len(s.roots))
	s.sync()
	return s
}

func (s *threadStore) Close() {
	if s.closed {
		return
	}
	s.closed = true
	s.cancel()
}

// sync rebuilds the flat row list from the current shape.
func (s *threadStore) sync() {
	if s.closed {
		return
	}
	s.rows.Set(s.flatten())
}

func (s *threadStore) flatten() []threadRow {
	rows := make([]threadRow, 0, 16)
	top := min(s.rootShown, len(s.roots))
	for _, id := range s.roots[:top] {
		s.emit(s.node(id, 0, 0), &rows)
	}
	if rest := len(s.roots) - top; rest > 0 {
		rows = append(rows, threadRow{
			Key:   "more:0",
			Kind:  threadRowMore,
			ID:    0,
			Depth: 0,
			More:  rest,
		})
	}
	return rows
}

func (s *threadStore) emit(n *commentNode, rows *[]threadRow) {
	// Hacker News hides a deleted comment that has no replies, while a
	// deleted comment with replies stays as the "[deleted]" placeholder
	// that keeps its branch together. The read API can keep deleted leaf
	// ids in the parent's kids for a while, so filter here as well.
	if n.status.Peek() == commentReady && n.item.Deleted && len(n.item.Kids) == 0 {
		return
	}
	*rows = append(*rows, threadRow{
		Key:   "comment:" + strconv.Itoa(n.id),
		Kind:  threadRowComment,
		ID:    n.id,
		Depth: n.depth,
	})
	if n.status.Peek() != commentReady || n.collapsed.Peek() || !n.expanded.Peek() {
		return
	}
	kids := n.item.Kids
	shown := min(n.shown, len(kids))
	for _, kid := range kids[:shown] {
		s.emit(s.node(kid, n.depth+1, n.id), rows)
	}
	if rest := len(kids) - shown; rest > 0 {
		*rows = append(*rows, threadRow{
			Key:   "more:" + strconv.Itoa(n.id),
			Kind:  threadRowMore,
			ID:    n.id,
			Depth: n.depth + 1,
			More:  rest,
		})
	}
}

// node returns the node for id, making it on first sight. Its children are
// not made until it has loaded and is expanded.
func (s *threadStore) node(id, depth, parent int) *commentNode {
	if n, ok := s.nodes[id]; ok {
		return n
	}
	n := &commentNode{
		id:        id,
		depth:     depth,
		parent:    parent,
		status:    ui.NewSignal(commentLoading),
		errMsg:    ui.NewSignal(""),
		collapsed: ui.NewSignal(false),
		expanded:  ui.NewSignal(depth < commentAutoExpandDepth),
		rev:       ui.NewSignal(0),
		shown:     s.childBatch,
	}
	s.nodes[id] = n
	return n
}

// want starts loading a node's item at most once. It is called when a
// comment row mounts.
func (s *threadStore) want(n *commentNode) {
	if s.closed || n.loading || n.status.Peek() != commentLoading {
		return
	}
	n.loading = true
	id := n.id
	go func() {
		it, err := s.api.Item(s.ctx, id)
		s.c.Post(func() { s.applyFetch(id, it, err) })
	}()
}

func (s *threadStore) applyFetch(id int, it hn.Item, err error) {
	if s.closed {
		return
	}
	n, ok := s.nodes[id]
	if !ok {
		return
	}
	n.loading = false
	if err != nil {
		if s.ctx.Err() != nil {
			return
		}
		n.errMsg.Set(describeCommentError(err))
		n.status.Set(commentFailed)
		return
	}
	n.item = it
	n.blocks = hnhtml.Parse(it.Text)
	n.status.Set(commentReady)
	s.sync()
}

// retry asks for a failed comment again.
func (s *threadStore) retry(n *commentNode) {
	if s.closed || n.status.Peek() != commentFailed {
		return
	}
	n.loading = false
	n.errMsg.Set("")
	n.status.Set(commentLoading)
	s.want(n)
}

// expandReplies shows the first batch of a comment's replies.
func (s *threadStore) expandReplies(n *commentNode) {
	if s.closed || n.expanded.Peek() {
		return
	}
	n.expanded.Set(true)
	s.sync()
}

// toggleCollapsed folds a comment's body and its whole subtree into its
// header, or brings them back. The expanded state survives, so unfolding
// returns the thread to the shape it had.
func (s *threadStore) toggleCollapsed(n *commentNode) {
	if s.closed {
		return
	}
	n.collapsed.Set(!n.collapsed.Peek())
	s.sync()
}

// showMore reveals another batch below a node, or another batch of
// top-level comments when the owner is 0.
func (s *threadStore) showMore(row threadRow) {
	if s.closed {
		return
	}
	if row.ID == 0 {
		s.rootShown = min(s.rootShown+s.rootBatch, len(s.roots))
	} else {
		n, ok := s.nodes[row.ID]
		if !ok {
			return
		}
		n.shown = min(n.shown+s.childBatch, len(n.item.Kids))
	}
	s.sync()
}

// refreshable returns the ids of the comments currently laid out in the
// flattened discussion, so a refresh fetches what the reader can see or
// expand, not every node ever loaded. A branch the reader folded away is
// not shown, and its hidden replies are not fetched again.
func (s *threadStore) refreshable() []int {
	rows := s.rows.Peek()
	ids := make([]int, 0, len(rows))
	seen := make(map[int]bool, len(rows))
	for _, row := range rows {
		if row.Kind != threadRowComment || seen[row.ID] {
			continue
		}
		n, ok := s.nodes[row.ID]
		if !ok || n.local || n.status.Peek() == commentLoading {
			continue
		}
		seen[row.ID] = true
		ids = append(ids, row.ID)
	}
	return ids
}

// reveal opens the thread down to id: the root batch grows to hold its root,
// every ancestor is uncollapsed and expanded, and each shows the batch that
// holds the next step. It reports whether id belongs to a branch whose items
// are loaded, so the caller can scroll to a row that exists.
func (s *threadStore) reveal(id int) bool {
	if s.closed || id <= 0 {
		return false
	}
	for i, root := range s.roots {
		if root == id {
			s.rootShown = max(s.rootShown, i+1)
			s.sync()
			return true
		}
		n, ok := s.nodes[root]
		if !ok || n.status.Peek() != commentReady {
			continue
		}
		if s.revealUnder(n, id) {
			s.rootShown = max(s.rootShown, i+1)
			s.sync()
			return true
		}
	}
	return false
}

// showPath lays out a loaded branch without relying on its rows having
// been mounted: items run from the top-level comment down to the target.
// It expands each ancestor, shows the batch that holds the next step, and
// reports false when the branch no longer matches the story's tree.
func (s *threadStore) showPath(items []hn.Item) bool {
	if s.closed || len(items) == 0 {
		return false
	}
	rootIndex := slices.Index(s.roots, items[0].ID)
	if rootIndex < 0 {
		return false
	}
	for i := 1; i < len(items); i++ {
		if items[i].Parent != items[i-1].ID {
			return false
		}
	}
	parent := 0
	for i, it := range items {
		if i > 0 {
			ancestor := s.nodes[parent]
			if ancestor == nil {
				return false
			}
			kidIndex := slices.Index(ancestor.item.Kids, it.ID)
			if kidIndex < 0 {
				return false
			}
			ancestor.collapsed.Set(false)
			ancestor.expanded.Set(true)
			ancestor.shown = max(ancestor.shown, kidIndex+1)
		}
		n := s.node(it.ID, i, parent)
		wasReady := n.status.Peek() == commentReady
		n.item = it
		n.blocks = hnhtml.Parse(it.Text)
		n.loading = false
		n.errMsg.Set("")
		n.status.Set(commentReady)
		if wasReady {
			// A row already on screen rebuilt from the old item; let it
			// follow the one the branch walk returned.
			n.rev.Set(n.rev.Peek() + 1)
		}
		parent = it.ID
	}
	s.rootShown = max(s.rootShown, rootIndex+1)
	s.sync()
	return true
}

// revealUnder opens the branch below n that holds id.
func (s *threadStore) revealUnder(n *commentNode, id int) bool {
	for i, kid := range n.item.Kids {
		if kid == id {
			n.collapsed.Set(false)
			n.expanded.Set(true)
			n.shown = max(n.shown, i+1)
			return true
		}
		child, ok := s.nodes[kid]
		if !ok || child.status.Peek() != commentReady {
			continue
		}
		if s.revealUnder(child, id) {
			n.collapsed.Set(false)
			n.expanded.Set(true)
			n.shown = max(n.shown, i+1)
			return true
		}
	}
	return false
}

// firstNewComment returns the first id in newIDs met walking the loaded tree
// in display order, or 0 when none of them is in a loaded branch. New
// comments are appended to their parent's kids, so this is the topmost new
// comment the reader meets when scrolling down.
func (s *threadStore) firstNewComment(newIDs map[int]bool) int {
	var walk func(id int) int
	walk = func(id int) int {
		if newIDs[id] {
			return id
		}
		n, ok := s.nodes[id]
		if !ok || n.status.Peek() != commentReady {
			return 0
		}
		for _, kid := range n.item.Kids {
			if found := walk(kid); found != 0 {
				return found
			}
		}
		return 0
	}
	for _, root := range s.roots {
		if found := walk(root); found != 0 {
			return found
		}
	}
	return 0
}

func describeCommentError(err error) string {
	switch {
	case errors.Is(err, hn.ErrNotFound):
		return locales.CommentErrNotFound()
	case errors.Is(err, context.DeadlineExceeded):
		return locales.CommentErrTimeout()
	case errors.Is(err, context.Canceled):
		return locales.CommentErrCanceled()
	default:
		return locales.CommentErrNetwork()
	}
}
