package hnweb

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// ErrStoryNotSubmitted reports that Hacker News answered the submit request
// without accepting the story.
var ErrStoryNotSubmitted = errors.New("hnweb: story was not submitted")

// SubmittedStory is the story Hacker News accepted through its web submit
// form. ID is zero when the story was accepted but its row was not found on
// the page Hacker News redirected to; the caller can refresh its list.
type SubmittedStory struct {
	ID          int
	Title       string
	URL         string
	By          string
	Time        int64
	Score       int
	Descendants int
}

// SubmitStory submits a story through Hacker News' own web form. Hacker News
// has no write endpoint in its API, so this reads the fresh /submit form
// (with its fnid token), replaces the title, url and text fields, and posts
// to the form's own action. A successful submission redirects to /newest;
// anything else is reported as ErrStoryNotSubmitted.
func (s *Session) SubmitStory(ctx context.Context, title, link, text string) (SubmittedStory, error) {
	title = strings.TrimSpace(title)
	link = strings.TrimSpace(link)
	if title == "" || (link == "" && strings.TrimSpace(text) == "") {
		return SubmittedStory{}, ErrStoryNotSubmitted
	}
	target, err := s.urlForPath("submit", nil)
	if err != nil {
		return SubmittedStory{}, err
	}
	body, pageURL, err := s.getPage(ctx, target, "")
	if err != nil {
		return SubmittedStory{}, err
	}
	form, ok := findForm(pageURL, body, "/r", func(form commentForm) bool {
		return form.fields.Has("fnid") && form.fields.Has("title") &&
			form.fields.Has("url") && form.textName != ""
	})
	if !ok {
		return SubmittedStory{}, ErrStoryNotSubmitted
	}
	values := form.fields.Clone()
	values.Set("title", title)
	values.Set("url", link)
	values.Set(form.textName, textareaText(text))
	body, finalURL, err := s.postForm(ctx, form, values)
	if err != nil {
		return SubmittedStory{}, err
	}
	if finalURL == nil || finalURL.Path != "/newest" {
		return SubmittedStory{}, ErrStoryNotSubmitted
	}
	if item, ok := submittedStoryFromNewest(finalURL, body, title); ok {
		return SubmittedStory{
			ID:          item.ID,
			Title:       item.Title,
			URL:         item.URL,
			By:          item.By,
			Time:        item.Time,
			Score:       item.Score,
			Descendants: item.Descendants,
		}, nil
	}
	// The story was accepted, but HN may have served a /newest page that
	// predates it. The app can still refresh its submissions list.
	return SubmittedStory{}, nil
}

// submittedStoryFromNewest finds the submitted story's row on the page HN
// redirected to. Hacker News may capitalize or lightly rewrite a title when
// it stores it, so the comparison ignores case. When a title repeats, the
// newest occurrence is the one just submitted.
func submittedStoryFromNewest(pageURL *url.URL, body []byte, title string) (ActivityItem, bool) {
	page, err := parseActivity(pageURL, body, "", ActivitySubmitted, false)
	if err != nil {
		return ActivityItem{}, false
	}
	var (
		found ActivityItem
		ok    bool
	)
	for _, item := range page.Items {
		if !strings.EqualFold(strings.TrimSpace(item.Title), title) {
			continue
		}
		if !ok || item.Time > found.Time {
			found = item
			ok = true
		}
	}
	return found, ok
}
