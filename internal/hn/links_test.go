package hn

import "testing"

func TestParseItemURL(t *testing.T) {
	tests := []struct {
		raw  string
		want ItemLink
		ok   bool
	}{
		{"https://news.ycombinator.com/item?id=42923870", ItemLink{Item: 42923870}, true},
		{"http://news.ycombinator.com/item?id=1", ItemLink{Item: 1}, true},
		{"https://www.news.ycombinator.com/item?id=42", ItemLink{Item: 42}, true},
		{"https://news.ycombinator.com/item/?id=42", ItemLink{Item: 42}, true},
		{"HTTPS://NEWS.YCOMBINATOR.COM/item?id=42", ItemLink{Item: 42}, true},
		{"https://news.ycombinator.com/item?id=42923870#42924000", ItemLink{Item: 42923870, Comment: 42924000}, true},
		{"https://news.ycombinator.com/item?id=42&p=2", ItemLink{Item: 42}, true},
		{"https://news.ycombinator.com/item?id=42#42", ItemLink{Item: 42}, true},
		{"https://news.ycombinator.com/item?id=42#comments", ItemLink{Item: 42}, true},
		{"  https://news.ycombinator.com/item?id=42  ", ItemLink{Item: 42}, true},

		{"https://news.ycombinator.com/user?id=pg", ItemLink{}, false},
		{"https://news.ycombinator.com/news", ItemLink{}, false},
		{"https://news.ycombinator.com/", ItemLink{}, false},
		{"https://example.com/item?id=42", ItemLink{}, false},
		{"https://news.ycombinator.com.evil.example/item?id=42", ItemLink{}, false},
		{"https://news.ycombinator.com/item", ItemLink{}, false},
		{"https://news.ycombinator.com/item?id=", ItemLink{}, false},
		{"https://news.ycombinator.com/item?id=0", ItemLink{}, false},
		{"https://news.ycombinator.com/item?id=-7", ItemLink{}, false},
		{"https://news.ycombinator.com/item?id=%2B7", ItemLink{}, false},
		{"https://news.ycombinator.com/item?id=abc", ItemLink{}, false},
		{"ftp://news.ycombinator.com/item?id=42", ItemLink{}, false},
		{"javascript:alert(1)//news.ycombinator.com/item?id=42", ItemLink{}, false},
		{"news.ycombinator.com/item?id=42", ItemLink{}, false},
		{"", ItemLink{}, false},
	}
	for _, tt := range tests {
		got, ok := ParseItemURL(tt.raw)
		if ok != tt.ok || got != tt.want {
			t.Errorf("ParseItemURL(%q) = %+v, %v; want %+v, %v", tt.raw, got, ok, tt.want, tt.ok)
		}
	}
}
