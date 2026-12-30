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

const editFormMarkup = `<!doctype html><html><body>
<form method="post" action="xedit">
<input type="hidden" name="id" value="%d">
<input type="hidden" name="hmac" value="HMAC-EDIT-%d">
<textarea name="text">%s</textarea>
<input type="submit" value="update">
</form>
</body></html>`

func editFormMarkupFor(commentID int, text string) string {
	return fmt.Sprintf(editFormMarkup, commentID, commentID, html.EscapeString(text))
}

const deleteConfirmMarkup = `<!doctype html><html><body>
<form action="xdelete" method="post">
<input type="hidden" name="id" value="%d">
<input type="hidden" name="goto" value="%s">
<input type="hidden" name="hmac" value="HMAC-DELETE-%d">
<input type="submit" name="d" value="Yes">
<input type="submit" name="d" value="No">
</form>
</body></html>`

func deleteConfirmMarkupFor(commentID int, gotoValue string) string {
	return fmt.Sprintf(deleteConfirmMarkup, commentID, html.EscapeString(gotoValue), commentID)
}

func TestCommentEditTextReadsEditForm(t *testing.T) {
	const original = "Original <text>\nSecond line"
	var gotPath, gotQuery, gotCookie string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/edit" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotPath, gotQuery, gotCookie = r.URL.Path, r.URL.RawQuery, r.Header.Get("Cookie")
		_, _ = w.Write([]byte(editFormMarkupFor(501, original)))
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	text, err := session.CommentEditText(t.Context(), 501)
	if err != nil {
		t.Fatalf("CommentEditText: %v", err)
	}
	if text != original {
		t.Errorf("edit text = %q, want %q", text, original)
	}
	if gotPath != "/edit" || gotQuery != "id=501" {
		t.Errorf("edit request = %q?%q, want /edit?id=501", gotPath, gotQuery)
	}
	if gotCookie != "user=session-token" {
		t.Errorf("Cookie = %q, want the HN session", gotCookie)
	}
}

func TestEditCommentPostsFreshForm(t *testing.T) {
	var (
		getCalls       int
		gotPath        string
		gotForm        url.Values
		gotContentType string
		gotReferer     string
		gotCookie      string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/edit":
			getCalls++
			_, _ = w.Write([]byte(editFormMarkupFor(501, "Old text")))
		case "/xedit":
			gotPath = r.URL.Path
			gotContentType = r.Header.Get("Content-Type")
			gotReferer = r.Header.Get("Referer")
			gotCookie = r.Header.Get("Cookie")
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			gotForm = r.PostForm.Clone()
			http.Redirect(w, r, "/edit?id=501", http.StatusFound)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	if err := session.EditComment(t.Context(), 501, "New text\nSecond line"); err != nil {
		t.Fatalf("EditComment: %v", err)
	}
	if gotPath != "/xedit" {
		t.Fatalf("posted to %q, want /xedit", gotPath)
	}
	if getCalls != 2 {
		t.Errorf("edit page GETs = %d, want the form read and the success redirect followed", getCalls)
	}
	for name, want := range map[string]string{
		"id":   "501",
		"hmac": "HMAC-EDIT-501",
		"text": "New text\r\nSecond line",
	} {
		if got := gotForm.Get(name); got != want {
			t.Errorf("posted %s = %q, want %q", name, got, want)
		}
	}
	if gotContentType != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q", gotContentType)
	}
	if gotCookie != "user=session-token" {
		t.Errorf("Cookie = %q, want the HN session", gotCookie)
	}
	if want := server.URL + "/edit?id=501"; gotReferer != want {
		t.Errorf("Referer = %q, want %q", gotReferer, want)
	}
}

func TestEditCommentFailureCases(t *testing.T) {
	t.Run("no edit form", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`<!doctype html><html><body>You can't edit that.</body></html>`))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if _, err := session.CommentEditText(t.Context(), 501); !errors.Is(err, ErrCommentEditUnavailable) {
			t.Fatalf("CommentEditText err = %v, want ErrCommentEditUnavailable", err)
		}
	})
	t.Run("signed out", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(activityLoginPage))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if _, err := session.CommentEditText(t.Context(), 501); !errors.Is(err, ErrSignedOut) {
			t.Fatalf("CommentEditText err = %v, want ErrSignedOut", err)
		}
	})
	t.Run("rejected", func(t *testing.T) {
		var sawPost bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/edit" {
				_, _ = w.Write([]byte(editFormMarkupFor(501, "Old text")))
				return
			}
			sawPost = true
			_, _ = w.Write([]byte(`<!doctype html><html><body>You can't edit that.</body></html>`))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		err := session.EditComment(t.Context(), 501, "New text")
		if !errors.Is(err, ErrCommentEditRejected) {
			t.Fatalf("EditComment err = %v, want ErrCommentEditRejected", err)
		}
		if !sawPost {
			t.Error("the edit form was not submitted")
		}
	})
}

func TestDeleteCommentConfirmsYes(t *testing.T) {
	var (
		gotDeleteQuery string
		gotGoto        string
		gotGetCookie   string
		gotPostPath    string
		gotPostForm    url.Values
		gotPostCookie  string
		gotContentType string
		gotReferer     string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/delete-confirm":
			gotDeleteQuery = r.URL.RawQuery
			gotGoto = r.URL.Query().Get("goto")
			gotGetCookie = r.Header.Get("Cookie")
			_, _ = w.Write([]byte(deleteConfirmMarkupFor(501, "item?id=100")))
		case "/xdelete":
			gotPostPath = r.URL.Path
			gotPostCookie = r.Header.Get("Cookie")
			gotContentType = r.Header.Get("Content-Type")
			gotReferer = r.Header.Get("Referer")
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			gotPostForm = r.PostForm.Clone()
			http.Redirect(w, r, "/item?id=100", http.StatusFound)
		case "/item":
			_, _ = w.Write([]byte(`<!doctype html><html><body><span class="pagetop">Hacker News</span></body></html>`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	if err := session.DeleteComment(t.Context(), 501, 100); err != nil {
		t.Fatalf("DeleteComment: %v", err)
	}
	if gotGoto != "item?id=100" {
		t.Errorf("delete-confirm goto = %q, want item?id=100", gotGoto)
	}
	wantDeleteQuery := url.Values{"goto": {"item?id=100"}, "id": {"501"}}.Encode()
	if gotDeleteQuery != wantDeleteQuery {
		t.Errorf("delete-confirm query = %q, want %q", gotDeleteQuery, wantDeleteQuery)
	}
	if gotGetCookie != "user=session-token" || gotPostCookie != "user=session-token" {
		t.Errorf("cookies = get %q post %q, want the HN session", gotGetCookie, gotPostCookie)
	}
	if gotPostPath != "/xdelete" {
		t.Errorf("posted to %q, want /xdelete", gotPostPath)
	}
	if gotContentType != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q", gotContentType)
	}
	wantReferer := server.URL + "/delete-confirm?" + url.Values{
		"id":   {"501"},
		"goto": {"item?id=100"},
	}.Encode()
	if gotReferer != wantReferer {
		t.Errorf("Referer = %q, want %q", gotReferer, wantReferer)
	}
	for name, want := range map[string]string{
		"id":   "501",
		"goto": "item?id=100",
		"hmac": "HMAC-DELETE-501",
		"d":    "Yes",
	} {
		if got := gotPostForm.Get(name); got != want {
			t.Errorf("posted %s = %q, want %q", name, got, want)
		}
	}
	if got := gotPostForm["d"]; len(got) != 1 {
		t.Errorf("posted d = %v, want only the Yes choice", got)
	}
}

func TestDeleteStoryConfirmsYes(t *testing.T) {
	var (
		gotDeleteQuery string
		gotGoto        string
		gotPostForm    url.Values
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/delete-confirm":
			gotDeleteQuery = r.URL.RawQuery
			gotGoto = r.URL.Query().Get("goto")
			_, _ = w.Write([]byte(deleteConfirmMarkupFor(500, "item?id=500")))
		case "/xdelete":
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			gotPostForm = r.PostForm.Clone()
			http.Redirect(w, r, "/item?id=500", http.StatusFound)
		case "/item":
			_, _ = w.Write([]byte(`<!doctype html><html><body><span class="pagetop">Hacker News</span></body></html>`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
	if err := session.DeleteStory(t.Context(), 500); err != nil {
		t.Fatalf("DeleteStory: %v", err)
	}
	if gotGoto != "item?id=500" {
		t.Errorf("delete-confirm goto = %q, want item?id=500", gotGoto)
	}
	wantQuery := url.Values{"goto": {"item?id=500"}, "id": {"500"}}.Encode()
	if gotDeleteQuery != wantQuery {
		t.Errorf("delete-confirm query = %q, want %q", gotDeleteQuery, wantQuery)
	}
	for name, want := range map[string]string{
		"id":   "500",
		"goto": "item?id=500",
		"hmac": "HMAC-DELETE-500",
		"d":    "Yes",
	} {
		if got := gotPostForm.Get(name); got != want {
			t.Errorf("posted %s = %q, want %q", name, got, want)
		}
	}
}

func TestDeleteStoryFailureCases(t *testing.T) {
	t.Run("cannot delete", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`<!doctype html><html><body>You can't delete that.</body></html>`))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if err := session.DeleteStory(t.Context(), 500); !errors.Is(err, ErrStoryDeleteUnavailable) {
			t.Fatalf("DeleteStory err = %v, want ErrStoryDeleteUnavailable", err)
		}
	})
	t.Run("rejected", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/xdelete" {
				_, _ = w.Write([]byte(`<!doctype html><html><body>You can't delete that.</body></html>`))
				return
			}
			_, _ = w.Write([]byte(deleteConfirmMarkupFor(500, "item?id=500")))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if err := session.DeleteStory(t.Context(), 500); !errors.Is(err, ErrStoryDeleteRejected) {
			t.Fatalf("DeleteStory err = %v, want ErrStoryDeleteRejected", err)
		}
	})
}

func TestDeleteCommentFailureCases(t *testing.T) {
	t.Run("cannot delete", func(t *testing.T) {
		var sawPost bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/xdelete" {
				sawPost = true
			}
			_, _ = w.Write([]byte(`<!doctype html><html><body>You can't delete that.</body></html>`))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if err := session.DeleteComment(t.Context(), 501, 100); !errors.Is(err, ErrCommentDeleteUnavailable) {
			t.Fatalf("DeleteComment err = %v, want ErrCommentDeleteUnavailable", err)
		}
		if sawPost {
			t.Error("a delete request was posted without a confirmation form")
		}
	})
	t.Run("no yes choice", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`<!doctype html><html><body>
<form action="xdelete" method="post">
<input type="hidden" name="id" value="501">
<input type="hidden" name="goto" value="item?id=100">
<input type="hidden" name="hmac" value="HMAC-DELETE-501">
<input type="submit" name="d" value="No">
</form></body></html>`))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if err := session.DeleteComment(t.Context(), 501, 100); !errors.Is(err, ErrCommentDeleteUnavailable) {
			t.Fatalf("DeleteComment err = %v, want ErrCommentDeleteUnavailable", err)
		}
	})
	t.Run("rejected", func(t *testing.T) {
		var sawPost bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/xdelete" {
				sawPost = true
				_, _ = w.Write([]byte(`<!doctype html><html><body>You can't delete that.</body></html>`))
				return
			}
			_, _ = w.Write([]byte(deleteConfirmMarkupFor(501, "item?id=100")))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		err := session.DeleteComment(t.Context(), 501, 100)
		if !errors.Is(err, ErrCommentDeleteRejected) {
			t.Fatalf("DeleteComment err = %v, want ErrCommentDeleteRejected", err)
		}
		if !sawPost {
			t.Error("the delete confirmation was not submitted")
		}
	})
	t.Run("signed out", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(activityLoginPage))
		}))
		defer server.Close()
		session := testClient(t, server).NewSession([]*http.Cookie{testCookie(server)})
		if err := session.DeleteComment(t.Context(), 501, 100); !errors.Is(err, ErrSignedOut) {
			t.Fatalf("DeleteComment err = %v, want ErrSignedOut", err)
		}
	})
}
