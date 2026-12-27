package hn

import (
	"testing"
)

func TestDomain(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://www.getdropbox.com/screencast", "getdropbox.com"},
		{"http://news.ycombinator.com/item?id=1", "news.ycombinator.com"},
		{"https://example.com:8443/a", "example.com"},
		{"", ""},
		{"not a url", ""},
	}
	for _, tt := range tests {
		if got := (Item{URL: tt.url}).Domain(); got != tt.want {
			t.Errorf("Domain(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}
}

func TestHackerNewsURL(t *testing.T) {
	if got := (Item{ID: 8863}).HackerNewsURL(); got != "https://news.ycombinator.com/item?id=8863" {
		t.Errorf("HackerNewsURL = %q", got)
	}
}
