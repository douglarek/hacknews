package hnweb

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

const submitPageMarkup = `<!doctype html><html><body>
<form method="post" action="/r">
<input type="hidden" name="fnid" value="form-token">
<input type="hidden" name="fnop" value="submit-page">
<table><tr><td>title</td><td><input type="text" name="title" value="" size="50"></td></tr>
<tr><td>url</td><td><input type="text" name="url" value="" size="50"></td></tr>
<tr><td>text</td><td><textarea name="text" rows="4" cols="50"></textarea></td></tr>
<tr><td></td><td><input type="submit" value="submit"></td></tr></table>
</form></body></html>`

const submitNewestPage = `<!doctype html><html><body>` + activityPagetop + `
<table>
<tr class="athing submission" id="900">
  <td class="title"><span class="rank">1.</span></td>
  <td class="title"><span class="titleline"><a href="https://example.com/new-story">A new story</a></span></td>
</tr>
<tr><td colspan="2"></td><td class="subtext"><span class="subline"><span class="score" id="score_900">1 point</span> by <a href="user?id=alice">alice</a> <span class="age" title="2026-12-30T13:30:00"><a href="item?id=900">1 minute ago</a></span> <span id="unv_900"></span> | <a href="item?id=900">discuss</a></span></td></tr>
</table></body></html>`

func TestSubmitStoryReadsFormAndFindsNewStory(t *testing.T) {
	var (
		submitPath, submitCookie, referer, contentType string
		submitted                                      url.Values
		sawSubmit                                      bool
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/submit":
			_, _ = w.Write([]byte(submitPageMarkup))
		case "/r":
			sawSubmit = true
			submitPath = r.URL.Path
			submitCookie = r.Header.Get("Cookie")
			referer = r.Header.Get("Referer")
			contentType = r.Header.Get("Content-Type")
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			submitted = r.PostForm.Clone()
			http.Redirect(w, r, "/newest", http.StatusFound)
		case "/newest":
			_, _ = w.Write([]byte(submitNewestPage))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	story, err := session.SubmitStory(t.Context(), "a new story", "https://example.com/new-story", "first line\nsecond line")
	if err != nil {
		t.Fatalf("SubmitStory: %v", err)
	}
	if !sawSubmit || submitPath != "/r" {
		t.Fatalf("submit request = saw %v path %q, want /r", sawSubmit, submitPath)
	}
	if submitCookie != "user=session-token" {
		t.Errorf("Cookie = %q, want the HN session", submitCookie)
	}
	if referer != server.URL+"/submit" {
		t.Errorf("Referer = %q, want %q", referer, server.URL+"/submit")
	}
	if contentType != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q", contentType)
	}
	for name, want := range map[string]string{
		"fnid":  "form-token",
		"fnop":  "submit-page",
		"title": "a new story",
		"url":   "https://example.com/new-story",
		"text":  "first line\r\nsecond line",
	} {
		if got := submitted.Get(name); got != want {
			t.Errorf("posted %s = %q, want %q", name, got, want)
		}
	}
	if story.ID != 900 || story.Title != "A new story" ||
		story.URL != "https://example.com/new-story" || story.By != "alice" ||
		story.Score != 1 || story.Descendants != 0 {
		t.Errorf("submitted story = %+v", story)
	}
}

func TestSubmitStoryAcceptsMissingNewestRow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/submit":
			_, _ = w.Write([]byte(submitPageMarkup))
		case "/r":
			http.Redirect(w, r, "/newest", http.StatusFound)
		case "/newest":
			_, _ = w.Write([]byte(`<!doctype html><html><body>` + activityPagetop + `<table></table></body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	story, err := session.SubmitStory(t.Context(), "Not on the page", "https://example.com/x", "")
	if err != nil {
		t.Fatalf("SubmitStory: %v", err)
	}
	if story != (SubmittedStory{}) {
		t.Errorf("story = %+v, want zero", story)
	}
}

func TestSubmitStoryReportsRejectedStory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/submit":
			_, _ = w.Write([]byte(submitPageMarkup))
		case "/r":
			_, _ = w.Write([]byte(`<!doctype html><html><body><span class="pagetop">Hacker News</span><p>Please make title &lt; 80 characters.</p></body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	if _, err := session.SubmitStory(t.Context(), "Too long", "", "text"); !errors.Is(err, ErrStoryNotSubmitted) {
		t.Fatalf("SubmitStory error = %v, want ErrStoryNotSubmitted", err)
	}
}

func TestSubmitStoryRequiresSignedInSession(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(activityLoginPage))
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	if _, err := session.SubmitStory(t.Context(), "A story", "https://example.com/x", ""); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("SubmitStory error = %v, want ErrSignedOut", err)
	}
}

func TestSubmitStoryReportsRateLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/submit":
			_, _ = w.Write([]byte(submitPageMarkup))
		case "/r":
			_, _ = w.Write([]byte(`<!doctype html><html><body><span class="pagetop">Hacker News</span><p>You're submitting too fast. Please slow down. Thanks.</p></body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	if _, err := session.SubmitStory(t.Context(), "A story", "https://example.com/x", ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("SubmitStory error = %v, want ErrRateLimited", err)
	}
}
