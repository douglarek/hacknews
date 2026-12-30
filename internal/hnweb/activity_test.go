package hnweb

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const activityPagetop = `<table><tr>
<td><span class="pagetop"><b class="hnname"><a href="news">Hacker News</a></b></span></td>
<td><span class="pagetop"><a href="user?id=alice">alice</a></span></td>
</tr></table>`

const activityStoriesPage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing submission" id="101">
  <td class="title"><span class="rank">1.</span></td>
  <td class="title"><span class="titleline"><a href="https://example.com/a-story">A story</a><span class="sitebit comhead"> (<a href="from?site=example.com"><span class="sitestr">example.com</span></a>)</span></span></td>
</tr>
<tr><td colspan="2"></td><td class="subtext"><span class="subline"><span class="score" id="score_101">42 points</span> by <a href="user?id=alice">alice</a> <span class="age" title="2026-12-29T20:01:30"><a href="item?id=101">2 hours ago</a></span> <span id="unv_101"></span> | <a href="item?id=101">7&nbsp;comments</a></span></td></tr>
<tr class="spacer"></tr>
<tr class="athing submission" id="102">
  <td class="title"><span class="rank">2.</span></td>
  <td class="title"><span class="titleline"><a href="item?id=102">A self post</a></span></td>
</tr>
<tr><td colspan="2"></td><td class="subtext"><span class="subline"><span class="score" id="score_102">3 points</span> by <a href="user?id=alice">alice</a> <span class="age" title="2026-12-29T19:00:00"><a href="item?id=102">3 hours ago</a></span> <span id="unv_102"></span> | <a href="item?id=102">discuss</a></span></td></tr>
<tr class="spacer"></tr>
<tr class="morespace"></tr><tr><td colspan="2"></td><td class="title"><a href="submitted?id=alice&amp;next=90&amp;n=31" class="morelink" rel="next">More</a></td></tr>
</table></body></html>`

const activityThreadsPage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing comtr" id="201"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=alice">alice</a> <span class="age" title="2026-12-29T21:00:00"><a href="item?id=201">1 hour ago</a></span><span class="navs"> | <a href="item?id=190">parent</a> | <a href="item?id=190#201">context</a><span class="onstory"> | on: <a href="item?id=100" title="The story">The story</a></span></span></span></div>
  <div class="comment"><div class="commtext c00">First &amp; <a href="https://example.com">link</a></div></div>
</td></tr></table></td></tr>
<tr class="athing comtr" id="202"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=bob">bob</a> <span class="age" title="2026-12-29T21:05:00"><a href="item?id=202">1 hour ago</a></span><span class="onstory"> | on: <a href="item?id=100" title="The story">The story</a></span></span></div>
  <div class="comment"><div class="commtext c00">A reply by someone else</div></div>
</td></tr></table></td></tr>
<tr class="athing comtr" id="203"><td><table><tr><td class="default">
  <div><span class="comhead"><a href="user?id=alice">alice</a> <span class="age" title="2026-12-29T21:10:00"><a href="item?id=203">1 hour ago</a></span><span class="onstory"> | on: <a href="item?id=101" title="Another story">Another story</a></span></span></div>
  <div class="comment"><div class="commtext c00">Second own comment</div></div>
</td></tr></table></td></tr>
<tr class="morespace"></tr><tr><td><table><tr><td class="title"><a href="threads?id=alice&amp;next=190" class="morelink" rel="next">More</a></td></tr></table></td></tr>
</table></body></html>`

// HN's favorites and upvoted comment lists do not put comtr on their
// comment rows, unlike /threads. This mirrors the real page shape.
const activityFavoriteCommentsPage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing" id="211">
  <td class="ind"></td>
  <td valign="top" class="votelinks"><center><a id='up_211' href='vote?id=211&amp;how=up&amp;goto=favorites%3Fid%3Dalice%26comments%3Dt%23211'><div class='votearrow' title='upvote'></div></a></center></td>
  <td class="default">
    <div><span class="comhead"><a href="user?id=bob">bob</a> <span class="age" title="2026-12-29T21:00:00"><a href="item?id=211">1 hour ago</a></span><span class="navs"> | <a href="item?id=100">parent</a> | <a href="item?id=100#211">context</a><span class="onstory"> | on: <a href="item?id=100" title="The story">The story</a></span></span></span></div>
    <div class="comment"><div class="commtext c00">A favorite comment by bob</div></div>
  </td>
</tr>
<tr class="athing" id="212">
  <td class="default">
    <div><span class="comhead"><a href="user?id=carol">carol</a> <span class="age" title="2026-12-29T21:05:00"><a href="item?id=212">1 hour ago</a></span><span class="onstory"> | on: <a href="item?id=101" title="Another story">Another story</a></span></span></div>
    <div class="comment"><div class="commtext c00">A favorite comment by carol</div></div>
  </td>
</tr>
</table></body></html>`

const activityLoginPage = `<!doctype html><html><body>Please log in.<br><br>
<b>Login</b><br><br><form method="post"><input type="hidden" name="switch" value="existing">
<table><tr><td>username:</td><td><input type="text" name="acct" size="20"></td></tr>
<tr><td>password:</td><td><input type="password" name="pw" size="20"></td></tr></table><br>
<input type="submit" value="login"></form></body></html>`

func TestActivitySubmissionsParsesStoriesAndMore(t *testing.T) {
	var (
		gotPath, gotQuery, gotCookie string
		nextCalls                    int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotCookie = r.URL.Path, r.URL.RawQuery, r.Header.Get("Cookie")
		nextCalls++
		_, _ = w.Write([]byte(activityStoriesPage))
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	page, err := session.Activity(t.Context(), "alice", ActivityRequest{Kind: ActivitySubmitted})
	if err != nil {
		t.Fatalf("Activity: %v", err)
	}
	if gotPath != "/submitted" {
		t.Errorf("path = %q, want /submitted", gotPath)
	}
	if gotQuery != "id=alice" {
		t.Errorf("query = %q, want id=alice", gotQuery)
	}
	if gotCookie != "user=session-token" {
		t.Errorf("Cookie = %q, want the HN session", gotCookie)
	}
	if len(page.Items) != 2 {
		t.Fatalf("got %d items, want 2: %+v", len(page.Items), page.Items)
	}
	first := page.Items[0]
	if first.ID != 101 || first.Title != "A story" || first.URL != "https://example.com/a-story" {
		t.Errorf("first story = %+v", first)
	}
	if first.Score != 42 || first.By != "alice" || first.Descendants != 7 {
		t.Errorf("first story metadata = %+v", first)
	}
	if want := time.Date(2026, 12, 29, 20, 1, 30, 0, time.UTC).Unix(); first.Time != want {
		t.Errorf("first story time = %d, want %d", first.Time, want)
	}
	second := page.Items[1]
	if second.URL != "" {
		t.Errorf("self post URL = %q, want empty", second.URL)
	}
	if second.Descendants != 0 {
		t.Errorf("self post comments = %d, want 0", second.Descendants)
	}
	if got, want := page.More, "/submitted?id=alice&next=90&n=31"; got != want {
		t.Errorf("More = %q, want %q", got, want)
	}

	if _, err := session.Activity(t.Context(), "alice", ActivityRequest{Kind: ActivitySubmitted, More: page.More}); err != nil {
		t.Fatalf("second page: %v", err)
	}
	if nextCalls != 2 {
		t.Errorf("server got %d requests, want 2", nextCalls)
	}
	if gotPath != "/submitted" || !strings.Contains(gotQuery, "next=90") || !strings.Contains(gotQuery, "n=31") {
		t.Errorf("next request = %q?%q", gotPath, gotQuery)
	}
}

func TestActivityThreadsFiltersToOwnComments(t *testing.T) {
	var gotPath, gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(activityThreadsPage))
	}))
	defer server.Close()

	page, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
		Activity(t.Context(), "alice", ActivityRequest{Kind: ActivityThreads, Comments: true})
	if err != nil {
		t.Fatalf("Activity: %v", err)
	}
	if gotPath != "/threads" || gotQuery != "id=alice" {
		t.Errorf("request = %q?%q, want /threads?id=alice", gotPath, gotQuery)
	}
	if len(page.Items) != 2 {
		t.Fatalf("got %d comments, want 2 (bob's reply filtered): %+v", len(page.Items), page.Items)
	}
	first := page.Items[0]
	if first.ID != 201 || !first.Comment || first.By != "alice" {
		t.Errorf("first comment = %+v", first)
	}
	if first.StoryID != 100 || first.StoryTitle != "The story" {
		t.Errorf("first comment's story = %+v", first)
	}
	if !strings.Contains(first.Text, "First &amp; <a href=\"https://example.com\">link</a>") {
		t.Errorf("comment text = %q", first.Text)
	}
	if got, want := page.More, "/threads?id=alice&next=190"; got != want {
		t.Errorf("More = %q, want %q", got, want)
	}
	if page.Items[1].StoryID != 101 || page.Items[1].StoryTitle != "Another story" {
		t.Errorf("second comment = %+v", page.Items[1])
	}
}

func TestActivityFavoritesCommentsKeepsOtherAuthors(t *testing.T) {
	var gotPath, gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(activityFavoriteCommentsPage))
	}))
	defer server.Close()

	page, err := testClient(t, server).NewSession(nil).
		Activity(t.Context(), "alice", ActivityRequest{Kind: ActivityFavorites, Comments: true})
	if err != nil {
		t.Fatalf("Activity: %v", err)
	}
	if gotPath != "/favorites" || gotQuery != "comments=t&id=alice" {
		t.Errorf("request = %q?%q, want /favorites?comments=t&id=alice", gotPath, gotQuery)
	}
	if len(page.Items) != 2 {
		t.Fatalf("got %d comments, want both comments on rows without a comtr class: %+v", len(page.Items), page.Items)
	}
	if first := page.Items[0]; first.ID != 211 || !first.Comment || first.By != "bob" ||
		first.StoryID != 100 || first.StoryTitle != "The story" {
		t.Errorf("first comment = %+v, want bob's favorite comment", first)
	}
	if second := page.Items[1]; second.ID != 212 || !second.Comment || second.By != "carol" ||
		second.StoryID != 101 || second.StoryTitle != "Another story" {
		t.Errorf("second comment = %+v, want carol's favorite comment", second)
	}
}

func TestActivityUpvotedCommentsParseWithoutComtr(t *testing.T) {
	var gotPath, gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(activityFavoriteCommentsPage))
	}))
	defer server.Close()

	page, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
		Activity(t.Context(), "alice", ActivityRequest{Kind: ActivityUpvoted, Comments: true})
	if err != nil {
		t.Fatalf("Activity: %v", err)
	}
	if gotPath != "/upvoted" || gotQuery != "comments=t&id=alice" {
		t.Errorf("request = %q?%q, want /upvoted?comments=t&id=alice", gotPath, gotQuery)
	}
	if len(page.Items) != 2 {
		t.Fatalf("got %d upvoted comments, want 2: %+v", len(page.Items), page.Items)
	}
	if page.Items[0].By != "bob" || page.Items[1].By != "carol" {
		t.Errorf("upvoted comments = %+v", page.Items)
	}
}

func TestActivityUpvotedNeedsSessionAndSendsIt(t *testing.T) {
	var cookie string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie = r.Header.Get("Cookie")
		_, _ = w.Write([]byte(activityStoriesPage))
	}))
	defer server.Close()

	if _, err := testClient(t, server).NewSession(nil).
		Activity(t.Context(), "alice", ActivityRequest{Kind: ActivityUpvoted}); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("upvoted without cookies = %v, want ErrSignedOut", err)
	}
	page, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
		Activity(t.Context(), "alice", ActivityRequest{Kind: ActivityUpvoted})
	if err != nil {
		t.Fatalf("upvoted: %v", err)
	}
	if cookie != "user=session-token" {
		t.Errorf("Cookie = %q, want the HN session", cookie)
	}
	if len(page.Items) != 2 {
		t.Errorf("got %d upvoted stories, want 2", len(page.Items))
	}
}

func TestActivitySignedOutPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(activityLoginPage))
	}))
	defer server.Close()

	_, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).
		Activity(t.Context(), "alice", ActivityRequest{Kind: ActivityUpvoted})
	if !errors.Is(err, ErrSignedOut) {
		t.Fatalf("login page = %v, want ErrSignedOut", err)
	}
}

func TestActivityIgnoresForeignMoreLinks(t *testing.T) {
	const page = `<!doctype html><html><body>` + activityPagetop + `
<table><tr class="athing submission" id="101"><td class="title"><span class="titleline"><a href="https://example.com/x">X</a></span></td></tr>
<tr><td></td><td class="subtext"><span class="score">1 point</span> by <a href="user?id=alice">alice</a> <span class="age" title="2026-12-29T20:01:30"><a href="item?id=101">1 hour ago</a></span></td></tr>
<tr><td><a href="https://evil.example/submitted?id=alice&amp;next=1" class="morelink">More</a></td></tr>
<tr><td><a href="submitted?id=bob&amp;next=2" class="morelink">More</a></td></tr></table></body></html>`
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(page))
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	result, err := session.Activity(t.Context(), "alice", ActivityRequest{Kind: ActivitySubmitted})
	if err != nil {
		t.Fatalf("Activity: %v", err)
	}
	if result.More != "" {
		t.Errorf("More = %q, want none for foreign or other-user links", result.More)
	}
	for _, more := range []string{
		"https://evil.example/submitted?id=alice&next=1",
		"/submitted?id=bob&next=2",
		"/threads?id=alice&next=3",
		"/submitted?id=alice&comments=t&next=4",
	} {
		if _, err := session.Activity(t.Context(), "alice", ActivityRequest{Kind: ActivitySubmitted, More: more}); err == nil {
			t.Errorf("More %q was accepted", more)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("server got %d requests, want 1 (bad next links rejected before loading)", calls.Load())
	}
}
