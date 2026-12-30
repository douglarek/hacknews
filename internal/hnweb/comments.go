package hnweb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// ErrCommentNotPosted reports that Hacker News answered the comment POST
// without accepting the comment.
var ErrCommentNotPosted = errors.New("hnweb: comment was not accepted")

// ErrCommentUnavailable reports that Hacker News did not offer a reply
// form for the item: its comments may be closed or the item may be gone.
var ErrCommentUnavailable = errors.New("hnweb: reply form unavailable")

// commentForm is the reply form Hacker News rendered for one parent. The
// fields are kept as the page gave them, so their tokens (including hmac)
// stay the site's own.
type commentForm struct {
	action   *url.URL
	page     *url.URL
	fields   url.Values
	textName string
}

// PostComment adds a comment to a story or a comment. Hacker News' API is
// read-only, so this reads the fresh reply form for the parent and submits
// that form with the session's cookies. parentID is the story or comment
// being replied to and storyID is the discussion to return to.
func (s *Session) PostComment(ctx context.Context, parentID, storyID int, text string) error {
	if parentID <= 0 || storyID <= 0 {
		return fmt.Errorf("hnweb: invalid comment ids parent=%d story=%d", parentID, storyID)
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("hnweb: empty comment")
	}
	form, err := s.commentForm(ctx, parentID, storyID)
	if err != nil {
		return err
	}
	values := form.fields.Clone()
	values.Set(form.textName, textareaText(text))
	body, finalURL, err := s.postForm(ctx, form, values)
	if err != nil {
		return err
	}
	if finalURL.Path == "/comment" {
		// A successful reply normally redirects to the discussion. If HN
		// answers directly with a readable page instead, that is accepted;
		// a small message or reply-form page is a rejection.
		if !hasHNHeader(body) {
			return ErrCommentNotPosted
		}
	}
	return nil
}

// commentForm fetches the fresh reply form for parentID. The reply page is
// preferred for every parent; for a story, the item page is a fallback in
// case HN does not render a reply page for stories.
func (s *Session) commentForm(ctx context.Context, parentID, storyID int) (commentForm, error) {
	replyURL, err := url.JoinPath(s.client.baseURL.String(), "reply")
	if err != nil {
		return commentForm{}, fmt.Errorf("hnweb: build reply URL: %w", err)
	}
	u, err := url.Parse(replyURL)
	if err != nil {
		return commentForm{}, fmt.Errorf("hnweb: parse reply URL: %w", err)
	}
	q := u.Query()
	q.Set("id", strconv.Itoa(parentID))
	gotoPath := "item?id=" + strconv.Itoa(storyID)
	if parentID != storyID {
		gotoPath += "#" + strconv.Itoa(parentID)
	}
	q.Set("goto", gotoPath)
	u.RawQuery = q.Encode()

	body, pageURL, err := s.getPage(ctx, u.String(), "")
	if err != nil {
		return commentForm{}, err
	}
	if form, ok := findCommentForm(pageURL, body, parentID); ok {
		return form, nil
	}
	if parentID == storyID {
		itemURL, err := url.JoinPath(s.client.baseURL.String(), "item")
		if err != nil {
			return commentForm{}, fmt.Errorf("hnweb: build item URL: %w", err)
		}
		item, err := url.Parse(itemURL)
		if err != nil {
			return commentForm{}, fmt.Errorf("hnweb: parse item URL: %w", err)
		}
		iq := item.Query()
		iq.Set("id", strconv.Itoa(storyID))
		item.RawQuery = iq.Encode()
		body, pageURL, err = s.getPage(ctx, item.String(), "")
		if err != nil {
			return commentForm{}, err
		}
		if form, ok := findCommentForm(pageURL, body, parentID); ok {
			return form, nil
		}
	}
	return commentForm{}, ErrCommentUnavailable
}

// findCommentForm finds the same-origin POST form whose action is
// /comment and whose parent field names wantParent.
func findCommentForm(pageURL *url.URL, body []byte, wantParent int) (commentForm, bool) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return commentForm{}, false
	}
	var forms []commentForm
	walkNodes(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "form" {
			return
		}
		if !strings.EqualFold(attrValue(n, "method"), http.MethodPost) {
			return
		}
		action, ok := resolveLink(pageURL, attrValue(n, "action"))
		if !ok || !sameOrigin(action, pageURL) || action.Path != "/comment" {
			return
		}
		fields := make(url.Values)
		var textName string
		walkNodes(n, func(node *html.Node) {
			if node.Type != html.ElementNode {
				return
			}
			switch node.Data {
			case "input":
				name := attrValue(node, "name")
				if name == "" {
					return
				}
				switch strings.ToLower(attrValue(node, "type")) {
				case "submit", "button", "reset", "image", "file":
					return
				case "checkbox", "radio":
					if _, checked := attr(node, "checked"); !checked {
						return
					}
				}
				fields.Add(name, attrValue(node, "value"))
			case "textarea":
				if textName == "" {
					textName = attrValue(node, "name")
				}
			}
		})
		if textName == "" || fields.Get("parent") != strconv.Itoa(wantParent) {
			return
		}
		forms = append(forms, commentForm{
			action:   action,
			page:     pageURL,
			fields:   fields,
			textName: textName,
		})
	})
	if len(forms) == 0 {
		return commentForm{}, false
	}
	return forms[0], true
}

// textareaText sends line endings as a browser form does.
func textareaText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// postForm submits a comment form and returns the page Hacker News ended
// on. Redirects stay on Hacker News through the client's redirect check.
func (s *Session) postForm(ctx context.Context, form commentForm, values url.Values) ([]byte, *url.URL, error) {
	body := values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, form.action.String(), strings.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("hnweb: build comment request: %w", err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	if form.page != nil {
		req.Header.Set("Referer", form.page.String())
	}
	if !s.addCookies(req) {
		return nil, nil, ErrSignedOut
	}
	resp, err := s.client.http.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("hnweb: POST %s: %w", form.action, err)
	}
	defer resp.Body.Close()
	page, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("hnweb: read %s: %w", form.action, err)
	}
	if len(page) > maxResponseBytes {
		return nil, nil, fmt.Errorf("hnweb: %s: response larger than %d bytes", form.action, maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, nil, &HTTPError{URL: form.action.String(), Status: resp.StatusCode}
	}
	if isLoginPageBody(page) {
		return nil, nil, ErrSignedOut
	}
	if rateLimitedBody(page) {
		return nil, nil, ErrRateLimited
	}
	return page, resp.Request.URL, nil
}

func hasHNHeader(body []byte) bool {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return false
	}
	return findDescendant(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "pagetop")
	}) != nil
}
