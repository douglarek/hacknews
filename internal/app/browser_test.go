package app

import "testing"

func TestHTTPSBrowserTarget(t *testing.T) {
	tests := []struct {
		raw  string
		url  string
		host string
		ok   bool
	}{
		{"https://example.com", "https://example.com", "example.com", true},
		{" https://example.com/a?b=1#c ", "https://example.com/a?b=1#c", "example.com", true},
		{"https://example.com:8443/a", "https://example.com:8443/a", "example.com:8443", true},
		{"http://example.com/a", "", "", false},
		{"https://user@example.com/a", "", "", false},
		{"https://", "", "", false},
		{"javascript:alert(1)", "", "", false},
		{"ftp://example.com/a", "", "", false},
	}
	for _, tt := range tests {
		target, ok := httpsBrowserTarget(tt.raw)
		if target.URL != tt.url || target.Host != tt.host || ok != tt.ok {
			t.Errorf("httpsBrowserTarget(%q) = %q, %q, %v; want %q, %q, %v",
				tt.raw, target.URL, target.Host, ok, tt.url, tt.host, tt.ok)
		}
	}
}
