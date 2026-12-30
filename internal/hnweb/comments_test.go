package hnweb

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

const commentFormMarkup = `<!doctype html><html><body>
<form method="post" action="comment">
<input type="hidden" name="parent" value="%d">
<input type="hidden" name="goto" value="%s">
<input type="hidden" name="hmac" value="HMAC-%d">
<input type="hidden" name="extra" value="keep">
<textarea name="text"></textarea>
<input type="submit" value="reply">
</form>
</body></html>`

func commentFormMarkupFor(parent int, gotoValue string) string {
	return fmt.Sprintf(commentFormMarkup, parent, html.EscapeString(gotoValue), parent)
}

func TestPostCommentReadsReplyFormAndSubmits(t *testing.T) {
	for _, tc := range []struct {
		name     string
		parentID int
		storyID  int
		wantGoto string
	}{
		{
			name:     "story",
			parentID: 100,
			storyID:  100,
			wantGoto: "item?id=100",
		},
		{
			name:     "comment",
			parentID: 201,
			storyID:  100,
			wantGoto: "item?id=100#201",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var (
				replyID, replyGoto string
				replyCookie        string
				postCookie         string
				contentType        string
				referer            string
				postForm           url.Values
				sawPost            bool
			)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/reply":
					replyID = r.URL.Query().Get("id")
					replyGoto = r.URL.Query().Get("goto")
					replyCookie = r.Header.Get("Cookie")
					_, _ = w.Write([]byte(commentFormMarkupFor(tc.parentID, tc.wantGoto)))
				case "/comment":
					sawPost = true
					postCookie = r.Header.Get("Cookie")
					contentType = r.Header.Get("Content-Type")
					referer = r.Header.Get("Referer")
					if err := r.ParseForm(); err != nil {
						t.Errorf("ParseForm: %v", err)
					}
					postForm = r.PostForm.Clone()
					http.Redirect(w, r, "/item?id="+strconv.Itoa(tc.storyID), http.StatusFound)
				case "/item":
					_, _ = w.Write([]byte(`<!doctype html><html><body><span class="pagetop">Hacker News</span></body></html>`))
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()

			session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
			if err := session.PostComment(t.Context(), tc.parentID, tc.storyID, "first line\nsecond line"); err != nil {
				t.Fatalf("PostComment: %v", err)
			}
			if !sawPost {
				t.Fatal("the comment form was not submitted")
			}
			if replyID != strconv.Itoa(tc.parentID) || replyGoto != tc.wantGoto {
				t.Errorf("reply request = id %q goto %q, want id %d goto %q", replyID, replyGoto, tc.parentID, tc.wantGoto)
			}
			if replyCookie != "user=session-token" || postCookie != "user=session-token" {
				t.Errorf("cookies = reply %q post %q, want the HN session", replyCookie, postCookie)
			}
			wantReplyURL := server.URL + "/reply?" + url.Values{
				"goto": {tc.wantGoto},
				"id":   {strconv.Itoa(tc.parentID)},
			}.Encode()
			if referer != wantReplyURL {
				t.Errorf("Referer = %q, want %q", referer, wantReplyURL)
			}
			if contentType != "application/x-www-form-urlencoded" {
				t.Errorf("Content-Type = %q", contentType)
			}
			for name, want := range map[string]string{
				"parent": strconv.Itoa(tc.parentID),
				"goto":   tc.wantGoto,
				"hmac":   "HMAC-" + strconv.Itoa(tc.parentID),
				"extra":  "keep",
				"text":   "first line\r\nsecond line",
			} {
				if got := postForm.Get(name); got != want {
					t.Errorf("posted %s = %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestPostCommentAcceptsDirectItemPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/reply":
			_, _ = w.Write([]byte(commentFormMarkupFor(100, "item?id=100")))
		case "/comment":
			// A readable page with the HN header is a successful answer
			// even when HN did not redirect to the discussion.
			_, _ = w.Write([]byte(`<!doctype html><html><body><span class="pagetop">Hacker News</span><div class="comment">Posted</div></body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	if err := session.PostComment(t.Context(), 100, 100, "a comment"); err != nil {
		t.Fatalf("PostComment: %v", err)
	}
}

func TestPostCommentRejectsResultWithoutHNPage(t *testing.T) {
	var sawPost bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/reply":
			_, _ = w.Write([]byte(commentFormMarkupFor(201, "item?id=100#201")))
		case "/comment":
			sawPost = true
			_, _ = w.Write([]byte(`<!doctype html><html><body>Unknown or expired link.</body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	err := session.PostComment(t.Context(), 201, 100, "a reply")
	if !errors.Is(err, ErrCommentNotPosted) {
		t.Fatalf("PostComment err = %v, want ErrCommentNotPosted", err)
	}
	if !sawPost {
		t.Fatal("the comment form was not submitted")
	}
}

func TestPostCommentNeedsMatchingCommentForm(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		var sawPost bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/reply":
				_, _ = w.Write([]byte(`<!doctype html><html><body>No such item.</body></html>`))
			case "/comment":
				sawPost = true
			}
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if err := session.PostComment(t.Context(), 201, 100, "a reply"); !errors.Is(err, ErrCommentUnavailable) {
			t.Fatalf("PostComment err = %v, want ErrCommentUnavailable", err)
		}
		if sawPost {
			t.Error("PostComment submitted without a comment form")
		}
	})
	t.Run("wrong parent", func(t *testing.T) {
		var sawPost bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/reply":
				_, _ = w.Write([]byte(commentFormMarkupFor(999, "item?id=100#999")))
			case "/comment":
				sawPost = true
			}
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if err := session.PostComment(t.Context(), 201, 100, "a reply"); !errors.Is(err, ErrCommentUnavailable) {
			t.Fatalf("PostComment err = %v, want ErrCommentUnavailable", err)
		}
		if sawPost {
			t.Error("PostComment submitted a form for another parent")
		}
	})
	t.Run("foreign action", func(t *testing.T) {
		var sawPost bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/reply":
				_, _ = w.Write([]byte(`<!doctype html><html><body><form method="post" action="https://evil.example/comment"><input type="hidden" name="parent" value="201"><textarea name="text"></textarea></form></body></html>`))
			case "/comment":
				sawPost = true
			}
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if err := session.PostComment(t.Context(), 201, 100, "a reply"); !errors.Is(err, ErrCommentUnavailable) {
			t.Fatalf("PostComment err = %v, want ErrCommentUnavailable", err)
		}
		if sawPost {
			t.Error("PostComment submitted a form on another origin")
		}
	})
}

func TestPostCommentFallsBackToStoryItemForm(t *testing.T) {
	var sawPost bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/reply":
			_, _ = w.Write([]byte(`<!doctype html><html><body>No such item.</body></html>`))
		case "/item":
			_, _ = w.Write([]byte(commentFormMarkupFor(100, "item?id=100")))
		case "/comment":
			sawPost = true
			http.Redirect(w, r, "/item?id=100", http.StatusFound)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	if err := session.PostComment(t.Context(), 100, 100, "a comment"); err != nil {
		t.Fatalf("PostComment: %v", err)
	}
	if !sawPost {
		t.Fatal("the item page's comment form was not submitted")
	}
}

func TestPostCommentSignedOutAndRateLimited(t *testing.T) {
	t.Run("reply page signed out", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(activityLoginPage))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		err := session.PostComment(t.Context(), 201, 100, "a reply")
		if !errors.Is(err, ErrSignedOut) {
			t.Fatalf("err = %v, want ErrSignedOut", err)
		}
	})
	t.Run("post signed out", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/reply" {
				_, _ = w.Write([]byte(commentFormMarkupFor(201, "item?id=100#201")))
				return
			}
			_, _ = w.Write([]byte(activityLoginPage))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		err := session.PostComment(t.Context(), 201, 100, "a reply")
		if !errors.Is(err, ErrSignedOut) {
			t.Fatalf("err = %v, want ErrSignedOut", err)
		}
	})
	t.Run("submitting too fast", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/reply" {
				_, _ = w.Write([]byte(commentFormMarkupFor(201, "item?id=100#201")))
				return
			}
			_, _ = w.Write([]byte(`<!doctype html><html><body>You're submitting too fast. Please slow down. Thanks.</body></html>`))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		err := session.PostComment(t.Context(), 201, 100, "a reply")
		if !errors.Is(err, ErrRateLimited) {
			t.Fatalf("err = %v, want ErrRateLimited", err)
		}
	})
	t.Run("no cookies", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("server should not be called without cookies")
		}))
		defer server.Close()
		err := testClient(t, server).NewSession(nil).PostComment(t.Context(), 201, 100, "a reply")
		if !errors.Is(err, ErrSignedOut) {
			t.Fatalf("err = %v, want ErrSignedOut", err)
		}
	})
}
