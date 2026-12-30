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

var (
	// ErrCommentNotPosted reports that Hacker News answered the comment POST
	// without accepting the comment.
	ErrCommentNotPosted = errors.New("hnweb: comment was not accepted")
	// ErrCommentUnavailable reports that Hacker News did not offer a reply
	// form for the item: its comments may be closed or the item may be gone.
	ErrCommentUnavailable = errors.New("hnweb: reply form unavailable")
	// ErrCommentEditUnavailable reports that Hacker News no longer offers
	// an edit form for the comment.
	ErrCommentEditUnavailable = errors.New("hnweb: comment edit form unavailable")
	// ErrCommentEditRejected reports that Hacker News answered an edit
	// request without accepting the edit.
	ErrCommentEditRejected = errors.New("hnweb: comment edit was not accepted")
	// ErrCommentDeleteUnavailable reports that Hacker News did not offer
	// the form that confirms deleting the comment.
	ErrCommentDeleteUnavailable = errors.New("hnweb: comment delete confirmation unavailable")
	// ErrCommentDeleteRejected reports that Hacker News answered a delete
	// request without accepting the deletion.
	ErrCommentDeleteRejected = errors.New("hnweb: comment delete was not accepted")
	// ErrStoryDeleteUnavailable reports that Hacker News did not offer the
	// form that confirms deleting the story.
	ErrStoryDeleteUnavailable = errors.New("hnweb: story delete confirmation unavailable")
	// ErrStoryDeleteRejected reports that Hacker News answered a delete
	// request without accepting the deletion.
	ErrStoryDeleteRejected = errors.New("hnweb: story delete was not accepted")
)

type formSubmit struct {
	name  string
	value string
}

// commentForm is a reply, edit or delete-confirmation form Hacker News
// rendered for one item. The fields are kept as the page gave them, so
// their tokens (including hmac) stay the site's own.
type commentForm struct {
	action    *url.URL
	page      *url.URL
	fields    url.Values
	textName  string
	textValue string
	submits   []formSubmit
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
	gotoPath := "item?id=" + strconv.Itoa(storyID)
	if parentID != storyID {
		gotoPath += "#" + strconv.Itoa(parentID)
	}
	target, err := s.urlForPath("reply", url.Values{
		"id":   {strconv.Itoa(parentID)},
		"goto": {gotoPath},
	})
	if err != nil {
		return commentForm{}, err
	}
	body, pageURL, err := s.getPage(ctx, target, "")
	if err != nil {
		return commentForm{}, err
	}
	if form, ok := findCommentForm(pageURL, body, parentID); ok {
		return form, nil
	}
	if parentID == storyID {
		itemURL, err := s.urlForPath("item", url.Values{"id": {strconv.Itoa(storyID)}})
		if err != nil {
			return commentForm{}, err
		}
		body, pageURL, err = s.getPage(ctx, itemURL, "")
		if err != nil {
			return commentForm{}, err
		}
		if form, ok := findCommentForm(pageURL, body, parentID); ok {
			return form, nil
		}
	}
	return commentForm{}, ErrCommentUnavailable
}

// CommentEditText reads Hacker News' edit form for one of the account's
// comments and returns the text it put in the form.
func (s *Session) CommentEditText(ctx context.Context, commentID int) (string, error) {
	if commentID <= 0 {
		return "", fmt.Errorf("hnweb: invalid comment id %d", commentID)
	}
	form, err := s.commentEditForm(ctx, commentID)
	if err != nil {
		return "", err
	}
	return form.textValue, nil
}

// EditComment replaces the text of one of the account's comments. It
// reads a fresh edit form so its hmac is current, keeps the form's hidden
// fields, and submits the new text to that form's own action.
func (s *Session) EditComment(ctx context.Context, commentID int, text string) error {
	if commentID <= 0 {
		return fmt.Errorf("hnweb: invalid comment id %d", commentID)
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("hnweb: empty comment")
	}
	form, err := s.commentEditForm(ctx, commentID)
	if err != nil {
		return err
	}
	values := form.fields.Clone()
	values.Set(form.textName, textareaText(text))
	body, finalURL, err := s.postForm(ctx, form, values)
	if err != nil {
		return err
	}
	if finalURL.Path == "/xedit" && !hasHNHeader(body) {
		return ErrCommentEditRejected
	}
	return nil
}

// DeleteComment deletes one of the account's comments. Hacker News first
// serves a confirmation form; this submits its Yes choice.
func (s *Session) DeleteComment(ctx context.Context, commentID, storyID int) error {
	if commentID <= 0 || storyID <= 0 {
		return fmt.Errorf("hnweb: invalid comment ids comment=%d story=%d", commentID, storyID)
	}
	return s.deleteItem(ctx, commentID, storyID, ErrCommentDeleteUnavailable, ErrCommentDeleteRejected)
}

// DeleteStory deletes one of the account's stories. Hacker News first
// serves a confirmation form; this submits its Yes choice.
func (s *Session) DeleteStory(ctx context.Context, storyID int) error {
	if storyID <= 0 {
		return fmt.Errorf("hnweb: invalid story id %d", storyID)
	}
	return s.deleteItem(ctx, storyID, storyID, ErrStoryDeleteUnavailable, ErrStoryDeleteRejected)
}

// deleteItem confirms deleting an item and submits the confirmation form.
// Going back to the item's story page in goto is what HN expects for both
// comments and stories; storyID is the item itself for a story.
func (s *Session) deleteItem(ctx context.Context, itemID, storyID int, unavailable, rejected error) error {
	target, err := s.urlForPath("delete-confirm", url.Values{
		"id":   {strconv.Itoa(itemID)},
		"goto": {"item?id=" + strconv.Itoa(storyID)},
	})
	if err != nil {
		return err
	}
	body, pageURL, err := s.getPage(ctx, target, "")
	if err != nil {
		return err
	}
	form, ok := findForm(pageURL, body, "/xdelete", func(form commentForm) bool {
		return form.fields.Get("id") == strconv.Itoa(itemID)
	})
	if !ok {
		return unavailable
	}
	yes, ok := form.yesSubmit()
	if !ok {
		return unavailable
	}
	values := form.fields.Clone()
	if yes.name != "" {
		values.Set(yes.name, yes.value)
	}
	_, finalURL, err := s.postForm(ctx, form, values)
	if err != nil {
		return err
	}
	if finalURL.Path == "/xdelete" || finalURL.Path == "/delete-confirm" {
		return rejected
	}
	return nil
}

func (s *Session) commentEditForm(ctx context.Context, commentID int) (commentForm, error) {
	target, err := s.urlForPath("edit", url.Values{"id": {strconv.Itoa(commentID)}})
	if err != nil {
		return commentForm{}, err
	}
	body, pageURL, err := s.getPage(ctx, target, "")
	if err != nil {
		return commentForm{}, err
	}
	form, ok := findForm(pageURL, body, "/xedit", func(form commentForm) bool {
		return form.fields.Get("id") == strconv.Itoa(commentID) && form.textName != ""
	})
	if !ok {
		return commentForm{}, ErrCommentEditUnavailable
	}
	return form, nil
}

func (f commentForm) yesSubmit() (formSubmit, bool) {
	for _, submit := range f.submits {
		if strings.EqualFold(strings.TrimSpace(submit.value), "yes") {
			return submit, true
		}
	}
	return formSubmit{}, false
}

// findCommentForm finds the same-origin POST form whose action is
// /comment and whose parent field names wantParent.
func findCommentForm(pageURL *url.URL, body []byte, wantParent int) (commentForm, bool) {
	return findForm(pageURL, body, "/comment", func(form commentForm) bool {
		return form.textName != "" && form.fields.Get("parent") == strconv.Itoa(wantParent)
	})
}

// findForm finds the first same-origin POST form whose action path is
// wantAction and which match accepts. Fields keep the page's tokens and
// values; submit buttons and the first named textarea are kept separately
// for forms such as edit and delete confirmation.
func findForm(pageURL *url.URL, body []byte, wantAction string, match func(commentForm) bool) (commentForm, bool) {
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
		if !ok || !sameOrigin(action, pageURL) || action.Path != wantAction {
			return
		}
		form := commentForm{action: action, page: pageURL, fields: make(url.Values)}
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
				case "submit":
					form.submits = append(form.submits, formSubmit{
						name:  name,
						value: attrValue(node, "value"),
					})
					return
				case "button", "reset", "image", "file":
					return
				case "checkbox", "radio":
					if _, checked := attr(node, "checked"); !checked {
						return
					}
				}
				form.fields.Add(name, attrValue(node, "value"))
			case "button":
				name := attrValue(node, "name")
				typ := strings.ToLower(attrValue(node, "type"))
				if name == "" || (typ != "" && typ != "submit") {
					return
				}
				value := attrValue(node, "value")
				if value == "" {
					value = strings.TrimSpace(nodeText(node))
				}
				form.submits = append(form.submits, formSubmit{name: name, value: value})
			case "textarea":
				if name := attrValue(node, "name"); name != "" && form.textName == "" {
					form.textName = name
					form.textValue = nodeText(node)
				}
			}
		})
		if !match(form) {
			return
		}
		forms = append(forms, form)
	})
	if len(forms) == 0 {
		return commentForm{}, false
	}
	return forms[0], true
}

func (s *Session) urlForPath(path string, query url.Values) (string, error) {
	joined, err := url.JoinPath(s.client.baseURL.String(), path)
	if err != nil {
		return "", fmt.Errorf("hnweb: build %s URL: %w", path, err)
	}
	u, err := url.Parse(joined)
	if err != nil {
		return "", fmt.Errorf("hnweb: parse %s URL: %w", path, err)
	}
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}
	return u.String(), nil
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
