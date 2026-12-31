package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

func composerFixture(t *testing.T) (*App, *fakeAPI, hn.Item, hn.Item) {
	t.Helper()
	story := hn.Item{
		ID:          100,
		Type:        "story",
		By:          "pg",
		Time:        testNow.Add(-time.Hour).Unix(),
		Title:       "A story for replies",
		URL:         "https://example.com/story",
		Score:       10,
		Descendants: 1,
		Kids:        []int{1},
	}
	parent := hn.Item{
		ID:     1,
		Type:   "comment",
		Parent: story.ID,
		By:     "bob",
		Time:   testNow.Add(-30 * time.Minute).Unix(),
		Text:   "<p>Parent comment.</p>",
	}
	api := newFakeAPI()
	api.addItems(story, parent)
	a := newTestApp(api)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	return a, api, story, parent
}

func TestCommentReplyPostsAndRefreshesThread(t *testing.T) {
	a, api, story, parent := composerFixture(t)
	session := accountSessionOf(t, a)
	reply := hn.Item{
		ID:     2,
		Type:   "comment",
		Parent: parent.ID,
		By:     "alice",
		Time:   testNow.Unix(),
		Text:   "<p>A test reply</p>",
	}
	session.servePostComment(func(_ context.Context, cookies []*http.Cookie, parentID, storyID int, text string) error {
		if parentID != parent.ID || storyID != story.ID || text != "A test reply" {
			t.Errorf("PostComment(%d, %d, %q), want parent %d story %d", parentID, storyID, text, parent.ID, story.ID)
		}
		if len(cookies) == 0 {
			t.Error("PostComment got no session cookies")
		}
		updatedParent := parent
		updatedParent.Kids = []int{reply.ID}
		updatedStory := story
		updatedStory.Descendants++
		api.addItems(updatedStory, updatedParent, reply)
		return nil
	})

	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "parent comment", func() bool { return tt.HasText("Parent comment.") })
	replyLabel := locales.ActionReplyTo("bob")
	waitFor(t, tt, "reply button", func() bool {
		_, ok := tt.AccessNamed(replyLabel)
		return ok
	})
	if err := tt.Click(replyLabel); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "comment editor", func() bool {
		_, ok := tt.AccessNamed(locales.ActionPostComment())
		return ok
	})
	tt.Advance(time.Second)
	if got := d.composer.target.Peek(); got.parent != parent.ID || got.author != "bob" || got.story {
		t.Errorf("composer target = %+v, want reply to bob", got)
	}
	if err := tt.Focus(locales.CommentInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("A test reply")
	if err := tt.Click(locales.ActionPostComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "posted reply in the refreshed thread", func() bool {
		// The text appears as soon as the optimistic row is inserted; the
		// compensation goroutine then polls the read API and refreshes the
		// story. Wait for that poll before asserting it happened.
		return tt.HasText("A test reply") && !d.composer.open.Peek() &&
			api.freshItemCallCount(story.ID) > 0
	})
	calls := session.postCommentSnapshot()
	if len(calls) != 1 {
		t.Fatalf("PostComment calls = %+v, want one", calls)
	}
	if calls[0].ParentID != parent.ID || calls[0].StoryID != story.ID || calls[0].Text != "A test reply" {
		t.Errorf("PostComment call = %+v", calls[0])
	}
	if d.composer.draft.Peek() != "" {
		t.Errorf("draft = %q, want it cleared after posting", d.composer.draft.Peek())
	}
	if _, ok := d.composer.drafts[commentDraftKey{parent: parent.ID}]; ok {
		t.Error("saved draft remains after posting")
	}
	if got := api.freshItemCallCount(story.ID); got == 0 {
		t.Error("posting did not refresh the story")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestPostIsImmediateAndCompensatesLater(t *testing.T) {
	a, api, story, parent := composerFixture(t)
	session := accountSessionOf(t, a)
	reply := hn.Item{
		ID:     2,
		Type:   "comment",
		Parent: parent.ID,
		By:     "alice",
		Time:   testNow.Unix(),
		Text:   "<p>My new reply.</p>",
	}
	session.servePostComment(func(_ context.Context, _ []*http.Cookie, parentID, storyID int, text string) error {
		if parentID != parent.ID || storyID != story.ID || text != "My new reply." {
			t.Errorf("PostComment(%d, %d, %q), want parent %d story %d", parentID, storyID, text, parent.ID, story.ID)
		}
		// Hacker News accepted the reply, but its read API has not caught
		// up yet.
		return nil
	})

	d := newStoryDetailForTest(a, story, 0)
	d.freshRetryDelays = []time.Duration{20 * time.Millisecond}
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "parent comment", func() bool { return tt.HasText("Parent comment.") })
	replyLabel := locales.ActionReplyTo("bob")
	waitFor(t, tt, "reply button", func() bool {
		_, ok := tt.AccessNamed(replyLabel)
		return ok
	})
	if err := tt.Click(replyLabel); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "comment editor", func() bool {
		_, ok := tt.AccessNamed(locales.ActionPostComment())
		return ok
	})
	tt.Advance(time.Second)
	if err := tt.Focus(locales.CommentInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("My new reply.")
	if err := tt.Click(locales.ActionPostComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "reply posted and editor closed", func() bool {
		return len(session.postCommentSnapshot()) == 1 && !d.composer.open.Peek()
	})
	waitFor(t, tt, "optimistic reply shown immediately", func() bool {
		return tt.HasText("My new reply.")
	})
	if len(d.pendingPosts) != 1 {
		t.Fatalf("pending posts = %d, want one optimistic reply", len(d.pendingPosts))
	}
	var tempID int
	for id := range d.pendingPosts {
		tempID = id
	}
	if n := d.store.nodes[tempID]; n == nil || !n.local {
		t.Fatalf("optimistic node %d = %+v, want a local node", tempID, n)
	}
	if !tt.HasText(locales.CommentSyncing()) {
		t.Errorf("optimistic reply has no syncing indicator: %v", tt.Texts())
	}
	if _, ok := tt.AccessNamed(locales.ActionDeleteComment()); ok {
		t.Error("optimistic reply offers actions before the read API has it")
	}
	waitFor(t, tt, "parent polled for the new reply", func() bool {
		return api.freshItemCallCount(parent.ID) > 0
	})
	if got := api.freshItemCallCount(story.ID); got != 0 {
		t.Errorf("story refreshed %d times before the read API had the reply", got)
	}
	d.refresh()
	waitFor(t, tt, "manual refresh while the read API is stale", func() bool {
		return api.freshItemCallCount(story.ID) > 0 && !d.refreshing.Peek()
	})
	if !tt.HasText("My new reply.") {
		t.Error("a stale refresh removed the optimistic reply")
	}
	if len(d.pendingPosts) != 1 {
		t.Errorf("pending posts after stale refresh = %d, want one", len(d.pendingPosts))
	}
	if pn := d.store.nodes[parent.ID]; pn == nil || len(pn.item.Kids) != 1 || pn.item.Kids[0] != tempID {
		t.Errorf("parent kids after stale refresh = %+v, want only the optimistic reply", pn)
	}

	freshBefore := api.freshItemCallCount(story.ID)
	updatedParent := parent
	updatedParent.Kids = []int{reply.ID}
	updatedStory := story
	updatedStory.Descendants++
	api.addItems(reply, updatedParent, updatedStory)
	waitFor(t, tt, "real reply replaces the optimistic one", func() bool {
		_, pending := d.pendingPosts[tempID]
		n := d.store.nodes[reply.ID]
		return !pending && n != nil && n.status.Peek() == commentReady && !n.local
	})
	waitFor(t, tt, "story refreshed after the read API caught up", func() bool {
		return api.freshItemCallCount(story.ID) > freshBefore && !d.refreshing.Peek()
	})
	if _, ok := d.store.nodes[tempID]; ok {
		t.Error("the temporary artifact node stayed after its real comment arrived")
	}
	if !tt.HasText("My new reply.") || tt.HasText(locales.CommentSyncing()) {
		t.Errorf("reply after sync = %v, want the real comment without a syncing row", tt.Texts())
	}
	waitAccessNamed(t, tt, locales.ActionDeleteComment())
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
}

func TestTopLevelPostIsImmediateAndSurvivesStaleRefresh(t *testing.T) {
	a, api, story, _ := composerFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	newRoot := hn.Item{
		ID:     3,
		Type:   "comment",
		Parent: story.ID,
		By:     "alice",
		Time:   testNow.Unix(),
		Text:   "<p>New root comment.</p>",
	}
	session.servePostComment(func(_ context.Context, _ []*http.Cookie, parentID, storyID int, text string) error {
		if parentID != story.ID || storyID != story.ID || text != "New root comment." {
			t.Errorf("PostComment(%d, %d, %q), want a story comment", parentID, storyID, text)
		}
		return nil
	})

	d := newStoryDetailForTest(a, story, 0)
	d.freshRetryDelays = []time.Duration{20 * time.Millisecond}
	tt := newStoryPageTester(t, d, 900)
	waitFor(t, tt, "story page and its comment", func() bool {
		return tt.HasText("Parent comment.") && a.account.state.Peek().kind == accountSignedIn
	})
	waitAccessNamed(t, tt, locales.ActionAddComment())
	if err := tt.Click(locales.ActionAddComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "comment editor", func() bool {
		_, ok := tt.AccessNamed(locales.ActionPostComment())
		return ok
	})
	tt.Advance(time.Second)
	if err := tt.Focus(locales.CommentInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("New root comment.")
	if err := tt.Click(locales.ActionPostComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "top-level comment shown immediately", func() bool {
		return len(session.postCommentSnapshot()) == 1 && !d.composer.open.Peek() &&
			tt.HasText("New root comment.")
	})
	if len(d.pendingPosts) != 1 {
		t.Fatalf("pending posts = %d, want one optimistic root", len(d.pendingPosts))
	}
	var tempID int
	for id := range d.pendingPosts {
		tempID = id
	}
	node := d.store.nodes[tempID]
	if node == nil || !node.local || node.depth != 0 || node.parent != 0 {
		t.Fatalf("optimistic root = %+v, want a local depth-0 comment", node)
	}
	if got := d.story.Peek().Kids; len(got) != 2 || got[1] != tempID {
		t.Errorf("story kids = %v, want the optimistic root at the end", got)
	}
	if got := d.store.roots; len(got) != 2 || got[1] != tempID {
		t.Errorf("store roots = %v, want the optimistic root at the end", got)
	}
	if !tt.HasText(locales.CommentSyncing()) {
		t.Errorf("optimistic root has no syncing indicator: %v", tt.Texts())
	}

	freshBefore := api.freshItemCallCount(story.ID)
	d.refresh()
	waitFor(t, tt, "manual refresh while the read API is stale", func() bool {
		return api.freshItemCallCount(story.ID) > freshBefore && !d.refreshing.Peek()
	})
	if !tt.HasText("New root comment.") {
		t.Error("a stale refresh removed the optimistic root")
	}
	if got := d.story.Peek().Kids; len(got) != 2 || got[1] != tempID {
		t.Errorf("story kids after stale refresh = %v, want one optimistic root", got)
	}
	if got := d.store.roots; len(got) != 2 || got[1] != tempID {
		t.Errorf("store roots after stale refresh = %v, want one optimistic root", got)
	}

	freshBefore = api.freshItemCallCount(story.ID)
	updatedStory := story
	updatedStory.Descendants++
	updatedStory.Kids = append(slices.Clone(story.Kids), newRoot.ID)
	api.addItems(newRoot, updatedStory)
	waitFor(t, tt, "real root replaces the optimistic one", func() bool {
		_, pending := d.pendingPosts[tempID]
		n := d.store.nodes[newRoot.ID]
		return !pending && n != nil && n.status.Peek() == commentReady && !n.local
	})
	waitFor(t, tt, "story refreshed after the read API caught up", func() bool {
		return api.freshItemCallCount(story.ID) > freshBefore && !d.refreshing.Peek()
	})
	if !tt.HasText("New root comment.") || tt.HasText(locales.CommentSyncing()) {
		t.Errorf("root after sync = %v, want the real comment without a syncing row", tt.Texts())
	}
	if got := d.story.Peek().Kids; len(got) != 2 || got[1] != newRoot.ID {
		t.Errorf("story kids after sync = %v, want the real root", got)
	}
	if got := d.store.roots; len(got) != 2 || got[1] != newRoot.ID {
		t.Errorf("store roots after sync = %v, want the real root", got)
	}
}

func TestCommentComposerKeepsDraftOnFailure(t *testing.T) {
	a, api, story, parent := composerFixture(t)
	session := accountSessionOf(t, a)
	session.servePostComment(func(_ context.Context, _ []*http.Cookie, _, _ int, _ string) error {
		return errors.New("offline")
	})

	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "parent comment", func() bool { return tt.HasText("Parent comment.") })
	replyLabel := locales.ActionReplyTo("bob")
	waitFor(t, tt, "reply button", func() bool {
		_, ok := tt.AccessNamed(replyLabel)
		return ok
	})
	if err := tt.Click(replyLabel); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "comment editor", func() bool {
		_, ok := tt.AccessNamed(locales.ActionPostComment())
		return ok
	})
	tt.Advance(time.Second)

	if err := tt.Click(locales.ActionPostComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "empty comment message", func() bool {
		return tt.HasText(locales.CommentComposeEmpty())
	})
	if calls := session.postCommentSnapshot(); len(calls) != 0 {
		t.Fatalf("empty draft reached PostComment: %+v", calls)
	}

	if err := tt.Focus(locales.CommentInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep this draft")
	if err := tt.Click(locales.ActionPostComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "failed comment message", func() bool {
		return tt.HasText(locales.CommentPostFailed())
	})
	if !d.composer.open.Peek() {
		t.Error("the editor closed after a failed post")
	}
	if got := d.composer.draft.Peek(); got != "Keep this draft" {
		t.Errorf("draft after failure = %q, want the typed text", got)
	}
	if calls := session.postCommentSnapshot(); len(calls) != 1 {
		t.Fatalf("PostComment calls = %+v, want one", calls)
	}
	if got := api.freshItemCallCount(story.ID); got != 0 {
		t.Errorf("failed post refreshed the story %d times", got)
	}

	if err := tt.Click(locales.ActionCancel()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "draft saved when the editor closes", func() bool {
		_, saved := d.composer.drafts[commentDraftKey{parent: parent.ID}]
		return !d.composer.open.Peek() && saved
	})
	tt.Advance(time.Second)
	if err := tt.Click(replyLabel); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "editor reopened with the draft", func() bool {
		_, ok := tt.AccessNamed(locales.ActionPostComment())
		return ok && d.composer.open.Peek()
	})
	if got := d.composer.draft.Peek(); got != "Keep this draft" {
		t.Errorf("reopened draft = %q, want the saved text", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestStoryTopBarAddsCommentFromStoryPage(t *testing.T) {
	a, api, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.servePostComment(func(_ context.Context, _ []*http.Cookie, parentID, storyID int, text string) error {
		if parentID != story.ID || storyID != story.ID || text != "Top-level comment" {
			t.Errorf("PostComment(%d, %d, %q), want story %d", parentID, storyID, text, story.ID)
		}
		newComment := hn.Item{
			ID:     1000,
			Type:   "comment",
			Parent: story.ID,
			By:     "alice",
			Time:   testNow.Unix(),
			Text:   "<p>Top-level comment</p>",
		}
		updatedStory := story
		updatedStory.Descendants++
		updatedStory.Kids = append(slices.Clone(story.Kids), newComment.ID)
		api.addItems(newComment, updatedStory)
		return nil
	})

	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "story page", func() bool {
		return tt.HasText(locales.StoryWindowDiscussion()) && tt.HasText("Root one with")
	})
	addLabel := locales.ActionAddComment()
	waitFor(t, tt, "add comment action", func() bool {
		_, ok := tt.AccessNamed(addLabel)
		return ok
	})
	if err := tt.Click(addLabel); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "comment editor", func() bool {
		_, ok := tt.AccessNamed(locales.ActionPostComment())
		return ok
	})
	tt.Advance(time.Second)
	if err := tt.Focus(locales.CommentInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("Top-level comment")
	if err := tt.Click(locales.ActionPostComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "top-level comment posted", func() bool {
		return len(session.postCommentSnapshot()) == 1
	})
	waitFor(t, tt, "top-level comment shown immediately", func() bool {
		return tt.HasText("Top-level comment")
	})
	waitFor(t, tt, "story refreshed after the new comment synced", func() bool {
		return tt.HasText(locales.StoryRefreshed())
	})
}

func TestDescribeCommentPostError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{name: "signed out", err: fmt.Errorf("post: %w", hnweb.ErrSignedOut), want: locales.ActionSignInRequired()},
		{name: "rate limited", err: hnweb.ErrRateLimited, want: locales.ActionRateLimited()},
		{name: "rejected", err: hnweb.ErrCommentNotPosted, want: locales.CommentPostRejected()},
		{name: "unavailable", err: hnweb.ErrCommentUnavailable, want: locales.CommentUnavailable()},
		{name: "http", err: &hnweb.HTTPError{Status: 503}, want: locales.FeedErrHTTP(503)},
		{name: "timeout", err: context.DeadlineExceeded, want: locales.FeedErrTimeout()},
		{name: "canceled", err: context.Canceled, want: locales.FeedErrCanceled()},
		{name: "network", err: errors.New("offline"), want: locales.CommentPostFailed()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := describeCommentPostError(tc.err); got != tc.want {
				t.Errorf("describeCommentPostError(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func newStoryPageTester(t *testing.T, d *storyDetail, height float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() {
		d.app.storyPageWithTopBar(
			func() string { return locales.StoryWindowDiscussion() },
			func() { storyTopBarActions(d) },
			func() { d.app.storyView(d) },
		)
	}, 390, height)
	t.Cleanup(func() {
		if d.store != nil {
			d.store.Close()
		}
		if d.cancel != nil {
			d.cancel()
		}
	})
	return tt
}

func TestClosedStoryHidesCommentControls(t *testing.T) {
	a, _, story, parent := composerFixture(t)
	session := accountSessionOf(t, a)
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
			if itemID != story.ID {
				t.Errorf("action state asked for item %d, want %d", itemID, story.ID)
			}
			return map[int]hnweb.ItemActions{
				story.ID:  {ReplyKnown: true},
				parent.ID: {ReplyKnown: true},
			}, nil
		},
		func(_ context.Context, _ []*http.Cookie, _, _ string) (map[int]hnweb.ItemActions, error) {
			t.Error("unexpected action on a closed story")
			return nil, nil
		},
	)

	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryPageTester(t, d, 900)
	waitFor(t, tt, "closed story and comment", func() bool {
		return d.actions.loaded.Peek() && tt.HasText("Parent comment.")
	})
	waitFor(t, tt, "comment action row", func() bool {
		_, ok := tt.AccessNamed(locales.ActionFavoriteComment("bob"))
		return ok
	})
	if _, ok := tt.AccessNamed(locales.ActionAddComment()); ok {
		t.Error("add comment shown for a story Hacker News closed to comments")
	}
	if _, ok := tt.AccessNamed(locales.ActionReplyTo("bob")); ok {
		t.Error("reply shown for a comment Hacker News offers no reply to")
	}
}
