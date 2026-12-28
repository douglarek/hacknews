package hnweb

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const signedInPage = `<!doctype html>
<html><body>
<table>
  <tr>
    <td><span class="pagetop"><b class="hnname"><a href="news">Hacker News</a></b><a href="newest">new</a> | <a href="submit">submit</a></span></td>
    <td style="text-align:right"><span class="pagetop"><a href="user?id=alice" class="hnuser">alice</a>&nbsp;(42)&nbsp;|&nbsp;<a id="logout" href="/logout?auth=opaque">logout</a></span></td>
  </tr>
</table>
<table>
  <tr><td class="title"><a href="item?id=1">A story</a></td><td><a href="user?id=carol">carol</a></td></tr>
</table>
</body></html>`

const signedOutPage = `<!doctype html>
<html><body>
<table>
  <tr><td><span class="pagetop"><b class="hnname"><a href="news">Hacker News</a></b><a href="login?goto=news">login</a></span></td></tr>
</table>
<table>
  <tr><td class="title"><a href="item?id=1">A story</a></td><td><a href="user?id=carol">carol</a></td></tr>
</table>
</body></html>`

func testClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	client, err := NewClient(Config{BaseURL: server.URL, HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func testCookie(server *httptest.Server) *http.Cookie {
	host := strings.TrimPrefix(server.URL, "http://")
	if i := strings.IndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	return &http.Cookie{Name: "user", Value: "session-token", Domain: host, Path: "/"}
}

func TestVerifySignedIn(t *testing.T) {
	var (
		mu         sync.Mutex
		gotCookie  string
		gotUA      string
		gotPath    string
		gotHeaders http.Header
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotCookie = r.Header.Get("Cookie")
		gotUA = r.UserAgent()
		gotPath = r.URL.Path
		gotHeaders = r.Header.Clone()
		mu.Unlock()
		_, _ = w.Write([]byte(signedInPage))
	}))
	defer server.Close()

	host := testCookie(server).Domain
	session := testClient(t, server).NewSession([]*http.Cookie{
		testCookie(server),
		{Name: "other", Value: "not-for-hn", Domain: "example.com", Path: "/"},
		{Name: "secure", Value: "not-over-http", Domain: host, Path: "/", Secure: true},
	})
	account, err := session.Verify(t.Context())
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if account.Username != "alice" {
		t.Errorf("username = %q, want alice", account.Username)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotPath != "/news" {
		t.Errorf("request path = %q, want /news", gotPath)
	}
	if gotCookie != "user=session-token" {
		t.Errorf("sent cookies = %q, want only the HN session cookie", gotCookie)
	}
	if gotUA != userAgent {
		t.Errorf("User-Agent = %q, want %q", gotUA, userAgent)
	}
	if gotHeaders.Get("Cache-Control") != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", gotHeaders.Get("Cache-Control"))
	}
}

func TestVerifyAcceptsOpaqueLogoutLink(t *testing.T) {
	const page = `<html><body><span class="pagetop"><a href="user?id=alice">alice</a>&nbsp;|&nbsp;<a href="/r?fnid=kzWAMhfBjB">logout</a></span></body></html>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(page))
	}))
	defer server.Close()

	account, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).Verify(t.Context())
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if account.Username != "alice" {
		t.Errorf("username = %q, want alice", account.Username)
	}
}

func TestVerifySignedOut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(signedOutPage))
	}))
	defer server.Close()

	_, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).Verify(t.Context())
	if !errors.Is(err, ErrSignedOut) {
		t.Fatalf("Verify error = %v, want ErrSignedOut", err)
	}
}

func TestVerifyWithoutCookiesDoesNotRequest(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()

	_, err := testClient(t, server).NewSession(nil).Verify(t.Context())
	if !errors.Is(err, ErrSignedOut) {
		t.Fatalf("Verify error = %v, want ErrSignedOut", err)
	}
	if hits.Load() != 0 {
		t.Errorf("server received %d requests without cookies, want 0", hits.Load())
	}
}

func TestVerifyUnexpectedPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html><body><p>Try again later.</p></body></html>`))
	}))
	defer server.Close()

	_, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).Verify(t.Context())
	if err == nil {
		t.Fatal("Verify signed in a page with no Hacker News header")
	}
	if errors.Is(err, ErrSignedOut) {
		t.Fatalf("Verify reported signed out for an unexpected page: %v", err)
	}
}

func TestVerifyHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	_, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).Verify(t.Context())
	httpErr, ok := errors.AsType[*HTTPError](err)
	if !ok || httpErr.Status != http.StatusServiceUnavailable {
		t.Fatalf("Verify error = %v, want HTTP 503", err)
	}
}

func TestVerifyRefusesOffSiteRedirect(t *testing.T) {
	var offSiteHits atomic.Int32
	offSite := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		offSiteHits.Add(1)
	}))
	defer offSite.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, offSite.URL+"/news", http.StatusFound)
	}))
	defer server.Close()

	_, err := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)}).Verify(t.Context())
	if err == nil {
		t.Fatal("Verify followed a redirect to another origin")
	}
	if offSiteHits.Load() != 0 {
		t.Errorf("off-site server received %d requests, want 0", offSiteHits.Load())
	}
}

func TestIsSiteURL(t *testing.T) {
	tests := []struct {
		url  string
		want bool
	}{
		{"https://news.ycombinator.com/login?goto=news", true},
		{"https://news.ycombinator.com/item?id=1", true},
		{"https://news.ycombinator.com/", true},
		{"https://NEWS.YCOMBINATOR.COM/news", true},
		{"https://news.ycombinator.com:443/news", true},
		{"http://news.ycombinator.com/news", false},
		{"https://news.ycombinator.com.evil.example/news", false},
		{"https://evil.example/news.ycombinator.com", false},
		{"https://staging.news.ycombinator.com/news", false},
		{"https://news.ycombinator.com:8443/news", false},
		{"https://user@news.ycombinator.com/news", false},
		{"https://news.ycombinator.com./news", false},
		{"javascript:alert(1)", false},
		{"//news.ycombinator.com/news", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsSiteURL(tt.url); got != tt.want {
			t.Errorf("IsSiteURL(%q) = %v, want %v", tt.url, got, tt.want)
		}
	}
}
