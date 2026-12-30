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
	"time"
	"unicode"

	"golang.org/x/net/html"
)

// ActivityKind names one of the lists on a Hacker News user's page. The
// values are the website's own paths, which the client also uses to check
// the "More" links it parses.
type ActivityKind string

const (
	// ActivitySubmitted is a user's submissions.
	ActivitySubmitted ActivityKind = "submitted"
	// ActivityThreads is a user's comments.
	ActivityThreads ActivityKind = "threads"
	// ActivityUpvoted is what the signed-in user upvoted.
	ActivityUpvoted ActivityKind = "upvoted"
	// ActivityFavorites is a user's public favorites.
	ActivityFavorites ActivityKind = "favorites"
)

// ActivityRequest selects one page of one activity list. Comments asks an
// upvoted or favorites list for comments instead of submissions; threads
// is always a list of comments.
type ActivityRequest struct {
	Kind     ActivityKind
	Comments bool
	// More is the page's next link, as returned by More of the previous
	// page. Empty asks for the first page.
	More string
}

// ActivityItem is one story or comment on an activity page.
type ActivityItem struct {
	ID int
	// Comment is true for a comment row; its text is raw Hacker News HTML.
	Comment bool
	// Title and URL are the story's; a self post has no URL.
	Title string
	URL   string
	Score int
	By    string
	Time  int64
	// Descendants is the story's comment count.
	Descendants int
	// Text is the comment's raw HTML.
	Text string
	// StoryID and StoryTitle place a comment in its discussion.
	StoryID    int
	StoryTitle string
}

// ActivityPage is one page of a user's activity and, when there is more,
// the link to the next page.
type ActivityPage struct {
	Items []ActivityItem
	More  string
}

// Activity fetches one page of a user's submissions, comments, upvotes or
// favorites. It returns ErrSignedOut when Hacker News asks for a login and
// the list needs one.
func (s *Session) Activity(ctx context.Context, username string, req ActivityRequest) (ActivityPage, error) {
	if !validUsername(username) {
		return ActivityPage{}, fmt.Errorf("hnweb: invalid username %q", username)
	}
	wantComments := req.Kind == ActivityThreads || req.Comments
	target, err := s.activityURL(username, req, wantComments)
	if err != nil {
		return ActivityPage{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return ActivityPage{}, fmt.Errorf("hnweb: build request: %w", err)
	}
	httpReq.Header.Set("Accept", "text/html,application/xhtml+xml")
	httpReq.Header.Set("Cache-Control", "no-cache")
	httpReq.Header.Set("Pragma", "no-cache")
	httpReq.Header.Set("User-Agent", userAgent)
	if !s.addCookies(httpReq) && wantSignIn(httpReq.URL) {
		return ActivityPage{}, ErrSignedOut
	}
	resp, err := s.client.http.Do(httpReq)
	if err != nil {
		return ActivityPage{}, fmt.Errorf("hnweb: GET %s: %w", target, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return ActivityPage{}, fmt.Errorf("hnweb: read %s: %w", target, err)
	}
	if len(body) > maxResponseBytes {
		return ActivityPage{}, fmt.Errorf("hnweb: %s: response larger than %d bytes", target, maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ActivityPage{}, &HTTPError{URL: target, Status: resp.StatusCode}
	}
	return parseActivity(httpReq.URL, body, username, req.Kind, wantComments)
}

func wantSignIn(u *url.URL) bool {
	return u.Path == "/"+string(ActivityUpvoted)
}

// activityURL builds the first-page URL, or accepts the page's own next
// link after checking it stays on the same origin and list.
func (s *Session) activityURL(username string, req ActivityRequest, wantComments bool) (string, error) {
	if !validActivityKind(req.Kind) {
		return "", fmt.Errorf("hnweb: unknown activity list %q", req.Kind)
	}
	if req.More != "" {
		base, err := url.Parse(s.client.baseURL.String())
		if err != nil {
			return "", fmt.Errorf("hnweb: base URL: %w", err)
		}
		ref, err := url.Parse(req.More)
		if err != nil {
			return "", fmt.Errorf("hnweb: next link: %w", err)
		}
		next := base.ResolveReference(ref)
		if !sameOrigin(next, base) || next.Path != "/"+string(req.Kind) {
			return "", fmt.Errorf("hnweb: next link leaves the %s list", req.Kind)
		}
		q := next.Query()
		if q.Get("id") != username {
			return "", fmt.Errorf("hnweb: next link names another user")
		}
		if wantComments && req.Kind != ActivityThreads && q.Get("comments") != "t" {
			return "", fmt.Errorf("hnweb: next link leaves the comments list")
		}
		if !wantComments && q.Get("comments") == "t" {
			return "", fmt.Errorf("hnweb: next link leaves the submissions list")
		}
		return next.String(), nil
	}
	target, err := url.JoinPath(s.client.baseURL.String(), string(req.Kind))
	if err != nil {
		return "", fmt.Errorf("hnweb: build activity URL: %w", err)
	}
	u, err := url.Parse(target)
	if err != nil {
		return "", fmt.Errorf("hnweb: build activity URL: %w", err)
	}
	q := u.Query()
	q.Set("id", username)
	if req.Kind != ActivityThreads && req.Comments {
		q.Set("comments", "t")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func validActivityKind(kind ActivityKind) bool {
	switch kind {
	case ActivitySubmitted, ActivityThreads, ActivityUpvoted, ActivityFavorites:
		return true
	}
	return false
}

func parseActivity(pageURL *url.URL, body []byte, username string, kind ActivityKind, wantComments bool) (ActivityPage, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return ActivityPage{}, fmt.Errorf("hnweb: parse activity page: %w", err)
	}
	if isLoginPage(doc) {
		return ActivityPage{}, ErrSignedOut
	}
	if findDescendant(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "pagetop")
	}) == nil {
		return ActivityPage{}, errors.New("hnweb: activity page has no Hacker News header")
	}
	authorFilter := ""
	if kind == ActivityThreads {
		authorFilter = username
	}
	var items []ActivityItem
	walkNodes(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "tr" || !hasClass(n, "athing") {
			return
		}
		if wantComments {
			// HN adds comtr on /threads, but its favorites and upvoted
			// comment lists use a plain athing row. The comment parser
			// identifies them by their comhead and commtext.
			item, ok := parseActivityComment(pageURL, n)
			if !ok {
				return
			}
			if authorFilter != "" && item.By != authorFilter {
				return
			}
			items = append(items, item)
			return
		}
		if hasClass(n, "comtr") {
			return
		}
		if item, ok := parseActivityStory(pageURL, n); ok {
			items = append(items, item)
		}
	})

	page := ActivityPage{Items: items}
	if more := findDescendant(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "a" && hasClass(n, "morelink")
	}); more != nil {
		if href, ok := attr(more, "href"); ok {
			if next := activityMore(pageURL, href, username, kind, wantComments); next != "" {
				page.More = next
			}
		}
	}
	return page, nil
}

func isLoginPage(doc *html.Node) bool {
	acct, pw := false, false
	walkNodes(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "input" {
			return
		}
		switch attrValue(n, "name") {
		case "acct":
			acct = true
		case "pw":
			pw = true
		}
	})
	return acct && pw
}

// activityMore turns a page's next link into a relative URL, refusing
// anything off the requested list.
func activityMore(pageURL *url.URL, href, username string, kind ActivityKind, wantComments bool) string {
	ref, err := url.Parse(href)
	if err != nil {
		return ""
	}
	next := pageURL.ResolveReference(ref)
	if !sameOrigin(next, pageURL) || next.Path != "/"+string(kind) {
		return ""
	}
	q := next.Query()
	if q.Get("id") != username {
		return ""
	}
	if kind == ActivityThreads {
		if q.Get("comments") == "t" {
			return ""
		}
	} else if wantComments && q.Get("comments") != "t" {
		return ""
	} else if !wantComments && q.Get("comments") == "t" {
		return ""
	}
	return next.RequestURI()
}

func parseActivityStory(pageURL *url.URL, row *html.Node) (ActivityItem, bool) {
	id, ok := rowID(row)
	if !ok {
		return ActivityItem{}, false
	}
	titleline := findDescendant(row, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "titleline")
	})
	var titleLink *html.Node
	if titleline != nil {
		titleLink = findDescendant(titleline, func(n *html.Node) bool {
			return n.Type == html.ElementNode && n.Data == "a"
		})
	}
	if titleLink == nil {
		return ActivityItem{}, false
	}
	title := strings.TrimSpace(nodeText(titleLink))
	if title == "" {
		return ActivityItem{}, false
	}
	item := ActivityItem{ID: id, Title: title}
	if href, ok := attr(titleLink, "href"); ok {
		if raw := storyURL(pageURL, href, id); raw != "" {
			item.URL = raw
		}
	}
	subtext := storySubtext(row)
	if subtext == nil {
		return item, true
	}
	if score := findDescendant(subtext, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "score")
	}); score != nil {
		item.Score = leadingInt(nodeText(score))
	}
	walkLinks(subtext, func(link *html.Node) {
		href, _ := attr(link, "href")
		if u, ok := resolveLink(pageURL, href); ok && u.Path == "/user" {
			name := strings.TrimSpace(u.Query().Get("id"))
			if item.By == "" && validUsername(name) {
				item.By = name
			}
		}
		if commentCountLink(link) {
			if n := leadingInt(nodeText(link)); n > item.Descendants {
				item.Descendants = n
			}
		}
	})
	if age := findDescendant(subtext, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "age")
	}); age != nil {
		item.Time = activityTime(age)
	}
	return item, true
}

// storySubtext returns the subtext row that follows a story's athing row.
// Hacker News puts the score, author, age and comment count in a row of
// its own rather than inside the story row.
func storySubtext(row *html.Node) *html.Node {
	for sib := row.NextSibling; sib != nil; sib = sib.NextSibling {
		if sib.Type != html.ElementNode || sib.Data != "tr" {
			continue
		}
		if hasClass(sib, "athing") {
			return nil
		}
		if td := findDescendant(sib, func(n *html.Node) bool {
			return n.Type == html.ElementNode && n.Data == "td" && hasClass(n, "subtext")
		}); td != nil {
			return td
		}
	}
	return nil
}

func parseActivityComment(pageURL *url.URL, row *html.Node) (ActivityItem, bool) {
	id, ok := rowID(row)
	if !ok {
		return ActivityItem{}, false
	}
	comhead := findDescendant(row, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "comhead")
	})
	if comhead == nil {
		return ActivityItem{}, false
	}
	item := ActivityItem{ID: id, Comment: true}
	walkLinks(comhead, func(link *html.Node) {
		href, _ := attr(link, "href")
		if u, ok := resolveLink(pageURL, href); ok && u.Path == "/user" {
			name := strings.TrimSpace(u.Query().Get("id"))
			if item.By == "" && validUsername(name) {
				item.By = name
			}
		}
	})
	if item.By == "" {
		return ActivityItem{}, false
	}
	if age := findDescendant(comhead, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "age")
	}); age != nil {
		item.Time = activityTime(age)
	}
	onstory := findDescendant(comhead, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "onstory")
	})
	if onstory != nil {
		if link := findDescendant(onstory, func(n *html.Node) bool {
			return n.Type == html.ElementNode && n.Data == "a"
		}); link != nil {
			href, _ := attr(link, "href")
			if u, ok := resolveLink(pageURL, href); ok && u.Path == "/item" {
				item.StoryID, _ = strconv.Atoi(u.Query().Get("id"))
			}
			if title, ok := attr(link, "title"); ok && strings.TrimSpace(title) != "" {
				item.StoryTitle = strings.TrimSpace(title)
			} else {
				item.StoryTitle = strings.TrimSpace(nodeText(link))
			}
			if item.StoryID > 0 && item.StoryTitle == "" {
				item.StoryTitle = "Hacker News"
			}
		}
	}
	text := findDescendant(row, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "div" && hasClass(n, "commtext")
	})
	if text == nil {
		return ActivityItem{}, false
	}
	item.Text = innerHTML(text)
	if strings.TrimSpace(nodeText(text)) == "" {
		return ActivityItem{}, false
	}
	return item, true
}

func rowID(row *html.Node) (int, bool) {
	id, err := strconv.Atoi(attrValue(row, "id"))
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// storyURL returns the article URL. A link to the item itself is a self
// post, which has no URL for the app to open.
func storyURL(pageURL *url.URL, href string, id int) string {
	if href == "" {
		return ""
	}
	u, ok := resolveLink(pageURL, href)
	if !ok {
		return ""
	}
	if sameOrigin(u, pageURL) && u.Path == "/item" && u.Query().Get("id") == strconv.Itoa(id) {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

func resolveLink(pageURL *url.URL, href string) (*url.URL, bool) {
	if href == "" {
		return nil, false
	}
	ref, err := url.Parse(href)
	if err != nil {
		return nil, false
	}
	return pageURL.ResolveReference(ref), true
}

func commentCountLink(link *html.Node) bool {
	href, _ := attr(link, "href")
	if !strings.HasPrefix(href, "item?id=") {
		return false
	}
	text := strings.ToLower(strings.TrimSpace(nodeText(link)))
	return text == "discuss" || strings.Contains(text, "comment")
}

func activityTime(age *html.Node) int64 {
	if title, ok := attr(age, "title"); ok {
		if t, err := time.Parse("2006-01-02T15:04:05", title); err == nil {
			return t.Unix()
		}
	}
	return 0
}

func leadingInt(s string) int {
	s = strings.TrimSpace(s)
	end := 0
	for end < len(s) && unicode.IsDigit(rune(s[end])) {
		end++
	}
	if end == 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

func attrValue(n *html.Node, name string) string {
	v, _ := attr(n, name)
	return v
}

func findDescendant(n *html.Node, match func(*html.Node) bool) *html.Node {
	var found *html.Node
	walkNodes(n, func(node *html.Node) {
		if found == nil && match(node) {
			found = node
		}
	})
	return found
}

func walkNodes(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walkNodes(child, fn)
	}
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return b.String()
}

func innerHTML(n *html.Node) string {
	var b bytes.Buffer
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		_ = html.Render(&b, child)
	}
	return b.String()
}
