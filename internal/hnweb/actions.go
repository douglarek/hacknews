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

// ErrRateLimited reports that Hacker News refused an action because the
// account is acting too quickly.
var ErrRateLimited = errors.New("hnweb: rate limited")

// ItemActions are the vote and favorite actions Hacker News rendered for
// one story or comment, and the state those links show. The URLs are the
// website's own links, including any auth token it put there; callers must
// use them as given rather than building action URLs themselves.
type ItemActions struct {
	VoteUp, VoteUn       string
	VoteDown, VoteUndown string
	Favorite, Unfavorite string
	// FavoriteKnown is false when the page had no favorite link for the
	// item. Hacker News shows a comment's favorite link on the comment's
	// own page, not in a story's comment list, so callers may need to ask
	// for the comment's page before favoriting it.
	FavoriteKnown bool
	// ReplyKnown reports whether the page showed enough to tell whether
	// Hacker News offers a reply form or link for the item; Reply is true
	// when it does. A story's own page marks Reply when its top-level
	// comment form is present.
	Reply      bool
	ReplyKnown bool
	// Edit and Delete are the edit and delete-confirm links Hacker News
	// rendered for an item the session may change. They are empty when
	// the page offers neither.
	Edit   string
	Delete string
	// Flag and Unflag are Hacker News' flag controls for an item, when the
	// session's standing lets it flag. Hide and Unhide are the story hide
	// controls. The site renders only one state of each pair on a page.
	Flag, Unflag string
	Hide, Unhide string
}

// Voted reports whether the page shows an unvote link, which Hacker News
// renders for an item the session has voted on.
func (a ItemActions) Voted() bool { return a.VoteUn != "" }

// VoteURL is the link that changes the current vote: the unvote link when
// the item is already voted, otherwise the upvote link.
func (a ItemActions) VoteURL() string {
	if a.VoteUn != "" {
		return a.VoteUn
	}
	return a.VoteUp
}

// Favorited reports whether the page shows an unfavorite link.
func (a ItemActions) Favorited() bool { return a.Unfavorite != "" }

// FavoriteURL is the link that changes the current favorite state.
func (a ItemActions) FavoriteURL() string {
	if a.Unfavorite != "" {
		return a.Unfavorite
	}
	return a.Favorite
}

// HasVote reports whether the page had a vote action for the item.
func (a ItemActions) HasVote() bool { return a.VoteURL() != "" }

// Downvoted reports whether the page shows an undown link, which Hacker
// News renders for a comment the session has downvoted.
func (a ItemActions) Downvoted() bool { return a.VoteUndown != "" }

// DownvoteURL is the link that changes the comment's downvote state: the
// undown link when it is already downvoted, otherwise the downvote link.
func (a ItemActions) DownvoteURL() string {
	if a.VoteUndown != "" {
		return a.VoteUndown
	}
	return a.VoteDown
}

// HasDownvote reports whether the page had a downvote action for the item.
func (a ItemActions) HasDownvote() bool { return a.DownvoteURL() != "" }

// HasFavorite reports whether the page had a favorite action for the item.
func (a ItemActions) HasFavorite() bool { return a.FavoriteURL() != "" }

// Flagged reports whether the page shows an unflag link.
func (a ItemActions) Flagged() bool { return a.Unflag != "" }

// FlagURL is the link that changes the item's flag state.
func (a ItemActions) FlagURL() string {
	if a.Unflag != "" {
		return a.Unflag
	}
	return a.Flag
}

// HasFlag reports whether the page had a flag action for the item.
func (a ItemActions) HasFlag() bool { return a.FlagURL() != "" }

// Hidden reports whether the page shows an un-hide link.
func (a ItemActions) Hidden() bool { return a.Unhide != "" }

// HideURL is the link that changes the story's hidden state.
func (a ItemActions) HideURL() string {
	if a.Unhide != "" {
		return a.Unhide
	}
	return a.Hide
}

// HasHide reports whether the page had a hide action for the item.
func (a ItemActions) HasHide() bool { return a.HideURL() != "" }

// ItemActionStates reads the item page for one story or comment and returns
// the vote and favorite actions it renders for each item on that page. It
// returns ErrSignedOut when Hacker News shows the login page.
func (s *Session) ItemActionStates(ctx context.Context, itemID int) (map[int]ItemActions, error) {
	if itemID <= 0 {
		return nil, fmt.Errorf("hnweb: invalid item id %d", itemID)
	}
	target, err := url.JoinPath(s.client.baseURL.String(), "item")
	if err != nil {
		return nil, fmt.Errorf("hnweb: build item URL: %w", err)
	}
	u, err := url.Parse(target)
	if err != nil {
		return nil, fmt.Errorf("hnweb: build item URL: %w", err)
	}
	q := u.Query()
	q.Set("id", strconv.Itoa(itemID))
	u.RawQuery = q.Encode()

	body, pageURL, err := s.getPage(ctx, u.String(), "")
	if err != nil {
		return nil, err
	}
	states, ok, err := parseItemActions(pageURL, body)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("hnweb: item page has no Hacker News header")
	}
	return states, nil
}

// PerformAction follows one of the action links parsed from an item page.
// It returns the action states of the page Hacker News redirected to, when
// that page is a readable item page; otherwise it returns an empty map and
// success, and the caller can ask for the item page again to confirm what
// changed. Only same-origin vote, favorite, flag and hide links are accepted.
func (s *Session) PerformAction(ctx context.Context, link, referer string) (map[int]ItemActions, error) {
	target, err := s.actionURL(link)
	if err != nil {
		return nil, err
	}
	if referer != "" {
		ref, err := url.Parse(referer)
		if err != nil || !sameOrigin(ref, s.client.baseURL) {
			return nil, fmt.Errorf("hnweb: invalid action referer %q", referer)
		}
	}
	body, pageURL, err := s.getPage(ctx, target, referer)
	if err != nil {
		return nil, err
	}
	states, ok, err := parseItemActions(pageURL, body)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return states, nil
}

// actionURL validates an action link and resolves it against the site. It
// accepts only Hacker News' vote, favorite, flag and hide endpoints.
func (s *Session) actionURL(link string) (string, error) {
	base, err := url.Parse(s.client.baseURL.String())
	if err != nil {
		return "", fmt.Errorf("hnweb: base URL: %w", err)
	}
	ref, err := url.Parse(link)
	if err != nil {
		return "", fmt.Errorf("hnweb: action link: %w", err)
	}
	u := base.ResolveReference(ref)
	if !sameOrigin(u, base) {
		return "", errors.New("hnweb: action link leaves Hacker News")
	}
	switch u.Path {
	case "/vote", "/fave", "/flag", "/unflag", "/hide", "/unhide":
	default:
		return "", fmt.Errorf("hnweb: action link has unsupported path %q", u.Path)
	}
	id := u.Query().Get("id")
	if id == "" {
		id = u.Query().Get("for")
	}
	if n, err := strconv.Atoi(id); err != nil || n <= 0 {
		return "", errors.New("hnweb: action link has no item id")
	}
	if u.Path == "/vote" {
		// The site's own vote JavaScript sends js=t on the request; the
		// server-rendered href does not carry it. Keep the href's auth and
		// goto and add the same marker so the vote is applied.
		q := u.Query()
		if q.Get("js") == "" {
			q.Set("js", "t")
			u.RawQuery = q.Encode()
		}
	}
	return u.String(), nil
}

// getPage asks Hacker News for a page as the session's user. It is used by
// the item action and account action code, which need the website's own
// links and forms rather than the read-only API.
func (s *Session) getPage(ctx context.Context, target, referer string) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("hnweb: build request: %w", err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("User-Agent", userAgent)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if !s.addCookies(req) {
		return nil, nil, ErrSignedOut
	}
	resp, err := s.client.http.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("hnweb: GET %s: %w", target, err)
	}
	defer resp.Body.Close()
	finalURL := resp.Request.URL
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("hnweb: read %s: %w", target, err)
	}
	if len(body) > maxResponseBytes {
		return nil, nil, fmt.Errorf("hnweb: %s: response larger than %d bytes", target, maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, nil, &HTTPError{URL: target, Status: resp.StatusCode}
	}
	if isLoginPageBody(body) {
		return nil, nil, ErrSignedOut
	}
	if rateLimitedBody(body) {
		return nil, nil, ErrRateLimited
	}
	return body, finalURL, nil
}

// parseItemActions finds the vote and favorite links Hacker News rendered
// for each item. The links carry the site's own tokens, so they are kept
// exactly as served (resolved to the same-origin request URI).
func parseItemActions(pageURL *url.URL, body []byte) (map[int]ItemActions, bool, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, false, fmt.Errorf("hnweb: parse item page: %w", err)
	}
	if isLoginPage(doc) {
		return nil, false, ErrSignedOut
	}
	if findDescendant(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "pagetop")
	}) == nil {
		return nil, false, nil
	}
	states := make(map[int]ItemActions)
	walkNodes(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "a" {
			return
		}
		href, ok := attr(n, "href")
		if !ok {
			return
		}
		u, ok := resolveLink(pageURL, href)
		if !ok || !sameOrigin(u, pageURL) {
			return
		}
		switch u.Path {
		case "/vote":
			parseVoteLink(n, u, states)
		case "/fave":
			parseFavoriteLink(n, u, states)
		case "/flag", "/unflag":
			parseFlagLink(n, u, states)
		case "/hide", "/unhide":
			parseHideLink(n, u, states)
		case "/reply":
			if id, ok := actionItemID(u); ok {
				entry := states[id]
				entry.Reply = true
				entry.ReplyKnown = true
				states[id] = entry
			}
		case "/edit":
			if id, ok := actionItemID(u); ok {
				entry := states[id]
				entry.Edit = u.RequestURI()
				states[id] = entry
			}
		case "/delete-confirm":
			if id, ok := actionItemID(u); ok {
				entry := states[id]
				entry.Delete = u.RequestURI()
				states[id] = entry
			}
		}
	})
	if storyID, ok := actionItemID(pageURL); ok {
		entry := states[storyID]
		entry.ReplyKnown = true
		if _, found := findCommentForm(pageURL, body, storyID); found {
			entry.Reply = true
		}
		states[storyID] = entry
	}
	walkNodes(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "tr" ||
			!hasClass(n, "athing") || !hasClass(n, "comtr") {
			return
		}
		id, err := strconv.Atoi(attrValue(n, "id"))
		if err != nil || id <= 0 {
			return
		}
		entry := states[id]
		if !entry.ReplyKnown {
			entry.ReplyKnown = true
			states[id] = entry
		}
	})
	return states, true, nil
}

func parseVoteLink(anchor *html.Node, u *url.URL, states map[int]ItemActions) {
	id, ok := actionItemID(u)
	if !ok {
		return
	}
	how := strings.ToLower(u.Query().Get("how"))
	if how == "" {
		how = strings.ToLower(u.Query().Get("dir"))
	}
	if how == "" {
		anchorID := strings.ToLower(attrValue(anchor, "id"))
		switch {
		case strings.HasPrefix(anchorID, "un_"):
			how = "un"
		case strings.HasPrefix(anchorID, "up_"):
			how = "up"
		case strings.HasPrefix(anchorID, "down_"):
			how = "down"
		}
	}
	entry := states[id]
	switch how {
	case "up":
		entry.VoteUp = u.RequestURI()
	case "down":
		entry.VoteDown = u.RequestURI()
	case "undown":
		entry.VoteUndown = u.RequestURI()
	case "un":
		// Hacker News uses how=un for both an upvote and a downvote's
		// undo link; the link text says which one it undoes.
		if strings.Contains(compactActionText(nodeText(anchor)), "undown") {
			entry.VoteUndown = u.RequestURI()
		} else {
			entry.VoteUn = u.RequestURI()
		}
	default:
		return
	}
	states[id] = entry
}

func parseFavoriteLink(anchor *html.Node, u *url.URL, states map[int]ItemActions) {
	id, ok := actionItemID(u)
	if !ok {
		return
	}
	entry := states[id]
	entry.FavoriteKnown = true
	how := strings.ToLower(u.Query().Get("how"))
	if how == "" {
		how = strings.ToLower(u.Query().Get("dir"))
	}
	un := strings.ToLower(u.Query().Get("un"))
	text := strings.ToLower(strings.TrimSpace(nodeText(anchor)))
	anchorID := strings.ToLower(attrValue(anchor, "id"))
	// Hacker News writes the reverse link as "un-favorite" in some places.
	// Compare the words without separators so both spellings count.
	compactText := compactActionText(text)
	compactID := compactActionText(anchorID)
	unfavorite := un == "t" || un == "1" || un == "true" ||
		strings.HasPrefix(how, "un") ||
		strings.Contains(compactID, "unfave") ||
		strings.Contains(compactText, "unfavorite")
	if unfavorite {
		entry.Unfavorite = u.RequestURI()
	} else {
		entry.Favorite = u.RequestURI()
	}
	states[id] = entry
}

func parseFlagLink(anchor *html.Node, u *url.URL, states map[int]ItemActions) {
	id, ok := actionItemID(u)
	if !ok {
		return
	}
	entry := states[id]
	text := compactActionText(nodeText(anchor))
	unflag := u.Path == "/unflag" || queryUnset(u) || strings.Contains(text, "unflag")
	if unflag {
		entry.Unflag = u.RequestURI()
	} else {
		entry.Flag = u.RequestURI()
	}
	states[id] = entry
}

func parseHideLink(anchor *html.Node, u *url.URL, states map[int]ItemActions) {
	id, ok := actionItemID(u)
	if !ok {
		return
	}
	entry := states[id]
	text := compactActionText(nodeText(anchor))
	unhide := u.Path == "/unhide" || queryUnset(u) || strings.Contains(text, "unhide")
	if unhide {
		entry.Unhide = u.RequestURI()
	} else {
		entry.Hide = u.RequestURI()
	}
	states[id] = entry
}

func queryUnset(u *url.URL) bool {
	un := strings.ToLower(strings.TrimSpace(u.Query().Get("un")))
	return un == "t" || un == "1" || un == "true"
}

func compactActionText(s string) string {
	return strings.NewReplacer("-", "", " ", "", "_", "").Replace(strings.ToLower(strings.TrimSpace(s)))
}

func actionItemID(u *url.URL) (int, bool) {
	q := u.Query()
	raw := q.Get("id")
	if raw == "" {
		raw = q.Get("for")
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func isLoginPageBody(body []byte) bool {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return false
	}
	return isLoginPage(doc)
}

func rateLimitedBody(body []byte) bool {
	s := strings.ToLower(string(body))
	return strings.Contains(s, "not able to serve your requests this quickly") ||
		strings.Contains(s, "you are posting too fast") ||
		strings.Contains(s, "you're posting too fast") ||
		strings.Contains(s, "you are submitting too fast") ||
		strings.Contains(s, "you're submitting too fast")
}
