package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestStorySubmitValidation(t *testing.T) {
	long := strings.Repeat("a", storyTitleMaxLength)
	if got := storySubmitValidation(long, "https://example.com", ""); got != "" {
		t.Errorf("title of %d characters rejected: %q", storyTitleMaxLength, got)
	}
	for _, tc := range []struct {
		name             string
		title, link, txt string
		want             string
	}{
		{name: "empty title", title: "", link: "https://example.com", want: locales.StorySubmitTitleRequired()},
		{name: "long title", title: long + "a", link: "https://example.com", want: locales.StorySubmitTitleTooLong()},
		{name: "no target", title: "A story", txt: " \n ", want: locales.StorySubmitTargetRequired()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := storySubmitValidation(tc.title, tc.link, tc.txt); got != tc.want {
				t.Errorf("storySubmitValidation = %q, want %q", got, tc.want)
			}
		})
	}
}

func openSubmissionsForSubmit(t *testing.T, a *App) *ui.Tester {
	t.Helper()
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool {
		return tt.HasText(locales.AccountActivityTitle())
	})
	if err := tt.Click(locales.AccountSubmissions()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "empty submissions list", func() bool {
		return tt.HasText(locales.AccountSubmissions()) && tt.HasText(locales.ActivityEmptySubmissions())
	})
	return tt
}

func TestSubmitStoryPostsAndOpensSeededStory(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		if req.Kind != hnweb.ActivitySubmitted {
			t.Errorf("request = %+v, want submissions", req)
		}
		return hnweb.ActivityPage{}, nil
	})
	session.serveSubmitStory(func(_ context.Context, cookies []*http.Cookie, title, link, text string) (hnweb.SubmittedStory, error) {
		if title != "My new story" || link != "https://example.com/new-story" || text != "Some text" {
			t.Errorf("SubmitStory(%q, %q, %q)", title, link, text)
		}
		if len(cookies) == 0 {
			t.Error("SubmitStory got no session cookies")
		}
		return hnweb.SubmittedStory{
			ID:          900,
			Title:       "My new story",
			URL:         "https://example.com/new-story",
			By:          "alice",
			Time:        testNow.Unix(),
			Score:       1,
			Descendants: 0,
		}, nil
	})
	tt := openSubmissionsForSubmit(t, a)
	activityCalls, _ := session.activityState()
	if activityCalls != 1 {
		t.Fatalf("activity calls before submit = %d, want 1", activityCalls)
	}

	if err := tt.Click(locales.ActionSubmitStory()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.StorySubmitButton())
	tt.Advance(time.Second)
	if err := tt.Focus(locales.StorySubmitTitleLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("My new story")
	if err := tt.Focus(locales.StorySubmitURLLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://example.com/new-story")
	if err := tt.Focus(locales.StorySubmitTextLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("Some text")
	if err := tt.Click(locales.StorySubmitButton()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "submitted story in the list", func() bool {
		return tt.HasText("My new story") && tt.HasText(locales.StorySubmitted())
	})
	waitFor(t, tt, "submission sheet closed", func() bool {
		_, ok := tt.AccessNamed(locales.StorySubmitButton())
		return !ok
	})
	calls := session.submitStorySnapshot()
	if len(calls) != 1 {
		t.Fatalf("SubmitStory calls = %+v, want one", calls)
	}
	if calls[0].Title != "My new story" || calls[0].Link != "https://example.com/new-story" || calls[0].Text != "Some text" {
		t.Errorf("SubmitStory call = %+v", calls[0])
	}
	if calls[0].Cookies == 0 {
		t.Errorf("SubmitStory call sent no cookies: %+v", calls[0])
	}
	if got, _ := session.activityState(); got != activityCalls {
		t.Errorf("activity calls after submit = %d, want no list reload from %d", got, activityCalls)
	}

	seeded, ok := a.stories[900]
	if !ok {
		t.Fatal("the submitted story is not available without the read API")
	}
	if seeded.story.Title != "My new story" || seeded.story.URL != "https://example.com/new-story" ||
		seeded.story.By != "alice" || seeded.story.Text == "" {
		t.Errorf("seeded story = %+v", seeded.story)
	}
	storyItem := seeded.story
	if err := tt.Click(feedStoryLabel(storyItem)); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "seeded story after submit", func() bool {
		return tt.HasText(locales.StoryReadArticle()) && tt.HasText(storyItem.Title)
	})
	if err := tt.Click(locales.StoryShowFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "seeded story text", func() bool {
		return tt.HasText("Some text")
	})
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestSubmitStoryFailureKeepsDraftForRetry(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, _ hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		return hnweb.ActivityPage{}, nil
	})
	var attempts int
	session.serveSubmitStory(func(_ context.Context, _ []*http.Cookie, title, _, _ string) (hnweb.SubmittedStory, error) {
		attempts++
		if attempts == 1 {
			return hnweb.SubmittedStory{}, hnweb.ErrStoryNotSubmitted
		}
		return hnweb.SubmittedStory{ID: 901, Title: title, By: "alice", Time: testNow.Unix(), Score: 1}, nil
	})
	tt := openSubmissionsForSubmit(t, a)
	if err := tt.Click(locales.ActionSubmitStory()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.StorySubmitButton())
	tt.Advance(time.Second)
	if err := tt.Focus(locales.StorySubmitTitleLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep this draft")
	if err := tt.Focus(locales.StorySubmitURLLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://example.com/keep")
	if err := tt.Click(locales.StorySubmitButton()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "story submit rejection", func() bool {
		return tt.HasText(locales.StorySubmitRejected())
	})
	waitAccessNamed(t, tt, locales.StorySubmitButton())
	tt.Advance(time.Second)
	if err := tt.Focus(locales.StorySubmitTitleLabel()); err != nil {
		t.Fatal(err)
	}
	if got := tt.TextInputState().Text; got != "Keep this draft" {
		t.Errorf("draft after failed submit = %q, want it kept", got)
	}
	if len(session.submitStorySnapshot()) != 1 {
		t.Fatalf("SubmitStory calls = %d, want one failed attempt", len(session.submitStorySnapshot()))
	}

	if err := tt.Click(locales.StorySubmitButton()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "story submitted on retry", func() bool {
		return tt.HasText("Keep this draft") && tt.HasText(locales.StorySubmitted())
	})
	if got := len(session.submitStorySnapshot()); got != 2 {
		t.Errorf("SubmitStory calls after retry = %d, want 2", got)
	}
	seeded, ok := a.stories[901]
	if !ok || seeded.story.Title != "Keep this draft" {
		t.Errorf("seeded retry story = %+v, found %v", seeded.story, ok)
	}
}

func TestSubmitStoryReportsSignedOut(t *testing.T) {
	// The form stays available next to a session that expired; submitting
	// explains that Hacker News wants a sign-in instead of losing the draft.
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, _ hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		return hnweb.ActivityPage{}, nil
	})
	session.serveSubmitStory(func(context.Context, []*http.Cookie, string, string, string) (hnweb.SubmittedStory, error) {
		return hnweb.SubmittedStory{}, fmt.Errorf("wrapped: %w", hnweb.ErrSignedOut)
	})
	tt := openSubmissionsForSubmit(t, a)
	if err := tt.Click(locales.ActionSubmitStory()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.StorySubmitButton())
	tt.Advance(time.Second)
	if err := tt.Focus(locales.StorySubmitTitleLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("Draft")
	if err := tt.Focus(locales.StorySubmitURLLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://example.com")
	if err := tt.Click(locales.StorySubmitButton()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "sign-in required in submit form", func() bool {
		return tt.HasText(locales.ActionSignInRequired())
	})
	if _, ok := tt.AccessNamed(locales.StorySubmitButton()); !ok {
		t.Errorf("submit form closed after sign-in error: %v", tt.AccessAll())
	}
}

func TestStorySubmitFailureIsNotSeeded(t *testing.T) {
	// A network failure must not add a row or make a story route.
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.serveActivity(func(_ context.Context, _ []*http.Cookie, _ string, _ hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
		return hnweb.ActivityPage{}, nil
	})
	session.serveSubmitStory(func(context.Context, []*http.Cookie, string, string, string) (hnweb.SubmittedStory, error) {
		return hnweb.SubmittedStory{}, errors.New("offline")
	})
	tt := openSubmissionsForSubmit(t, a)
	if err := tt.Click(locales.ActionSubmitStory()); err != nil {
		t.Fatal(err)
	}
	waitAccessNamed(t, tt, locales.StorySubmitButton())
	tt.Advance(time.Second)
	if err := tt.Focus(locales.StorySubmitTitleLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("No story yet")
	if err := tt.Focus(locales.StorySubmitURLLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://example.com/no")
	if err := tt.Click(locales.StorySubmitButton()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "story submit network failure", func() bool {
		return tt.HasText(locales.StorySubmitFailed())
	})
	if len(a.stories) != 0 {
		t.Errorf("failed submit created stories: %+v", a.stories)
	}
	if _, ok := tt.AccessNamed(locales.StorySubmitButton()); !ok {
		t.Errorf("submit form closed after network failure: %v", tt.AccessAll())
	}
}
