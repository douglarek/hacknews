package translate

import "testing"

func TestNeedsTranslation(t *testing.T) {
	for _, tt := range []struct {
		name     string
		target   string
		segments []string
		want     bool
	}{
		{"Chinese target, English", "zh-Hans", []string{"Show HN: A native app"}, true},
		{"Chinese target, Chinese", "zh-Hans", []string{"我用 Go 写了一个客户端"}, false},
		{"Chinese target, mostly Chinese with English", "zh-Hans", []string{"Show HN: 我用 Go 写了一个 Hacker News 客户端"}, false},
		{"Chinese target, Japanese", "zh-Hans", []string{"新しいコメントです"}, true},
		{"Chinese target, Korean", "zh-Hans", []string{"한국어 댓글"}, true},
		{"Chinese target, Russian", "zh-Hans", []string{"Привет"}, true},
		{"Traditional Chinese target, Chinese", "zh-Hant", []string{"我用 Go 写了一个客户端"}, false},
		{"English target, English", "en", []string{"Hello world"}, false},
		{"English target, Chinese", "en", []string{"你好世界"}, true},
		{"English target, Japanese", "en", []string{"こんにちは"}, true},
		{"English target, mostly English with Chinese", "en", []string{"Hello world 你好"}, false},
		{"English target, mostly Chinese with English", "en", []string{"我用 Go 写了一个客户端"}, true},
		{"English target, French", "en", []string{"Bonjour le monde"}, false},
		{"Japanese target, Japanese", "ja", []string{"こんにちは世界"}, false},
		{"Japanese target, Chinese", "ja", []string{"你好世界"}, true},
		{"Korean target, Korean", "ko", []string{"안녕하세요"}, false},
		{"Korean target, English", "ko", []string{"Hello"}, true},
		{"Latin target, Chinese", "fr", []string{"你好世界"}, true},
		{"Latin target, French", "fr", []string{"Bonjour"}, false},
		{"No letters", "zh-Hans", []string{"123 !?"}, false},
		{"Empty", "zh-Hans", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := NeedsTranslation(tt.target, tt.segments); got != tt.want {
				t.Errorf("NeedsTranslation(%q, %q) = %v, want %v", tt.target, tt.segments, got, tt.want)
			}
		})
	}
}
