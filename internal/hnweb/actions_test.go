package hnweb

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

const actionItemPage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing submission" id="101">
  <td class="title"><span class="titleline"><a href="https://example.com/x">A story</a></span></td>
</tr>
<tr><td></td><td class="subtext"><span class="subline">
  <span class="score">42 points</span> by <a href="user?id=alice">alice</a>
  | <a href="fave?id=101">favorite</a>
  | <a href="delete-confirm?id=101&amp;goto=item%3Fid%3D101">delete</a>
  | <a href="item?id=101">7&nbsp;comments</a>
</span></td></tr>
<tr class="athing comtr" id="201"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=bob">bob</a> <span class="age" title="2026-12-29T21:00:00"><a href="item?id=201">1 hour ago</a></span><span class="navs"> | <a href="fave?id=201&amp;un=t&amp;auth=abc">favorite</a></span></span></div>
  <div class="comment"><div class="commtext">First comment</div></div>
</td></tr></table></td>
<td class="votelinks"><a id="un_201" href="vote?id=201&amp;how=un&amp;goto=item%3Fid%3D100%23201">unvote</a></td></tr>
<tr class="athing comtr" id="202"><td><table><tr><td class="votelinks"><a id="up_202" href="vote?id=202&amp;how=up&amp;goto=item%3Fid%3D100%23202">upvote</a></td><td class="default">
  <div><span class="comhead"><a href="user?id=carol">carol</a> <span class="age" title="2026-12-29T21:05:00"><a href="item?id=202">1 hour ago</a></span></span></div>
  <div class="comment"><div class="commtext">Second comment</div></div>
</td></tr></table></td></tr>
</table></body></html>`

const actionUpdatedPage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing submission" id="101">
  <td class="title"><span class="titleline"><a href="https://example.com/x">A story</a></span></td>
</tr>
<tr><td></td><td class="subtext"><span class="subline">
  <a href="fave?id=101&amp;un=t&amp;auth=favetoken">favorite</a>
</span></td></tr>
<tr class="athing comtr" id="202"><td><table><tr><td class="votelinks"><a id="un_202" href="vote?id=202&amp;how=un&amp;auth=unvotetoken">unvote</a></td></tr></table></td></tr>
</table></body></html>`

const actionFlagHidePage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing submission" id="101">
  <td class="title"><span class="titleline"><a href="https://example.com/x">A story</a></span></td>
</tr>
<tr><td></td><td class="subtext"><span class="subline">
  <a class="clicky hider" href="hide?id=101&amp;auth=hide-auth&amp;goto=item%3Fid%3D100">hide</a>
  | <a href="flag?id=101&amp;auth=flag-auth&amp;goto=item%3Fid%3D100">flag</a>
</span></td></tr>
<tr class="athing comtr" id="201"><td><table><tr><td class="votelinks">
  <a id="down_201" href="vote?id=201&amp;how=down&amp;auth=down-auth&amp;goto=item%3Fid%3D100%23201"><div class="votearrow" title="downvote"></div></a>
</td><td class="default">
  <div><span class="comhead"><a href="user?id=bob">bob</a><span class="navs"> | <a href="flag?id=201&amp;auth=comment-flag&amp;goto=item%3Fid%3D100%23201">flag</a></span></span></div>
</td></tr></table></td></tr>
<tr class="athing comtr" id="202"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=carol">carol</a><span class="navs"> | <a href="vote?id=202&amp;how=un&amp;auth=undown-auth&amp;goto=item%3Fid%3D100%23202">undown</a> | <a href="flag?id=202&amp;un=t&amp;auth=unflag-auth&amp;goto=item%3Fid%3D100%23202">unflag</a></span></span></div>
</td></tr></table></td></tr>
<tr class="athing comtr" id="203"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=dave">dave</a></span></div>
</td></tr></table></td></tr>
</table></body></html>`

const actionUnhidePage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing submission" id="101">
  <td class="title"><span class="titleline"><a href="https://example.com/x">A story</a></span></td>
</tr>
<tr><td></td><td class="subtext"><span class="subline">
  <a href="hide?id=101&amp;un=t&amp;auth=unhide-auth&amp;goto=item%3Fid%3D100">un-hide</a>
</span></td></tr>
</table></body></html>`

func TestItemActionStatesReadsLinksAndState(t *testing.T) {
	var gotPath, gotQuery, gotCookie string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotCookie = r.URL.Path, r.URL.RawQuery, r.Header.Get("Cookie")
		_, _ = w.Write([]byte(actionItemPage))
	}))
	defer server.Close()

	states, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
		ItemActionStates(t.Context(), 100)
	if err != nil {
		t.Fatalf("ItemActionStates: %v", err)
	}
	if gotPath != "/item" || gotQuery != "id=100" {
		t.Errorf("request = %q?%q, want /item?id=100", gotPath, gotQuery)
	}
	if gotCookie != "user=session-token" {
		t.Errorf("Cookie = %q, want the HN session", gotCookie)
	}
	story := states[101]
	if story.HasVote() || story.Voted() {
		t.Errorf("story vote = %+v, want unvoted", story)
	}
	if !story.HasFavorite() || story.Favorited() {
		t.Errorf("story favorite = %+v, want not favorited", story)
	}
	if story.Favorite != "/fave?id=101" {
		t.Errorf("story favorite link = %q", story.Favorite)
	}
	if story.Delete != "/delete-confirm?id=101&goto=item%3Fid%3D101" {
		t.Errorf("story delete link = %q", story.Delete)
	}
	comment := states[201]
	if !comment.Voted() || comment.VoteUn != "/vote?id=201&how=un&goto=item%3Fid%3D100%23201" {
		t.Errorf("comment 201 = %+v, want voted with unvote link", comment)
	}
	if !comment.Favorited() || comment.FavoriteKnown == false || comment.Unfavorite != "/fave?id=201&un=t&auth=abc" {
		t.Errorf("comment 201 favorite = %+v, want unfavorite link", comment)
	}
	second := states[202]
	if second.Voted() || second.VoteUp != "/vote?id=202&how=up&goto=item%3Fid%3D100%23202" {
		t.Errorf("comment 202 = %+v", second)
	}
	if second.FavoriteKnown {
		t.Errorf("comment 202 favorite should be unknown, got %+v", second)
	}
}

func TestItemActionStatesReadsFlagHideAndDownvoteLinks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(actionFlagHidePage))
	}))
	defer server.Close()

	states, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
		ItemActionStates(t.Context(), 100)
	if err != nil {
		t.Fatalf("ItemActionStates: %v", err)
	}
	story := states[101]
	if !story.HasHide() || story.Hidden() ||
		story.Hide != "/hide?id=101&auth=hide-auth&goto=item%3Fid%3D100" {
		t.Errorf("story hide = %+v, want a hide link", story)
	}
	if !story.HasFlag() || story.Flagged() ||
		story.Flag != "/flag?id=101&auth=flag-auth&goto=item%3Fid%3D100" {
		t.Errorf("story flag = %+v, want a flag link", story)
	}
	comment := states[201]
	if !comment.HasDownvote() || comment.Downvoted() ||
		comment.VoteDown != "/vote?id=201&how=down&auth=down-auth&goto=item%3Fid%3D100%23201" {
		t.Errorf("comment downvote = %+v, want a downvote link", comment)
	}
	if comment.Flag != "/flag?id=201&auth=comment-flag&goto=item%3Fid%3D100%23201" {
		t.Errorf("comment flag = %+v, want a flag link", comment)
	}
	downvoted := states[202]
	if !downvoted.Downvoted() || !downvoted.HasDownvote() ||
		downvoted.VoteUndown != "/vote?id=202&how=un&auth=undown-auth&goto=item%3Fid%3D100%23202" {
		t.Errorf("comment 202 downvote = %+v, want an undown link", downvoted)
	}
	if !downvoted.Flagged() || !downvoted.HasFlag() ||
		downvoted.Unflag != "/flag?id=202&un=t&auth=unflag-auth&goto=item%3Fid%3D100%23202" {
		t.Errorf("comment 202 flag = %+v, want an unflag link", downvoted)
	}
	plain := states[203]
	if plain.HasFlag() || plain.Flagged() || plain.HasHide() || plain.Hidden() || plain.HasDownvote() {
		t.Errorf("comment 203 = %+v, want no flag, hide or downvote", plain)
	}

	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(actionUnhidePage))
	}))
	defer server2.Close()
	states, err = testClient(t, server2).NewSession([]*http.Cookie{testCookie(server2)}).
		ItemActionStates(t.Context(), 100)
	if err != nil {
		t.Fatalf("ItemActionStates: %v", err)
	}
	if story := states[101]; !story.Hidden() || !story.HasHide() ||
		story.Unhide != "/hide?id=101&un=t&auth=unhide-auth&goto=item%3Fid%3D100" {
		t.Errorf("hidden story = %+v, want an unhide link", story)
	}
}

const replyActionsPage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing submission" id="100">
  <td class="title"><span class="titleline"><a href="https://example.com/story">A story</a></span></td>
</tr>
<tr class="athing comtr" id="201"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=bob">bob</a> <span class="navs">| <a href="reply?id=201&amp;goto=item%3Fid%3D100%23201">reply</a> | <a href="edit?id=201">edit</a> | <a href="delete-confirm?id=201&amp;goto=item%3Fid%3D100">delete</a></span></span></div>
</td></tr></table></td></tr>
<tr class="athing comtr" id="202"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=carol">carol</a></span></div>
</td></tr></table></td></tr>
</table>
<form action="comment" method="post">
  <input type="hidden" name="parent" value="100">
  <input type="hidden" name="goto" value="item?id=100">
  <input type="hidden" name="hmac" value="hmac">
  <textarea name="text"></textarea>
</form>
</body></html>`

const closedReplyActionsPage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing submission" id="100">
  <td class="title"><span class="titleline"><a href="https://example.com/story">A story</a></span></td>
</tr>
<tr class="athing comtr" id="201"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=bob">bob</a></span></div>
</td></tr></table></td></tr>
<tr class="athing comtr" id="202"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=carol">carol</a></span></div>
</td></tr></table></td></tr>
</table></body></html>`

func TestItemActionStatesReadsReplyAvailability(t *testing.T) {
	t.Run("open", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(replyActionsPage))
		}))
		defer server.Close()
		states, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
			ItemActionStates(t.Context(), 100)
		if err != nil {
			t.Fatalf("ItemActionStates: %v", err)
		}
		if story := states[100]; !story.ReplyKnown || !story.Reply {
			t.Errorf("story reply state = %+v, want a comment form", story)
		}
		if comment := states[201]; !comment.ReplyKnown || !comment.Reply {
			t.Errorf("comment 201 reply state = %+v, want a reply link", comment)
		}
		if comment := states[201]; comment.Edit != "/edit?id=201" ||
			comment.Delete != "/delete-confirm?id=201&goto=item%3Fid%3D100" {
			t.Errorf("comment 201 manage links = edit %q delete %q", comment.Edit, comment.Delete)
		}
		if comment := states[202]; !comment.ReplyKnown || comment.Reply {
			t.Errorf("comment 202 reply state = %+v, want no reply link", comment)
		}
		if comment := states[202]; comment.Edit != "" || comment.Delete != "" {
			t.Errorf("comment 202 manage links = edit %q delete %q, want none", comment.Edit, comment.Delete)
		}
	})
	t.Run("closed", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(closedReplyActionsPage))
		}))
		defer server.Close()
		states, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
			ItemActionStates(t.Context(), 100)
		if err != nil {
			t.Fatalf("ItemActionStates: %v", err)
		}
		if story := states[100]; !story.ReplyKnown || story.Reply {
			t.Errorf("story reply state = %+v, want comments closed", story)
		}
		for _, id := range []int{201, 202} {
			if comment := states[id]; !comment.ReplyKnown || comment.Reply {
				t.Errorf("comment %d reply state = %+v, want comments closed", id, comment)
			}
		}
	})
}

func TestPerformActionFollowsLinkAndReturnsUpdatedState(t *testing.T) {
	var (
		gotCookie, voteQuery, voteReferer string
		calls                             atomic.Int32
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		gotCookie = r.Header.Get("Cookie")
		if r.URL.Path == "/vote" {
			voteQuery, voteReferer = r.URL.RawQuery, r.Header.Get("Referer")
			http.Redirect(w, r, "/item?id=100", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(actionUpdatedPage))
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	referer := server.URL + "/item?id=100"
	states, err := session.PerformAction(t.Context(), "/vote?id=202&how=up&auth=token", referer)
	if err != nil {
		t.Fatalf("PerformAction: %v", err)
	}
	if calls.Load() != 2 {
		t.Errorf("server got %d requests, want 2 (action then redirect)", calls.Load())
	}
	if gotCookie != "user=session-token" {
		t.Errorf("Cookie = %q, want the HN session", gotCookie)
	}
	if voteQuery != "auth=token&how=up&id=202&js=t" {
		t.Errorf("vote query = %q, want the auth, how, id and js marker", voteQuery)
	}
	if voteReferer != referer {
		t.Errorf("Referer = %q, want %q", voteReferer, referer)
	}
	if !states[202].Voted() {
		t.Errorf("updated state = %+v, want comment 202 voted", states[202])
	}
	if !states[101].Favorited() {
		t.Errorf("updated state = %+v, want story 101 favorited", states[101])
	}
}

func TestPerformActionReturnsEmptyWhenRedirectIsNotAnItemPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html><body>Thank you.</body></html>`))
	}))
	defer server.Close()
	states, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
		PerformAction(t.Context(), "/fave?id=101", "")
	if err != nil {
		t.Fatalf("PerformAction: %v", err)
	}
	if len(states) != 0 {
		t.Errorf("states = %+v, want empty so the caller asks for the item page again", states)
	}
}

func TestPerformActionAcceptsFlagAndHideLinks(t *testing.T) {
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = w.Write([]byte(actionFlagHidePage))
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	for _, link := range []string{
		"/flag?id=101&auth=flag-auth&goto=item%3Fid%3D100",
		"/hide?id=101&auth=hide-auth&goto=item%3Fid%3D100",
	} {
		if _, err := session.PerformAction(t.Context(), link, ""); err != nil {
			t.Errorf("PerformAction(%q): %v", link, err)
		}
	}
	if len(queries) != 2 {
		t.Fatalf("server got %d requests, want 2: %v", len(queries), queries)
	}
	want := []string{
		"/flag?id=101&auth=flag-auth&goto=item%3Fid%3D100",
		"/hide?id=101&auth=hide-auth&goto=item%3Fid%3D100",
	}
	for i, q := range queries {
		if q != want[i] {
			t.Errorf("request %d = %q, want %q", i, q, want[i])
		}
	}
}

func TestPerformActionRejectsForeignAndOtherPaths(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(actionItemPage))
	}))
	defer server.Close()
	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	for _, link := range []string{
		"https://evil.example/vote?id=101&how=up",
		"/item?id=101",
		"/submit",
		"/vote",
		"/fave?for=0",
	} {
		if _, err := session.PerformAction(t.Context(), link, ""); err == nil {
			t.Errorf("PerformAction(%q) succeeded, want an error", link)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("server got %d requests, want none for invalid links", calls.Load())
	}
}

func TestPerformActionSignedOutAndRateLimited(t *testing.T) {
	t.Run("signed out", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(activityLoginPage))
		}))
		defer server.Close()
		_, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
			PerformAction(t.Context(), "/vote?id=101&how=up", "")
		if !errors.Is(err, ErrSignedOut) {
			t.Fatalf("err = %v, want ErrSignedOut", err)
		}
	})
	t.Run("rate limited", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`<html><body>Sorry, we're not able to serve your requests this quickly.</body></html>`))
		}))
		defer server.Close()
		_, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
			PerformAction(t.Context(), "/vote?id=101&how=up", "")
		if !errors.Is(err, ErrRateLimited) {
			t.Fatalf("err = %v, want ErrRateLimited", err)
		}
	})
	t.Run("no cookies", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			t.Error("server should not be called without cookies")
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()
		if _, err := testClient(t, server).NewSession(nil).
			ItemActionStates(t.Context(), 100); !errors.Is(err, ErrSignedOut) {
			t.Fatalf("ItemActionStates err = %v, want ErrSignedOut", err)
		}
	})
}
