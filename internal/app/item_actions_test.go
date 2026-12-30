package app

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const (
	storyVoteUpLink   = "/vote?id=500&how=up&goto=item%3Fid%3D500"
	storyVoteUnLink   = "/vote?id=500&how=un&auth=unvote"
	storyFavLink      = "/fave?id=500"
	storyUnfavLink    = "/fave?id=500&how=un&auth=unfav"
	commentVoteUpLink = "/vote?id=501&how=up&goto=item%3Fid%3D500%23501"
	commentVoteUnLink = "/vote?id=501&how=un&auth=cunvote"
	commentFavLink    = "/fave?id=501&auth=cfav"
	commentUnfavLink  = "/fave?id=501&how=un&auth=cunfav"
)

func actionsFixture(t *testing.T) (*App, *fakeAccountSession, hn.Item, hn.Item) {
	t.Helper()
	story := hn.Item{
		ID:          500,
		Type:        "story",
		By:          "pg",
		Time:        testNow.Add(-5 * time.Hour).Unix(),
		Title:       "A story with actions",
		URL:         "https://example.com/actions",
		Score:       10,
		Descendants: 1,
		Kids:        []int{501},
	}
	comment := hn.Item{
		ID:     501,
		Type:   "comment",
		Parent: 500,
		By:     "bob",
		Time:   testNow.Add(-3 * time.Hour).Unix(),
		Text:   "<p>Action comment.</p>",
	}
	api := newFakeAPI()
	api.addItems(story, comment)
	api.addFeed(hn.FeedTop, story.ID)
	a := newTestApp(api)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
		a.account.Close()
	})
	return a, accountSessionOf(t, a), story, comment
}

func openActionsStory(t *testing.T, a *App, story hn.Item) *ui.Tester {
	t.Helper()
	tt := newShellTester(t, a, 900)
	waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()
	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "story with comment", func() bool { return tt.HasText("Action comment.") })
	return tt
}

func waitAccessNamed(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	waitFor(t, tt, "accessible button "+name, func() bool {
		_, ok := tt.AccessNamed(name)
		return ok
	})
}

func TestStoryVoteAndFavoriteToggle(t *testing.T) {
	a, session, story, _ := actionsFixture(t)
	api := a.api.(*fakeAPI)
	session.signIn("alice")
	var mu sync.Mutex
	score := story.Score
	current := map[int]hnweb.ItemActions{
		500: {
			VoteUn:        storyVoteUnLink,
			Unfavorite:    storyUnfavLink,
			FavoriteKnown: true,
		},
		501: {
			VoteUp: commentVoteUpLink,
		},
	}
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
			if itemID != 500 {
				t.Errorf("prefetch asked for item %d, want the story page 500", itemID)
			}
			mu.Lock()
			defer mu.Unlock()
			return maps.Clone(current), nil
		},
		func(_ context.Context, _ []*http.Cookie, link, _ string) (map[int]hnweb.ItemActions, error) {
			mu.Lock()
			defer mu.Unlock()
			state := current[500]
			switch link {
			case storyVoteUnLink:
				state.VoteUn, state.VoteUp = "", storyVoteUpLink
				score--
			case storyVoteUpLink:
				state.VoteUp, state.VoteUn = "", storyVoteUnLink
				score++
			case storyUnfavLink:
				state.Unfavorite, state.Favorite = "", storyFavLink
			case storyFavLink:
				state.Favorite, state.Unfavorite = "", storyUnfavLink
			default:
				t.Errorf("unexpected action link %q", link)
			}
			current[500] = state
			updatedStory := story
			updatedStory.Score = score
			api.addItems(updatedStory)
			return map[int]hnweb.ItemActions{500: state}, nil
		},
	)
	tt := openActionsStory(t, a, story)
	// The initial page says the story is voted and favorited, so the
	// prefetched labels flip to unvote/unfavorite once it arrives.
	waitAccessNamed(t, tt, locales.ActionUnvoteStory())
	waitAccessNamed(t, tt, locales.ActionUnfavoriteStory())
	if _, ok := tt.AccessNamed(locales.ActionUpvoteStory()); ok {
		t.Errorf("story still offers upvote after the page said it is voted: %v", tt.AccessAll())
	}

	if err := tt.Click(locales.ActionUnvoteStory()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionUpvoteStory())
	waitFor(t, tt, "story score after unvoting", func() bool {
		return tt.HasText(locales.FeedPoints(story.Score - 1))
	})
	if err := tt.Click(locales.ActionUpvoteStory()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionUnvoteStory())
	waitFor(t, tt, "story score after upvoting", func() bool {
		return tt.HasText(locales.FeedPoints(story.Score))
	})
	if err := tt.Click(locales.ActionUnfavoriteStory()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionFavoriteStory())
	if err := tt.Click(locales.ActionFavoriteStory()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionUnfavoriteStory())

	stateCalls, performCalls := session.actionStateCallsSnapshot()
	if len(stateCalls) == 0 || stateCalls[0] != 500 {
		t.Errorf("action state calls = %v, want the story page", stateCalls)
	}
	if len(performCalls) != 4 {
		t.Fatalf("perform calls = %+v, want four toggles", performCalls)
	}
	if performCalls[0].Cookies == 0 {
		t.Errorf("perform call sent no cookies: %+v", performCalls[0])
	}
	if performCalls[0].Referer != hnweb.DefaultBaseURL+"/item?id=500" {
		t.Errorf("Referer = %q, want the story page", performCalls[0].Referer)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestCommentVoteAndLazyFavorite(t *testing.T) {
	a, session, story, _ := actionsFixture(t)
	session.signIn("alice")
	var mu sync.Mutex
	current := map[int]hnweb.ItemActions{
		500: {
			VoteUp:        storyVoteUpLink,
			Favorite:      storyFavLink,
			FavoriteKnown: true,
		},
		501: {
			VoteUp: commentVoteUpLink,
			// Hacker News shows a comment's favorite link on the comment's
			// own page, so the story page knows nothing about it.
			FavoriteKnown: false,
		},
	}
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
			mu.Lock()
			defer mu.Unlock()
			switch itemID {
			case 500:
				return maps.Clone(current), nil
			case 501:
				state := current[501]
				state.FavoriteKnown = true
				state.Favorite = commentFavLink
				current[501] = state
				return map[int]hnweb.ItemActions{501: state}, nil
			default:
				t.Errorf("action state asked for item %d", itemID)
				return nil, nil
			}
		},
		func(_ context.Context, _ []*http.Cookie, link, _ string) (map[int]hnweb.ItemActions, error) {
			mu.Lock()
			defer mu.Unlock()
			state := current[501]
			switch link {
			case commentVoteUpLink:
				state.VoteUp, state.VoteUn = "", commentVoteUnLink
			case commentFavLink:
				state.Favorite, state.Unfavorite = "", commentUnfavLink
			default:
				t.Errorf("unexpected comment action link %q", link)
			}
			current[501] = state
			return map[int]hnweb.ItemActions{501: state}, nil
		},
	)
	tt := openActionsStory(t, a, story)
	// Wait for the prefetch so the comment vote label exists before the
	// first click.
	waitAccessNamed(t, tt, locales.ActionUpvoteComment("bob"))
	waitAccessNamed(t, tt, locales.ActionFavoriteComment("bob"))
	if err := tt.Click(locales.ActionUpvoteComment("bob")); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionUnvoteComment("bob"))

	if err := tt.Click(locales.ActionFavoriteComment("bob")); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.ActionUnfavoriteComment("bob"))
	stateCalls, performCalls := session.actionStateCallsSnapshot()
	if len(stateCalls) < 2 || stateCalls[0] != 500 || stateCalls[1] != 501 {
		t.Errorf("action state calls = %v, want page 500 then comment 501", stateCalls)
	}
	if len(performCalls) != 2 {
		t.Fatalf("perform calls = %+v, want vote and favorite", performCalls)
	}
	if performCalls[1].Link != commentFavLink {
		t.Errorf("favorite link = %q, want the comment page's own link", performCalls[1].Link)
	}
}

func TestStoryActionsHiddenWhenSignedOut(t *testing.T) {
	a, session, story, _ := actionsFixture(t)
	tt := openActionsStory(t, a, story)
	for _, name := range []string{
		locales.ActionUpvoteStory(),
		locales.ActionUnvoteStory(),
		locales.ActionFavoriteStory(),
		locales.ActionUnfavoriteStory(),
		locales.ActionUpvoteComment("bob"),
		locales.ActionFavoriteComment("bob"),
	} {
		if _, ok := tt.AccessNamed(name); ok {
			t.Errorf("signed-out story shows action %q", name)
		}
	}
	if stateCalls, _ := session.actionStateCallsSnapshot(); len(stateCalls) != 0 {
		t.Errorf("signed-out story asked for action state: %v", stateCalls)
	}
}

func TestStoryActionFailureShowsToastAndKeepsState(t *testing.T) {
	a, session, story, _ := actionsFixture(t)
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return map[int]hnweb.ItemActions{
				500: {VoteUp: storyVoteUpLink},
			}, nil
		},
		func(_ context.Context, _ []*http.Cookie, _, _ string) (map[int]hnweb.ItemActions, error) {
			return nil, errors.New("offline")
		},
	)
	tt := openActionsStory(t, a, story)
	waitAccessNamed(t, tt, locales.ActionUpvoteStory())
	if err := tt.Click(locales.ActionUpvoteStory()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "upvote failure toast", func() bool {
		return tt.HasText(locales.ActionUpvoteFailed())
	})
	if _, ok := tt.AccessNamed(locales.ActionUpvoteStory()); !ok {
		t.Errorf("failed upvote lost the upvote action: %v", tt.AccessAll())
	}
	if info, ok := tt.AccessNamed(locales.ActionUpvoteStory()); !ok || info.Disabled {
		t.Errorf("failed upvote left the button disabled: %+v, found %v", info, ok)
	}
}

func TestAccountUpvotedListRemovesVote(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if req.Kind != hnweb.ActivityUpvoted {
			t.Errorf("request = %+v, want upvoted submissions", req)
		}
		if req.Comments {
			// The page starts both lists so a swipe shows comments at once.
			return hnweb.ActivityPage{}, nil
		}
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
	})
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
			if itemID != story.ID {
				t.Errorf("action state asked for item %d, want %d", itemID, story.ID)
			}
			return map[int]hnweb.ItemActions{
				story.ID: {VoteUn: "/vote?id=100&how=un&auth=unvote"},
			}, nil
		},
		func(_ context.Context, _ []*http.Cookie, link, _ string) (map[int]hnweb.ItemActions, error) {
			if link != "/vote?id=100&how=un&auth=unvote" {
				t.Errorf("perform link = %q", link)
			}
			return map[int]hnweb.ItemActions{
				story.ID: {VoteUp: "/vote?id=100&how=up"},
			}, nil
		},
	)
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountUpvoted()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "upvoted story", func() bool { return tt.HasText(story.Title) })
	waitAccessNamed(t, tt, locales.ActionUnvoteStory())
	if err := tt.Click(locales.ActionUnvoteStory()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "empty upvoted list", func() bool {
		return tt.HasText(locales.ActivityEmptyUpvoted())
	})
	stateCalls, performCalls := session.actionStateCallsSnapshot()
	if len(stateCalls) != 1 || stateCalls[0] != story.ID {
		t.Errorf("action state calls = %v, want %d", stateCalls, story.ID)
	}
	if len(performCalls) != 1 {
		t.Fatalf("perform calls = %+v, want one unvote", performCalls)
	}
}

func TestAccountUpvotedOldVoteCannotBeRemoved(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, _ hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
	})
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
			if itemID != story.ID {
				t.Errorf("action state asked for item %d, want %d", itemID, story.ID)
			}
			// The list still has the item, but the item page no longer
			// offers an unvote link because the vote is older than an hour.
			return map[int]hnweb.ItemActions{
				story.ID: {VoteUp: storyVoteUpLink},
			}, nil
		},
		func(_ context.Context, _ []*http.Cookie, link, _ string) (map[int]hnweb.ItemActions, error) {
			t.Errorf("PerformAction called with %q, want no action for an old vote", link)
			return nil, nil
		},
	)
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountUpvoted()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "upvoted story", func() bool { return tt.HasText(story.Title) })
	waitAccessNamed(t, tt, locales.ActionUnvoteStory())
	if err := tt.Click(locales.ActionUnvoteStory()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "old-vote message", func() bool { return tt.HasText(locales.ActionUnvoteTooOld()) })
	if !tt.HasText(story.Title) {
		t.Errorf("the old vote's row disappeared instead of staying with a message: %v", tt.Texts())
	}
	if _, performCalls := session.actionStateCallsSnapshot(); len(performCalls) != 0 {
		t.Errorf("perform calls = %+v, want none", performCalls)
	}
}

func TestAccountFavoritesCommentRemovesFavorite(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	item := hnweb.ActivityItem{
		ID:         2,
		Comment:    true,
		By:         "alice",
		Text:       "<p>Root two text.</p>",
		StoryID:    story.ID,
		StoryTitle: story.Title,
	}
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if req.Kind != hnweb.ActivityFavorites {
			t.Errorf("request = %+v, want favorites", req)
		}
		if req.Comments {
			return hnweb.ActivityPage{Items: []hnweb.ActivityItem{item}}, nil
		}
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
	})
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
			if itemID != item.ID {
				t.Errorf("action state asked for item %d, want %d", itemID, item.ID)
			}
			return map[int]hnweb.ItemActions{
				item.ID: {FavoriteKnown: true, Unfavorite: "/fave?id=2&how=un&auth=x"},
			}, nil
		},
		func(_ context.Context, _ []*http.Cookie, link, _ string) (map[int]hnweb.ItemActions, error) {
			if link != "/fave?id=2&how=un&auth=x" {
				t.Errorf("perform link = %q", link)
			}
			return map[int]hnweb.ItemActions{
				item.ID: {FavoriteKnown: true, Favorite: "/fave?id=2"},
			}, nil
		},
	)
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountFavorites()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "favorites list", func() bool { return tt.HasText(story.Title) })
	if err := tt.Click(locales.AccountComments()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "favorite comment", func() bool { return tt.HasText("Root two text.") })
	waitAccessNamed(t, tt, locales.ActionUnfavoriteComment("alice"))
	if err := tt.Click(locales.ActionUnfavoriteComment("alice")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "empty favorite comments", func() bool {
		return tt.HasText(locales.ActivityEmptyFavorites())
	})
}

func TestStoryVoteNotAppliedShowsSpecificToast(t *testing.T) {
	a, session, story, _ := actionsFixture(t)
	session.signIn("alice")
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, _ int) (map[int]hnweb.ItemActions, error) {
			return map[int]hnweb.ItemActions{
				500: {VoteUp: storyVoteUpLink},
			}, nil
		},
		func(_ context.Context, _ []*http.Cookie, _, _ string) (map[int]hnweb.ItemActions, error) {
			// HN accepted the request (/ok) but the item page kept the
			// previous vote state.
			return nil, nil
		},
	)
	tt := openActionsStory(t, a, story)
	waitAccessNamed(t, tt, locales.ActionUpvoteStory())
	if err := tt.Click(locales.ActionUpvoteStory()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "vote not applied toast", func() bool {
		return tt.HasText(locales.ActionVoteNotApplied())
	})
	if _, ok := tt.AccessNamed(locales.ActionUpvoteStory()); !ok {
		t.Errorf("the vote control changed after an unapplied vote: %v", tt.AccessAll())
	}
}

func TestItemActionsMergeKeepsReplyAvailability(t *testing.T) {
	m := newItemActionsModel(newFakeAccountSession(), 100)
	m.merge(map[int]hnweb.ItemActions{
		201: {
			Reply:      true,
			ReplyKnown: true,
			Edit:       "/edit?id=201",
			Delete:     "/delete-confirm?id=201&goto=item%3Fid%3D100",
			VoteUp:     storyVoteUpLink,
		},
		202: {ReplyKnown: true},
	}, true)
	m.merge(map[int]hnweb.ItemActions{
		201: {FavoriteKnown: true, Favorite: "/fave?id=201"},
		203: {FavoriteKnown: true, Favorite: "/fave?id=203"},
	}, false)
	states := m.states.Peek()
	if got := states[201]; !got.Reply || !got.ReplyKnown || got.Favorite != "/fave?id=201" ||
		got.Edit != "/edit?id=201" || got.Delete != "/delete-confirm?id=201&goto=item%3Fid%3D100" {
		t.Errorf("comment 201 after lazy merge = %+v, want the reply and manage state kept and favorite added", got)
	}
	if got := states[203]; got.ReplyKnown || got.Reply || got.Favorite != "/fave?id=203" {
		t.Errorf("comment 203 after lazy merge = %+v, want no reply claim", got)
	}
	if got := states[202]; !got.ReplyKnown || got.Reply {
		t.Errorf("comment 202 = %+v, want replies closed", got)
	}
	if got := states[202]; got.Edit != "" || got.Delete != "" {
		t.Errorf("comment 202 manage links = edit %q delete %q, want none", got.Edit, got.Delete)
	}
}
