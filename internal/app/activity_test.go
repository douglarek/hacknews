package app

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

func activityItemOfStory(story hn.Item) hnweb.ActivityItem {
	return hnweb.ActivityItem{
		ID:          story.ID,
		Title:       story.Title,
		URL:         story.URL,
		Score:       story.Score,
		By:          story.By,
		Time:        story.Time,
		Descendants: story.Descendants,
	}
}

func TestAccountActivitySectionOpensSubmissionsAndStory(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, cookies []*http.Cookie, username string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if username != "alice" || len(cookies) == 0 {
			t.Errorf("activity request for %q with %d cookies", username, len(cookies))
		}
		if req.Kind != hnweb.ActivitySubmitted || req.Comments {
			t.Errorf("request = %+v, want submissions", req)
		}
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool {
		return a.account.state.Peek().kind == accountSignedIn && tt.HasText(locales.AccountActivityTitle())
	})
	for _, want := range []string{
		locales.AccountActivityTitle(),
		locales.AccountSubmissions(),
		locales.AccountComments(),
		locales.AccountUpvoted(),
		locales.AccountFavorites(),
	} {
		if !tt.HasText(want) {
			t.Errorf("account page is missing activity entry %q: %v", want, tt.Texts())
		}
	}

	if err := tt.Click(locales.AccountSubmissions()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "submissions list", func() bool { return tt.HasText(story.Title) })
	if !tt.HasText(locales.AccountSubmissions()) {
		t.Errorf("submissions page has no top bar title: %v", tt.Texts())
	}

	if err := tt.Click(feedStoryLabel(story)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "story opened from activity", func() bool {
		return tt.HasText(locales.StoryWindowDiscussion()) &&
			tt.HasText(story.Title) &&
			tt.HasText("Root one with")
	})
}

func TestAccountActivityCommentsOpenThread(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	text := "<p>Root two text.</p>"
	item := hnweb.ActivityItem{
		ID:         2,
		Comment:    true,
		By:         "alice",
		Time:       testNow.Add(-3 * time.Hour).Unix(),
		Text:       text,
		StoryID:    story.ID,
		StoryTitle: story.Title,
	}
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if req.Kind != hnweb.ActivityThreads || !req.Comments {
			t.Errorf("request = %+v, want own comments", req)
		}
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{item}}, nil
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountComments()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "comments list", func() bool { return tt.HasText("Root two text.") })
	if !tt.HasText(story.Title) {
		t.Errorf("comment list does not name its story: %v", tt.Texts())
	}
	if err := tt.Click(activityCommentLabel(item, story.Title)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "comment thread", func() bool {
		return tt.HasText(locales.StoryWindowThread()) && tt.HasText("Root two text.")
	})
	if err := tt.Click(locales.ActionViewFullDiscussion()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "full story from focus", func() bool {
		return tt.HasText(locales.StoryWindowDiscussion()) &&
			tt.HasText(story.Title) &&
			tt.HasText("Root one with")
	})
	if err := tt.Click(locales.ActionBack()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "focus after leaving full story", func() bool {
		return tt.HasText(locales.StoryWindowThread()) && tt.HasText("Root two text.")
	})
	if err := tt.Click(locales.ActionBack()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "comments list after leaving focus", func() bool {
		return tt.HasText(locales.AccountComments()) && tt.HasText("Root two text.")
	})
}

func TestAccountUpvotedSwitchesTabsAndLoadsMore(t *testing.T) {
	a, _, story, stories := shellFixture(t)
	second := stories[1]
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if req.Kind != hnweb.ActivityUpvoted {
			t.Errorf("request = %+v, want upvoted", req)
		}
		if req.Comments {
			return hnweb.ActivityPage{Items: []hnweb.ActivityItem{{
				ID:         2,
				Comment:    true,
				By:         "alice",
				Text:       "<p>Upvoted comment.</p>",
				StoryID:    story.ID,
				StoryTitle: story.Title,
			}}}, nil
		}
		switch req.More {
		case "":
			return hnweb.ActivityPage{
				Items: []hnweb.ActivityItem{activityItemOfStory(story)},
				More:  "/upvoted?id=alice&next=1",
			}, nil
		case "/upvoted?id=alice&next=1":
			return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(second)}}, nil
		default:
			t.Errorf("unexpected next link %q", req.More)
		}
		return hnweb.ActivityPage{}, nil
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountUpvoted()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "upvoted submissions", func() bool { return tt.HasText(story.Title) })
	if !tt.Checked(locales.AccountSubmissions()) {
		t.Errorf("submissions segment is not selected: %v", tt.Texts())
	}
	if err := tt.Click(locales.ActivityLoadMore()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "second upvoted page", func() bool { return tt.HasText(second.Title) })
	if !tt.HasText(story.Title) {
		t.Errorf("loading more dropped the first page: %v", tt.Texts())
	}

	if err := tt.Click(locales.AccountComments()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "upvoted comments", func() bool { return tt.HasText("Upvoted comment.") })
	if tt.HasText(story.Title) && !tt.HasText("Upvoted comment.") {
		t.Errorf("comments segment did not replace the submissions list: %v", tt.Texts())
	}
}

func TestAccountListsSwipeBetweenSubmissionsAndComments(t *testing.T) {
	for _, tc := range []struct {
		name  string
		kind  hnweb.ActivityKind
		entry string
	}{
		{name: "upvoted", kind: hnweb.ActivityUpvoted, entry: locales.AccountUpvoted()},
		{name: "favorites", kind: hnweb.ActivityFavorites, entry: locales.AccountFavorites()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, story, _ := shellFixture(t)
			session := accountSessionOf(t, a)
			session.signIn("alice")
			comment := hnweb.ActivityItem{
				ID:         2,
				Comment:    true,
				By:         "bob",
				Text:       "<p>Swipe comment.</p>",
				StoryID:    story.ID,
				StoryTitle: "The commented story",
			}
			session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
				if req.Kind != tc.kind {
					t.Errorf("request = %+v, want kind %q", req, tc.kind)
				}
				if req.Comments {
					return hnweb.ActivityPage{Items: []hnweb.ActivityItem{comment}}, nil
				}
				return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
			})
			tt := newShellTester(t, a, 900)
			openAccountPage(t, tt)
			waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
			if err := tt.Click(tc.entry); err != nil {
				t.Fatal(err)
			}
			settleRoute(tt)
			waitFor(t, tt, "submissions page", func() bool {
				return tt.HasText(story.Title) && tt.Checked(locales.AccountSubmissions())
			})
			if tt.HasText("Swipe comment.") {
				t.Errorf("the comments page shows before swiping: %v", tt.Texts())
			}

			flickShell(tt, 340, 50)
			waitFor(t, tt, "comments page after swiping left", func() bool {
				return tt.Checked(locales.AccountComments()) &&
					tt.HasText("Swipe comment.") &&
					!tt.HasText(story.Title)
			})

			flickShell(tt, 50, 340)
			waitFor(t, tt, "submissions page after swiping right", func() bool {
				return tt.Checked(locales.AccountSubmissions()) &&
					tt.HasText(story.Title) &&
					!tt.HasText("Swipe comment.")
			})
		})
	}
}

// newActivityModelTester gives a bare activity model a window Context to
// post its answers to, without building the whole account page.
func newActivityModelTester(t *testing.T, m *activityModel, username string) *ui.Tester {
	t.Helper()
	start := ui.NewSignal(true)
	return ui.NewTester(func() {
		c := ui.Current()
		ui.Watch(func() bool { return start.Get() }, func(on, _ bool) {
			if on {
				m.Start(c, username)
			}
		})
		ui.Text("activity test")
	}, 390, 300)
}

func TestActivityRefreshReplacesRowsAndKeepsThemOnFailure(t *testing.T) {
	first := hnweb.ActivityItem{ID: 1, Title: "First story", By: "alice", Time: testNow.Unix()}
	second := hnweb.ActivityItem{ID: 2, Title: "Second story", By: "alice", Time: testNow.Unix()}
	session := newFakeAccountSession()
	session.signIn("alice")
	var version atomic.Int32
	version.Store(1)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	session.serveActivity(func(ctx context.Context, _ []*http.Cookie, username string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if username != "alice" || req.Kind != hnweb.ActivitySubmitted || req.Comments || req.More != "" {
			t.Errorf("activity request = %q %+v, want alice's first submissions page", username, req)
		}
		switch version.Load() {
		case 1:
			return hnweb.ActivityPage{
				Items: []hnweb.ActivityItem{first},
				More:  "/submitted?id=alice&next=1",
			}, nil
		case 2:
			select {
			case entered <- struct{}{}:
			case <-ctx.Done():
				return hnweb.ActivityPage{}, ctx.Err()
			}
			select {
			case <-release:
			case <-ctx.Done():
				return hnweb.ActivityPage{}, ctx.Err()
			}
			return hnweb.ActivityPage{Items: []hnweb.ActivityItem{second}}, nil
		case 3:
			return hnweb.ActivityPage{}, errors.New("offline")
		default:
			return hnweb.ActivityPage{}, hnweb.ErrSignedOut
		}
	})
	m := newActivityModel(session, hnweb.ActivityRequest{Kind: hnweb.ActivitySubmitted})
	t.Cleanup(m.Close)
	tt := newActivityModelTester(t, m, "alice")
	waitFor(t, tt, "first activity page", func() bool {
		return m.status.Peek() == activityReady && len(m.items.Peek()) == 1 && m.hasMore.Peek()
	})

	version.Store(2)
	m.refreshing.Set(true)
	m.Refresh()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh request did not start")
	}
	if !m.refreshing.Peek() {
		t.Error("refresh is not marked in progress while its request runs")
	}
	close(release)
	waitFor(t, tt, "refreshed activity page", func() bool {
		items := m.items.Peek()
		return !m.refreshing.Peek() && m.status.Peek() == activityReady &&
			len(items) == 1 && items[0].ID == second.ID && !m.hasMore.Peek()
	})

	version.Store(3)
	m.refreshing.Set(true)
	m.Refresh()
	waitFor(t, tt, "failed refresh", func() bool {
		items := m.items.Peek()
		return !m.refreshing.Peek() && m.status.Peek() == activityReady &&
			len(items) == 1 && items[0].ID == second.ID
	})
	if !tt.HasText(locales.FeedRefreshFailed()) {
		t.Errorf("failed refresh did not tell the reader to pull again: %v", tt.Texts())
	}

	version.Store(4)
	m.refreshing.Set(true)
	m.Refresh()
	waitFor(t, tt, "expired session after refresh", func() bool {
		return !m.refreshing.Peek() && m.status.Peek() == activityError && m.signedOut.Peek()
	})
}

func TestActivityRefreshFromEmptyList(t *testing.T) {
	item := hnweb.ActivityItem{ID: 3, Title: "New upvote", By: "alice", Time: testNow.Unix()}
	session := newFakeAccountSession()
	session.signIn("alice")
	var version atomic.Int32
	version.Store(1)
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if req.Kind != hnweb.ActivityUpvoted || !req.Comments || req.More != "" {
			t.Errorf("activity request = %+v, want alice's first upvoted comments page", req)
		}
		if version.Load() == 1 {
			return hnweb.ActivityPage{}, nil
		}
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{item}}, nil
	})
	m := newActivityModel(session, hnweb.ActivityRequest{Kind: hnweb.ActivityUpvoted, Comments: true})
	t.Cleanup(m.Close)
	tt := newActivityModelTester(t, m, "alice")
	waitFor(t, tt, "empty activity page", func() bool {
		return m.status.Peek() == activityReady && len(m.items.Peek()) == 0
	})
	version.Store(2)
	m.refreshing.Set(true)
	m.Refresh()
	waitFor(t, tt, "activity page after refresh", func() bool {
		items := m.items.Peek()
		return !m.refreshing.Peek() && len(items) == 1 && items[0].ID == item.ID
	})
}

func TestAccountFavoritesListsAndHint(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	comment := hnweb.ActivityItem{
		ID:         2,
		Comment:    true,
		By:         "bob",
		Text:       "<p>A favorite comment.</p>",
		StoryID:    story.ID,
		StoryTitle: story.Title,
	}
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if req.Kind != hnweb.ActivityFavorites {
			t.Errorf("request = %+v, want favorites", req)
		}
		if req.Comments {
			return hnweb.ActivityPage{Items: []hnweb.ActivityItem{comment}}, nil
		}
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountFavorites()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "favorites list", func() bool { return tt.HasText(story.Title) })
	if !tt.HasText(locales.ActivityFavoritesHint()) {
		t.Errorf("favorites page does not say the list is public: %v", tt.Texts())
	}
	if tt.HasText(locales.FeedCaughtUp()) {
		t.Errorf("the activity list still shows a caught-up row: %v", tt.Texts())
	}
	if err := tt.Click(locales.AccountComments()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "favorite comments", func() bool { return tt.HasText("A favorite comment.") })
}

func TestAccountActivityEmptyAndRetry(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	var calls int
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		calls++
		if req.Kind != hnweb.ActivitySubmitted {
			t.Errorf("request = %+v, want submissions", req)
		}
		if calls == 1 {
			return hnweb.ActivityPage{}, errors.New("offline")
		}
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountSubmissions()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "activity error", func() bool { return tt.HasText(locales.ActivityLoadErrorTitle()) })
	if !tt.HasText(locales.ActionTryAgain()) {
		t.Errorf("failed list has no retry action: %v", tt.Texts())
	}
	if err := tt.Click(locales.ActionTryAgain()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "activity after retry", func() bool { return tt.HasText(story.Title) })
}

func TestAccountActivityEmptyList(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, _ hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		return hnweb.ActivityPage{}, nil
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountSubmissions()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "empty activity", func() bool { return tt.HasText(locales.ActivityEmptySubmissions()) })
}

func TestAccountActivitySignedOutFromList(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, _ hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		return hnweb.ActivityPage{}, hnweb.ErrSignedOut
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountSubmissions()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "activity signed out", func() bool {
		return tt.HasText(locales.ActivitySignedInBody()) && tt.HasText(locales.AccountSignInTitle())
	})
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestAccountSubmissionsDeletesStory(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if req.Kind != hnweb.ActivitySubmitted || req.Comments {
			t.Errorf("request = %+v, want submissions", req)
		}
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
	})
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
			if itemID != story.ID {
				t.Errorf("action state asked for item %d, want %d", itemID, story.ID)
			}
			return map[int]hnweb.ItemActions{
				story.ID: {Delete: "/delete-confirm?id=100&goto=item%3Fid%3D100"},
			}, nil
		},
		nil,
	)
	session.serveDeleteStory(func(_ context.Context, cookies []*http.Cookie, storyID int) error {
		if storyID != story.ID {
			t.Errorf("DeleteStory(%d), want %d", storyID, story.ID)
		}
		if len(cookies) == 0 {
			t.Error("DeleteStory got no session cookies")
		}
		return nil
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountSubmissions()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "submitted story", func() bool { return tt.HasText(story.Title) })
	waitAccessNamed(t, tt, locales.ActionDeleteStory())
	if err := tt.Click(locales.ActionDeleteStory()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "story delete confirmation", func() bool {
		return tt.HasText(locales.StoryDeleteTitle())
	})
	tt.Advance(time.Second)
	waitAccessNamed(t, tt, locales.ActionDelete())
	if err := tt.Click(locales.ActionDelete()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "deleted story toast and empty submissions", func() bool {
		return tt.HasText(locales.StoryDeletedNotice()) &&
			tt.HasText(locales.ActivityEmptySubmissions())
	})
	if tt.HasText(story.Title) {
		t.Errorf("the deleted story row is still shown: %v", tt.Texts())
	}
	if stateCalls, _ := session.actionStateCallsSnapshot(); len(stateCalls) != 1 || stateCalls[0] != story.ID {
		t.Errorf("action state calls = %v, want the story page", stateCalls)
	}
	if calls := session.deleteStorySnapshot(); len(calls) != 1 || calls[0].StoryID != story.ID || calls[0].Cookies == 0 {
		t.Errorf("DeleteStory calls = %+v, want one story with cookies", calls)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestAccountSubmissionsStoryDeleteUnavailable(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, _ hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		return hnweb.ActivityPage{Items: []hnweb.ActivityItem{activityItemOfStory(story)}}, nil
	})
	session.serveActions(
		func(_ context.Context, _ []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
			// The story is too old for HN to offer a delete link anymore.
			return map[int]hnweb.ItemActions{story.ID: {VoteUp: storyVoteUpLink}}, nil
		},
		nil,
	)
	session.serveDeleteStory(func(context.Context, []*http.Cookie, int) error {
		t.Error("DeleteStory called for a story without a delete link")
		return nil
	})
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool { return tt.HasText(locales.AccountActivityTitle()) })
	if err := tt.Click(locales.AccountSubmissions()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "submitted story", func() bool { return tt.HasText(story.Title) })
	waitAccessNamed(t, tt, locales.ActionDeleteStory())
	if err := tt.Click(locales.ActionDeleteStory()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "story delete unavailable notice", func() bool {
		return tt.HasText(locales.StoryDeleteUnavailable())
	})
	if _, ok := tt.AccessNamed(locales.ActionDelete()); ok {
		t.Errorf("delete confirmation opened for an unavailable story: %v", tt.AccessAll())
	}
	if !tt.HasText(story.Title) {
		t.Errorf("the unavailable story row disappeared: %v", tt.Texts())
	}
	if calls := session.deleteStorySnapshot(); len(calls) != 0 {
		t.Errorf("DeleteStory calls = %+v, want none", calls)
	}
}

// TestFavoriteCommentFullDiscussionLandsOnComment follows a favorite
// comment into its Focus page and then opens the whole discussion. The
// full discussion must load the deep branch and land on that comment
// instead of starting at the story header.
func TestFavoriteCommentFullDiscussionLandsOnComment(t *testing.T) {
	a, _, story, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	item := hnweb.ActivityItem{
		ID:         1111111,
		Comment:    true,
		By:         "ivan",
		Time:       testNow.Add(-3 * time.Hour).Unix(),
		Text:       "<p>Level seven reply.</p>",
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
	waitFor(t, tt, "favorite comments", func() bool { return tt.HasText("Level seven reply.") })
	if err := tt.Click(activityCommentLabel(item, story.Title)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "favorite comment thread", func() bool {
		return tt.HasText(locales.StoryWindowThread()) && tt.HasText("Level seven reply.")
	})
	if err := tt.Click(locales.ActionViewFullDiscussion()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "full discussion at the favorite comment", func() bool {
		return tt.HasText(locales.StoryWindowDiscussion()) &&
			tt.HasText("Level seven reply.") &&
			!tt.HasText(story.Title)
	})
	if tt.HasText(locales.StoryWindowThread()) || tt.HasText(locales.StoryFocusKicker()) {
		t.Errorf("full discussion still shows the Focus page chrome: %v", tt.Texts())
	}
}
