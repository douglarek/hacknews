// Package hn is a small client for the official Hacker News API.
//
// The API is documented at https://github.com/HackerNews/API. It is
// read-only: every story and comment is its own JSON document, which is
// why the app loads them lazily instead of downloading a whole thread.
package hn

import (
	"net/url"
	"strconv"
	"strings"
)

// Feed names one of the lists the API serves.
type Feed string

const (
	FeedTop  Feed = "topstories"
	FeedNew  Feed = "newstories"
	FeedBest Feed = "beststories"
	FeedAsk  Feed = "askstories"
	FeedShow Feed = "showstories"
	FeedJob  Feed = "jobstories"
)

// Item is a story, comment, job, poll or poll option.
//
// A comment is returned by the API on its own, with its direct children in
// Kids. There is no endpoint for a subtree, so clients walk Kids from the
// story down and fetch each comment as it becomes visible.
type Item struct {
	ID          int    `json:"id"`
	Deleted     bool   `json:"deleted,omitempty"`
	Type        string `json:"type,omitempty"`
	By          string `json:"by,omitempty"`
	Time        int64  `json:"time,omitempty"`
	Text        string `json:"text,omitempty"`
	Dead        bool   `json:"dead,omitempty"`
	Parent      int    `json:"parent,omitempty"`
	Poll        int    `json:"poll,omitempty"`
	Kids        []int  `json:"kids,omitempty"`
	URL         string `json:"url,omitempty"`
	Score       int    `json:"score,omitempty"`
	Title       string `json:"title,omitempty"`
	Descendants int    `json:"descendants,omitempty"`
}

// User is a public Hacker News profile.
type User struct {
	ID        string `json:"id"`
	Created   int64  `json:"created,omitempty"`
	Karma     int    `json:"karma,omitempty"`
	About     string `json:"about,omitempty"`
	Submitted []int  `json:"submitted,omitempty"`
}

// HasText reports whether the body carries anything beyond markup. The API
// returns HTML in Text for stories with self text and for comments.
func (it Item) HasText() bool { return strings.TrimSpace(it.Text) != "" }

// Domain returns the article's host without a leading "www.". Self posts
// and malformed URLs have no domain.
func (it Item) Domain() string {
	if it.URL == "" {
		return ""
	}
	u, err := url.Parse(it.URL)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	return host
}

// HackerNewsURL returns the item's page on news.ycombinator.com.
func (it Item) HackerNewsURL() string {
	return "https://news.ycombinator.com/item?id=" + strconv.Itoa(it.ID)
}
