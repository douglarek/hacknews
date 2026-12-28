package hn

import (
	"net/url"
	"strconv"
	"strings"
)

// ItemLink is what a Hacker News item link names: the item page and, when
// the link anchors a comment of that page, the comment.
type ItemLink struct {
	Item    int
	Comment int
}

// ParseItemURL parses a link to an item page on Hacker News, the kind
// readers meet in comments and self posts:
//
//	https://news.ycombinator.com/item?id=42923870
//	https://news.ycombinator.com/item?id=42923870#42924000
//
// An anchor that names a comment of the page (a numeric fragment other than
// the item itself) is returned as Comment. Links to other Hacker News pages
// (users, lists) and to other sites are not item links.
func ParseItemURL(raw string) (ItemLink, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ItemLink{}, false
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return ItemLink{}, false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host != "news.ycombinator.com" && host != "www.news.ycombinator.com" {
		return ItemLink{}, false
	}
	if u.Path != "/item" && u.Path != "/item/" {
		return ItemLink{}, false
	}
	item, ok := positiveID(u.Query().Get("id"))
	if !ok {
		return ItemLink{}, false
	}
	out := ItemLink{Item: item}
	if comment, ok := positiveID(u.Fragment); ok && comment != item {
		out.Comment = comment
	}
	return out, true
}

// positiveID reads an item id: digits only, greater than zero. Signs,
// spaces and fractions are not ids, even when strconv would accept them.
func positiveID(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}
