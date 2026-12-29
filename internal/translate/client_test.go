package translate

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTargetLanguage(t *testing.T) {
	for _, tc := range []struct {
		locale string
		want   string
	}{
		{"", "en"},
		{"en-US", "en"},
		{"zh-Hans", "zh-Hans"},
		{"zh-CN", "zh-Hans"},
		{"zh-Hant", "zh-Hant"},
		{"zh-TW", "zh-Hant"},
		{"zh_hk", "zh-Hant"},
		{"ja-JP", "ja"},
		{"und", "en"},
		{"C", "en"},
	} {
		if got := TargetLanguage(tc.locale); got != tc.want {
			t.Errorf("TargetLanguage(%q) = %q, want %q", tc.locale, got, tc.want)
		}
	}
}

type stubProvider struct {
	name         string
	translations []string
	source       string
	err          error
	calls        atomic.Int32
	mu           sync.Mutex
	seen         [][]string
	seenTarget   string
	block        <-chan struct{}
	entered      chan<- struct{}
}

func (p *stubProvider) Name() string { return p.name }

func (p *stubProvider) Translate(ctx context.Context, segments []string, target string) ([]string, string, error) {
	p.calls.Add(1)
	p.mu.Lock()
	p.seen = append(p.seen, slices.Clone(segments))
	p.seenTarget = target
	p.mu.Unlock()
	if p.entered != nil {
		p.entered <- struct{}{}
	}
	if p.block != nil {
		select {
		case <-p.block:
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
	}
	if p.err != nil {
		return nil, "", p.err
	}
	out := p.translations
	if out == nil {
		out = make([]string, len(segments))
		for i, segment := range segments {
			out[i] = "[" + segment + "]"
		}
	}
	return out, p.source, nil
}

func TestClientCachesByContentAndTarget(t *testing.T) {
	provider := &stubProvider{name: ProviderMicrosoft, source: "en"}
	client := newClient(provider)
	segments := []string{"Hello", "  ", "World"}
	result, err := client.Translate(context.Background(), segments, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"[Hello]", "  ", "[World]"}; !slices.Equal(result.Segments, want) {
		t.Errorf("segments = %q, want %q", result.Segments, want)
	}
	if result.SourceLanguage != "en" || result.Provider != ProviderMicrosoft {
		t.Errorf("result = %+v", result)
	}
	provider.mu.Lock()
	seen := slices.Clone(provider.seen)
	provider.mu.Unlock()
	if len(seen) != 1 || !slices.Equal(seen[0], []string{"Hello", "World"}) {
		t.Errorf("provider saw %q, want only the non-blank segments", seen)
	}
	if got := provider.calls.Load(); got != 1 {
		t.Errorf("provider calls = %d, want 1", got)
	}

	// A repeated request is served from the cache; changing the returned
	// slice must not change what the next caller gets.
	result.Segments[0] = "changed"
	again, err := client.Translate(context.Background(), segments, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if again.Segments[0] != "[Hello]" {
		t.Errorf("cached result = %q", again.Segments)
	}
	if got := provider.calls.Load(); got != 1 {
		t.Errorf("provider calls after cache hit = %d, want 1", got)
	}

	// Another target is another cache entry.
	if _, err := client.Translate(context.Background(), segments, "en"); err != nil {
		t.Fatal(err)
	}
	if got := provider.calls.Load(); got != 2 {
		t.Errorf("provider calls after new target = %d, want 2", got)
	}
}

func TestClientFallsBackAndCachesTheFallback(t *testing.T) {
	firstErr := errors.New("first unavailable")
	secondErr := errors.New("second unavailable")
	first := &stubProvider{name: ProviderMicrosoft, err: firstErr}
	second := &stubProvider{name: ProviderGoogle, source: "en"}
	client := newClient(first, second)
	result, err := client.Translate(context.Background(), []string{"Hello"}, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider != ProviderGoogle || result.Segments[0] != "[Hello]" {
		t.Errorf("result = %+v", result)
	}
	if first.calls.Load() != 1 || second.calls.Load() != 1 {
		t.Errorf("calls = %d/%d, want 1/1", first.calls.Load(), second.calls.Load())
	}
	if _, err := client.Translate(context.Background(), []string{"Hello"}, "zh-Hans"); err != nil {
		t.Fatal(err)
	}
	if first.calls.Load() != 1 || second.calls.Load() != 1 {
		t.Errorf("cache hit called providers: %d/%d", first.calls.Load(), second.calls.Load())
	}

	failing := newClient(
		&stubProvider{name: ProviderMicrosoft, err: firstErr},
		&stubProvider{name: ProviderGoogle, err: secondErr},
	)
	if _, err := failing.Translate(context.Background(), []string{"Hello"}, "zh-Hans"); !errors.Is(err, firstErr) || !errors.Is(err, secondErr) {
		t.Errorf("combined error = %v, want both provider errors", err)
	}
}

func TestClientRejectsShortProviderResponseAndFallsBack(t *testing.T) {
	short := &stubProvider{name: ProviderMicrosoft, translations: []string{"only one"}}
	second := &stubProvider{name: ProviderGoogle}
	result, err := newClient(short, second).Translate(context.Background(), []string{"One", "Two"}, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider != ProviderGoogle || len(result.Segments) != 2 {
		t.Errorf("result = %+v", result)
	}
	if short.calls.Load() != 1 || second.calls.Load() != 1 {
		t.Errorf("calls = %d/%d, want 1/1", short.calls.Load(), second.calls.Load())
	}
}

func TestClientLimitsConcurrentTranslations(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	provider := &stubProvider{name: ProviderMicrosoft, block: release, entered: entered}
	client := newClient(provider)
	client.slots = make(chan struct{}, 1)
	var wg sync.WaitGroup
	wg.Go(func() {
		if _, err := client.Translate(context.Background(), []string{"One"}, "zh-Hans"); err != nil {
			t.Errorf("first translation: %v", err)
		}
	})
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first translation did not start")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := client.Translate(ctx, []string{"Two"}, "zh-Hans"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("second translation = %v, want deadline exceeded while the only slot is held", err)
	}
	close(release)
	wg.Wait()
	if got := provider.calls.Load(); got != 1 {
		t.Errorf("provider calls = %d, want 1 while the second was waiting", got)
	}
}

func TestClientWhitespaceOnlyNeedsNoProvider(t *testing.T) {
	provider := &stubProvider{name: ProviderMicrosoft}
	client := newClient(provider)
	result, err := client.Translate(context.Background(), []string{" ", "\t"}, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Segments) != 2 || strings.TrimSpace(strings.Join(result.Segments, "")) != "" {
		t.Errorf("result = %+v", result)
	}
	if provider.calls.Load() != 0 {
		t.Errorf("provider calls = %d, want 0", provider.calls.Load())
	}
}
