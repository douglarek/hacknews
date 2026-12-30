package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const (
	manageStoryID   = 600
	manageCommentID = 601
)

func commentManageFixture(t *testing.T, author string) (*App, *fakeAPI, *fakeAccountSession, hn.Item, hn.Item) {
	t.Helper()
	story := hn.Item{
		ID:          manageStoryID,
		Type:        "story",
		By:          "pg",
		Time:        testNow.Add(-time.Hour).Unix(),
		Title:       "A story with a comment to manage",
		URL:         "https://example.com/manage",
		Score:       10,
		Descendants: 1,
		Kids:        []int{manageCommentID},
	}
	comment := hn.Item{
		ID:     manageCommentID,
		Type:   "comment",
		Parent: story.ID,
		By:     author,
		Time:   testNow.Add(-5 * time.Minute).Unix(),
		Text:   "<p>Original comment.</p>",
	}
	api := newFakeAPI()
	api.addItems(story, comment)
	a := newTestApp(api)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
		a.account.Close()
	})
	return a, api, accountSessionOf(t, a), story, comment
}

func manageActionStates(storyID, commentID int, links bool) map[int]hnweb.ItemActions {
	comment := hnweb.ItemActions{
		ReplyKnown:    true,
		Reply:         true,
		FavoriteKnown: true,
		Favorite:      fmt.Sprintf("/fave?id=%d", commentID),
	}
	if links {
		comment.Edit = fmt.Sprintf("/edit?id=%d", commentID)
		comment.Delete = fmt.Sprintf("/delete-confirm?id=%d&goto=item%%3Fid%%3D%d", commentID, storyID)
	}
	return map[int]hnweb.ItemActions{
		storyID:   {ReplyKnown: true},
		commentID: comment,
	}
}

func TestCommentManageButtonsFollowHNLinksAndOwnership(t *testing.T) {
	for _, tc := range []struct {
		name     string
		author   string
		links    bool
		signedIn bool
		want     bool
	}{
		{name: "own recent comment", author: "alice", links: true, signedIn: true, want: true},
		{name: "own old comment", author: "alice", links: false, signedIn: true},
		{name: "another reader's comment", author: "bob", links: true, signedIn: true},
		{name: "signed out", author: "alice", links: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, session, story, comment := commentManageFixture(t, tc.author)
			if tc.signedIn {
				session.signIn("alice")
			}
			session.serveActions(
				func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
					if itemID != story.ID {
						t.Errorf("action state asked for item %d, want %d", itemID, story.ID)
					}
					return manageActionStates(story.ID, comment.ID, tc.links), nil
				},
				func(context.Context, []*http.Cookie, string, string) (map[int]hnweb.ItemActions, error) {
					t.Error("unexpected action")
					return nil, nil
				},
			)
			d := newStoryDetailForTest(a, story, 0)
			tt := newStoryTester(t, d, 900)
			waitFor(t, tt, "own comment loaded", func() bool {
				if d.store == nil {
					return false
				}
				n, ok := d.store.nodes[comment.ID]
				return ok && n.status.Peek() == commentReady && tt.HasText("Original comment.")
			})
			if tc.signedIn {
				waitFor(t, tt, "signed-in actions loaded", func() bool {
					return d.actions.loaded.Peek()
				})
			} else {
				waitFor(t, tt, "account checked", func() bool {
					return a.account.state.Peek().kind == accountSignedOut
				})
			}
			tt.Frame()
			_, edit := tt.AccessNamed(locales.ActionEditComment())
			_, del := tt.AccessNamed(locales.ActionDeleteComment())
			if edit != tc.want || del != tc.want {
				t.Errorf("manage buttons shown = edit %v delete %v, want %v", edit, del, tc.want)
			}
			if u := tt.Untracked(); len(u) > 0 {
				t.Errorf("signals read outside bindings: %v", u)
			}
		})
	}
}

func TestEditOwnCommentLoadsOriginalAndSaves(t *testing.T) {
	a, api, session, story, comment := commentManageFixture(t, "alice")
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return manageActionStates(story.ID, comment.ID, true), nil
		},
		func(context.Context, []*http.Cookie, string, string) (map[int]hnweb.ItemActions, error) {
			t.Error("unexpected action")
			return nil, nil
		},
	)
	session.serveCommentEditText(func(_ context.Context, cookies []*http.Cookie, commentID int) (string, error) {
		if commentID != comment.ID {
			t.Errorf("CommentEditText asked for comment %d, want %d", commentID, comment.ID)
		}
		if len(cookies) == 0 {
			t.Error("CommentEditText got no session cookies")
		}
		return "Original comment.", nil
	})
	session.serveEditComment(func(_ context.Context, cookies []*http.Cookie, commentID int, text string) error {
		if commentID != comment.ID || text != "Edited comment." {
			t.Errorf("EditComment(%d, %q), want comment %d edited", commentID, text, comment.ID)
		}
		if len(cookies) == 0 {
			t.Error("EditComment got no session cookies")
		}
		updated := comment
		updated.Text = "<p>Edited <i>comment.</i></p>"
		api.addItems(updated)
		return nil
	})

	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "own comment and its actions", func() bool {
		return d.actions.loaded.Peek() && tt.HasText("Original comment.")
	})
	waitAccessNamed(t, tt, locales.ActionEditComment())
	if err := tt.Click(locales.ActionEditComment()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionSaveComment())
	tt.Advance(time.Second)
	waitFor(t, tt, "original text loaded", func() bool {
		return d.composer.open.Peek() && !d.composer.editLoading.Peek() &&
			d.composer.draft.Peek() == "Original comment."
	})
	if err := tt.Focus(locales.CommentInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Edited comment.")
	if got := d.composer.draft.Peek(); got != "Edited comment." {
		t.Fatalf("draft after replacing the original = %q", got)
	}
	if err := tt.Click(locales.ActionSaveComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "edit saved and discussion refreshed", func() bool {
		_, editCalls, _ := session.commentManageSnapshot()
		if d.store == nil {
			return false
		}
		n, ok := d.store.nodes[comment.ID]
		_, pending := d.pendingEdits[comment.ID]
		return len(editCalls) == 1 && !d.composer.open.Peek() && ok && !pending &&
			n.item.Text == "<p>Edited <i>comment.</i></p>"
	})
	if _, pending := d.pendingEdits[comment.ID]; pending {
		t.Error("edit preview still pending after the read API returned the edit")
	}
	if got := api.freshItemCallCount(comment.ID); got == 0 {
		t.Error("editing did not read the comment freshly")
	}
	textCalls, editCalls, _ := session.commentManageSnapshot()
	if len(textCalls) != 1 || textCalls[0] != comment.ID {
		t.Errorf("CommentEditText calls = %v, want one for %d", textCalls, comment.ID)
	}
	if len(editCalls) != 1 || editCalls[0].CommentID != comment.ID ||
		editCalls[0].Text != "Edited comment." || editCalls[0].Cookies == 0 {
		t.Errorf("EditComment calls = %+v", editCalls)
	}
	if _, ok := d.composer.drafts[commentDraftKey{parent: comment.ID, edit: true}]; ok {
		t.Error("edit draft remains after a successful save")
	}
	if got := d.composer.draft.Peek(); got != "" {
		t.Errorf("draft signal = %q, want it cleared", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestEditOwnCommentFailureKeepsDraft(t *testing.T) {
	a, api, session, story, comment := commentManageFixture(t, "alice")
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return manageActionStates(story.ID, comment.ID, true), nil
		},
		func(context.Context, []*http.Cookie, string, string) (map[int]hnweb.ItemActions, error) {
			t.Error("unexpected action")
			return nil, nil
		},
	)
	session.serveCommentEditText(func(context.Context, []*http.Cookie, int) (string, error) {
		return "Original comment.", nil
	})
	session.serveEditComment(func(context.Context, []*http.Cookie, int, string) error {
		return errors.New("offline")
	})

	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "own comment and its actions", func() bool {
		return d.actions.loaded.Peek() && tt.HasText("Original comment.")
	})
	waitAccessNamed(t, tt, locales.ActionEditComment())
	if err := tt.Click(locales.ActionEditComment()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionSaveComment())
	tt.Advance(time.Second)
	waitFor(t, tt, "original text loaded", func() bool {
		return d.composer.open.Peek() && !d.composer.editLoading.Peek()
	})
	if err := tt.Focus(locales.CommentInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Keep this edit")
	if err := tt.Click(locales.ActionSaveComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "edit failure", func() bool {
		return tt.HasText(locales.CommentEditFailed())
	})
	if !d.composer.open.Peek() {
		t.Error("the editor closed after a failed edit")
	}
	if got := d.composer.draft.Peek(); got != "Keep this edit" {
		t.Errorf("draft after failure = %q, want the typed text", got)
	}
	if got := api.freshItemCallCount(story.ID); got != 0 {
		t.Errorf("failed edit refreshed the story %d times", got)
	}

	if err := tt.Click(locales.ActionCancel()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "edit draft saved when the editor closes", func() bool {
		_, saved := d.composer.drafts[commentDraftKey{parent: comment.ID, edit: true}]
		return !d.composer.open.Peek() && saved
	})
	tt.Advance(time.Second)
	if err := tt.Click(locales.ActionEditComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "editor reopened with the saved edit", func() bool {
		_, ok := tt.AccessNamed(locales.ActionSaveComment())
		return ok && d.composer.open.Peek() && !d.composer.editLoading.Peek()
	})
	if got := d.composer.draft.Peek(); got != "Keep this edit" {
		t.Errorf("reopened edit draft = %q, want the saved text", got)
	}
	textCalls, editCalls, _ := session.commentManageSnapshot()
	if len(textCalls) != 1 {
		t.Errorf("CommentEditText calls = %v, want the saved draft used without refetching", textCalls)
	}
	if len(editCalls) != 1 {
		t.Errorf("EditComment calls = %+v, want one", editCalls)
	}
}

func TestEditCompensationKeepsPreviewUntilReadAPICatchesUp(t *testing.T) {
	a, api, session, story, comment := commentManageFixture(t, "alice")
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return manageActionStates(story.ID, comment.ID, true), nil
		},
		func(context.Context, []*http.Cookie, string, string) (map[int]hnweb.ItemActions, error) {
			t.Error("unexpected action")
			return nil, nil
		},
	)
	session.serveCommentEditText(func(context.Context, []*http.Cookie, int) (string, error) {
		return "Original comment.", nil
	})
	session.serveEditComment(func(_ context.Context, _ []*http.Cookie, commentID int, text string) error {
		if commentID != comment.ID || text != "Edited comment." {
			t.Errorf("EditComment(%d, %q)", commentID, text)
		}
		// The write succeeded, but the read API still returns the old text.
		return nil
	})

	d := newStoryDetailForTest(a, story, 0)
	d.freshRetryDelays = []time.Duration{20 * time.Millisecond}
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "own comment and its actions", func() bool {
		return d.actions.loaded.Peek() && tt.HasText("Original comment.")
	})
	waitAccessNamed(t, tt, locales.ActionEditComment())
	if err := tt.Click(locales.ActionEditComment()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionSaveComment())
	tt.Advance(time.Second)
	waitFor(t, tt, "original text loaded", func() bool {
		return d.composer.open.Peek() && !d.composer.editLoading.Peek()
	})
	if err := tt.Focus(locales.CommentInputLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Edited comment.")
	if err := tt.Click(locales.ActionSaveComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "edit saved with a local preview", func() bool {
		_, editCalls, _ := session.commentManageSnapshot()
		_, pending := d.pendingEdits[comment.ID]
		return len(editCalls) == 1 && !d.composer.open.Peek() && pending &&
			tt.HasText("Edited comment.")
	})
	if tt.HasText("Original comment.") {
		t.Errorf("the stale comment text stayed after saving the edit: %v", tt.Texts())
	}

	d.refresh()
	waitFor(t, tt, "manual refresh while the read API is stale", func() bool {
		return api.freshItemCallCount(story.ID) > 0 && !d.refreshing.Peek()
	})
	tt.Frame()
	if !tt.HasText("Edited comment.") || tt.HasText("Original comment.") {
		t.Errorf("a stale manual refresh replaced the local edit: %v", tt.Texts())
	}
	n := d.store.nodes[comment.ID]
	if n == nil || n.item.Text != "<p>Edited comment.</p>" {
		t.Fatalf("local preview after stale refresh = %+v, want the preview HTML", n)
	}
	if _, pending := d.pendingEdits[comment.ID]; !pending {
		t.Error("preview stopped waiting before the read API returned the edit")
	}

	edited := comment
	edited.Text = "<p>Edited <i>comment.</i></p>"
	api.addItems(edited)
	waitFor(t, tt, "read API catches up with the edit", func() bool {
		n := d.store.nodes[comment.ID]
		_, pending := d.pendingEdits[comment.ID]
		return n != nil && !pending && n.item.Text == edited.Text
	})
	if !tt.HasText("Edited comment.") {
		t.Errorf("edited comment missing after the read API caught up: %v", tt.Texts())
	}
}

func TestOpenEditLoadFailureClosesEditor(t *testing.T) {
	a, _, session, story, comment := commentManageFixture(t, "alice")
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return manageActionStates(story.ID, comment.ID, true), nil
		},
		func(context.Context, []*http.Cookie, string, string) (map[int]hnweb.ItemActions, error) {
			t.Error("unexpected action")
			return nil, nil
		},
	)
	session.serveCommentEditText(func(context.Context, []*http.Cookie, int) (string, error) {
		return "", hnweb.ErrCommentEditUnavailable
	})

	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "own comment and its actions", func() bool {
		return d.actions.loaded.Peek() && tt.HasText("Original comment.")
	})
	waitAccessNamed(t, tt, locales.ActionEditComment())
	if err := tt.Click(locales.ActionEditComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "edit load failure toast", func() bool {
		return tt.HasText(locales.CommentEditUnavailable())
	})
	if d.composer.open.Peek() {
		t.Error("the editor stayed open after the original text failed to load")
	}
	textCalls, editCalls, _ := session.commentManageSnapshot()
	if len(textCalls) != 1 || len(editCalls) != 0 {
		t.Errorf("CommentEditText calls = %v, EditComment calls = %+v", textCalls, editCalls)
	}
}

func TestDeleteOwnCommentConfirmsAndToasts(t *testing.T) {
	a, api, session, story, comment := commentManageFixture(t, "alice")
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return manageActionStates(story.ID, comment.ID, true), nil
		},
		func(context.Context, []*http.Cookie, string, string) (map[int]hnweb.ItemActions, error) {
			t.Error("unexpected action")
			return nil, nil
		},
	)
	session.serveDeleteComment(func(_ context.Context, cookies []*http.Cookie, commentID, storyID int) error {
		if commentID != comment.ID || storyID != story.ID {
			t.Errorf("DeleteComment(%d, %d), want comment %d on story %d", commentID, storyID, comment.ID, story.ID)
		}
		if len(cookies) == 0 {
			t.Error("DeleteComment got no session cookies")
		}
		deleted := comment
		deleted.Deleted = true
		deleted.Text = ""
		api.addItems(deleted)
		return nil
	})

	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "own comment and its actions", func() bool {
		return d.actions.loaded.Peek() && tt.HasText("Original comment.")
	})
	waitAccessNamed(t, tt, locales.ActionDeleteComment())
	if err := tt.Click(locales.ActionDeleteComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "delete confirmation sheet", func() bool {
		return d.deleter.open.Peek() && tt.HasText(locales.CommentDeleteTitle())
	})
	waitAccessNamed(t, tt, locales.ActionDelete())
	tt.Advance(time.Second)
	if err := tt.Click(locales.ActionDelete()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "delete notice", func() bool {
		return tt.HasText(locales.CommentDeletedNotice())
	})
	waitFor(t, tt, "deleted comment refreshed quietly", func() bool {
		if d.store == nil {
			return false
		}
		n, ok := d.store.nodes[comment.ID]
		_, _, deleteCalls := session.commentManageSnapshot()
		return len(deleteCalls) == 1 && ok &&
			n.status.Peek() == commentReady && n.item.Deleted && !d.refreshing.Peek()
	})
	tt.Frame()
	if tt.HasText(locales.StoryRefreshed()) || tt.HasText(locales.StoryRefreshedNew(1)) {
		t.Errorf("a delete refresh toast competed with the delete notice: %v", tt.Texts())
	}
	if tt.HasText(locales.CommentDeleted()) {
		t.Errorf("a deleted comment with no replies left a placeholder: %v", tt.Texts())
	}
	for _, row := range d.store.rows.Peek() {
		if row.ID == comment.ID {
			t.Errorf("deleted leaf comment %d still has a thread row", comment.ID)
		}
	}
	if _, ok := tt.AccessNamed(locales.ActionDeleteComment()); ok {
		t.Error("deleted comment still offers deletion")
	}
	if d.deleter.open.Peek() || d.deleter.busy.Peek() {
		t.Error("the delete confirmation or request stayed active after success")
	}
	_, editCalls, deleteCalls := session.commentManageSnapshot()
	if len(editCalls) != 0 {
		t.Errorf("EditComment calls = %+v, want none", editCalls)
	}
	if len(deleteCalls) != 1 || deleteCalls[0].CommentID != comment.ID ||
		deleteCalls[0].StoryID != story.ID || deleteCalls[0].Cookies == 0 {
		t.Errorf("DeleteComment calls = %+v", deleteCalls)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestDeleteOwnCommentFailureShowsToast(t *testing.T) {
	a, api, session, story, comment := commentManageFixture(t, "alice")
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return manageActionStates(story.ID, comment.ID, true), nil
		},
		func(context.Context, []*http.Cookie, string, string) (map[int]hnweb.ItemActions, error) {
			t.Error("unexpected action")
			return nil, nil
		},
	)
	session.serveDeleteComment(func(context.Context, []*http.Cookie, int, int) error {
		return hnweb.ErrCommentDeleteUnavailable
	})

	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "own comment and its actions", func() bool {
		return d.actions.loaded.Peek() && tt.HasText("Original comment.")
	})
	waitAccessNamed(t, tt, locales.ActionDeleteComment())
	if err := tt.Click(locales.ActionDeleteComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "delete confirmation sheet", func() bool {
		return d.deleter.open.Peek() && tt.HasText(locales.CommentDeleteTitle())
	})
	tt.Advance(time.Second)
	if err := tt.Click(locales.ActionDelete()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "delete failure toast", func() bool {
		return tt.HasText(locales.CommentDeleteUnavailable())
	})
	if !tt.HasText("Original comment.") {
		t.Error("a failed delete removed the comment")
	}
	if got := api.freshItemCallCount(story.ID); got != 0 {
		t.Errorf("failed delete refreshed the story %d times", got)
	}
	if d.deleter.busy.Peek() || d.deleter.open.Peek() {
		t.Error("delete state stayed active after failure")
	}
	waitAccessNamed(t, tt, locales.ActionDeleteComment())
}

func TestDeleteIsImmediateAndSurvivesStaleRefresh(t *testing.T) {
	a, api, session, story, comment := commentManageFixture(t, "alice")
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return manageActionStates(story.ID, comment.ID, true), nil
		},
		func(context.Context, []*http.Cookie, string, string) (map[int]hnweb.ItemActions, error) {
			t.Error("unexpected action")
			return nil, nil
		},
	)
	session.serveDeleteComment(func(_ context.Context, _ []*http.Cookie, commentID, storyID int) error {
		if commentID != comment.ID || storyID != story.ID {
			t.Errorf("DeleteComment(%d, %d)", commentID, storyID)
		}
		// The write succeeded, but the read API still returns the comment.
		return nil
	})

	d := newStoryDetailForTest(a, story, 0)
	d.freshRetryDelays = []time.Duration{20 * time.Millisecond}
	tt := newStoryTester(t, d, 900)
	waitFor(t, tt, "own comment and its actions", func() bool {
		return d.actions.loaded.Peek() && tt.HasText("Original comment.")
	})
	waitAccessNamed(t, tt, locales.ActionDeleteComment())
	if err := tt.Click(locales.ActionDeleteComment()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "delete confirmation sheet", func() bool {
		return d.deleter.open.Peek() && tt.HasText(locales.CommentDeleteTitle())
	})
	waitAccessNamed(t, tt, locales.ActionDelete())
	tt.Advance(time.Second)
	if err := tt.Click(locales.ActionDelete()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "delete notice", func() bool {
		return tt.HasText(locales.CommentDeletedNotice())
	})
	waitFor(t, tt, "comment hidden immediately", func() bool {
		n := d.store.nodes[comment.ID]
		return n != nil && n.item.Deleted && !tt.HasText("Original comment.")
	})
	if !d.pendingDeletes[comment.ID] {
		t.Error("deleted comment is not waiting for read-API confirmation")
	}
	waitFor(t, tt, "deleted comment polled", func() bool {
		return api.freshItemCallCount(comment.ID) > 0
	})
	if got := api.freshItemCallCount(story.ID); got != 0 {
		t.Errorf("story refreshed %d times before the deletion reached the read API", got)
	}

	d.refresh()
	waitFor(t, tt, "manual refresh while the read API is stale", func() bool {
		return api.freshItemCallCount(story.ID) > 0 && !d.refreshing.Peek()
	})
	if tt.HasText("Original comment.") || tt.HasText(locales.CommentDeleted()) {
		t.Errorf("a stale refresh restored the deleted comment: %v", tt.Texts())
	}
	if !d.pendingDeletes[comment.ID] {
		t.Error("the deleted comment stopped waiting after a stale refresh")
	}

	freshBefore := api.freshItemCallCount(story.ID)
	deleted := comment
	deleted.Deleted = true
	deleted.Text = ""
	deleted.By = ""
	api.addItems(deleted)
	waitFor(t, tt, "deletion reaches the read API", func() bool {
		_, pending := d.pendingDeletes[comment.ID]
		return !pending && !d.refreshing.Peek()
	})
	waitFor(t, tt, "quiet story refresh after deletion", func() bool {
		return api.freshItemCallCount(story.ID) > freshBefore && !d.refreshing.Peek()
	})
	tt.Frame()
	if tt.HasText("Original comment.") || tt.HasText(locales.CommentDeleted()) {
		t.Errorf("a deleted leaf comment is still shown: %v", tt.Texts())
	}
	if n := d.store.nodes[comment.ID]; n != nil && !n.item.Deleted {
		t.Errorf("comment node after confirmation = %+v, want it deleted", n)
	}
}

func TestThreadHidesDeletedLeafButKeepsDeletedParent(t *testing.T) {
	const (
		storyID  = 700
		leafID   = 701
		parentID = 702
		replyID  = 703
		aliveID  = 704
	)
	story := hn.Item{
		ID:          storyID,
		Type:        "story",
		By:          "pg",
		Time:        testNow.Add(-time.Hour).Unix(),
		Title:       "A story with deleted comments",
		URL:         "https://example.com/deleted",
		Score:       10,
		Descendants: 4,
		Kids:        []int{leafID, parentID, aliveID},
	}
	leaf := hn.Item{
		ID:      leafID,
		Type:    "comment",
		Parent:  story.ID,
		By:      "alice",
		Time:    testNow.Add(-40 * time.Minute).Unix(),
		Deleted: true,
	}
	parent := hn.Item{
		ID:      parentID,
		Type:    "comment",
		Parent:  story.ID,
		By:      "bob",
		Time:    testNow.Add(-35 * time.Minute).Unix(),
		Deleted: true,
		Kids:    []int{replyID},
	}
	reply := hn.Item{
		ID:     replyID,
		Type:   "comment",
		Parent: parent.ID,
		By:     "carol",
		Time:   testNow.Add(-30 * time.Minute).Unix(),
		Text:   "<p>Reply under the deleted comment.</p>",
	}
	alive := hn.Item{
		ID:     aliveID,
		Type:   "comment",
		Parent: story.ID,
		By:     "dave",
		Time:   testNow.Add(-25 * time.Minute).Unix(),
		Text:   "<p>Still visible.</p>",
	}
	api := newFakeAPI()
	api.addItems(story, leaf, parent, reply, alive)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 3000)
	waitFor(t, tt, "comments loaded", func() bool {
		if d.store == nil {
			return false
		}
		for _, id := range []int{leafID, parentID, replyID, aliveID} {
			n, ok := d.store.nodes[id]
			if !ok || n.status.Peek() != commentReady {
				return false
			}
		}
		return true
	})
	tt.Frame()
	if !tt.HasText(locales.CommentDeleted()) {
		t.Errorf("deleted comment with replies lost its placeholder: %v", tt.Texts())
	}
	if !tt.HasText("Reply under the deleted comment.") || !tt.HasText("Still visible.") {
		t.Errorf("live comments are missing: %v", tt.Texts())
	}
	rows := d.store.rows.Peek()
	seen := make(map[int]bool, len(rows))
	for _, row := range rows {
		if row.Kind == threadRowComment {
			seen[row.ID] = true
		}
	}
	if seen[leafID] {
		t.Error("deleted leaf comment has a row")
	}
	for _, id := range []int{parentID, replyID, aliveID} {
		if !seen[id] {
			t.Errorf("comment %d is missing from the rows: %v", id, rows)
		}
	}
}

func TestDescribeCommentEditAndDeleteErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		fn   func(error) string
		err  error
		want string
	}{
		{name: "edit unavailable", fn: describeCommentEditError, err: hnweb.ErrCommentEditUnavailable, want: locales.CommentEditUnavailable()},
		{name: "edit rejected", fn: describeCommentEditError, err: hnweb.ErrCommentEditRejected, want: locales.CommentEditFailed()},
		{name: "delete unavailable", fn: describeCommentDeleteError, err: hnweb.ErrCommentDeleteUnavailable, want: locales.CommentDeleteUnavailable()},
		{name: "delete rejected", fn: describeCommentDeleteError, err: hnweb.ErrCommentDeleteRejected, want: locales.CommentDeleteFailed()},
		{name: "signed out", fn: describeCommentEditError, err: fmt.Errorf("edit: %w", hnweb.ErrSignedOut), want: locales.ActionSignInRequired()},
		{name: "rate limited", fn: describeCommentDeleteError, err: hnweb.ErrRateLimited, want: locales.ActionRateLimited()},
		{name: "http", fn: describeCommentEditError, err: &hnweb.HTTPError{Status: 503}, want: locales.FeedErrHTTP(503)},
		{name: "timeout", fn: describeCommentEditError, err: context.DeadlineExceeded, want: locales.FeedErrTimeout()},
		{name: "canceled", fn: describeCommentDeleteError, err: context.Canceled, want: locales.FeedErrCanceled()},
		{name: "edit network", fn: describeCommentEditError, err: errors.New("offline"), want: locales.CommentEditFailed()},
		{name: "delete network", fn: describeCommentDeleteError, err: errors.New("offline"), want: locales.CommentDeleteFailed()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.fn(tc.err); got != tc.want {
				t.Errorf("error text = %q, want %q", got, tc.want)
			}
		})
	}
}
