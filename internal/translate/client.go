// Package translate turns groups of plain text segments into another language
// through the free web endpoints that translation front ends use.
//
// The endpoints are undocumented and may change or rate-limit a client, so
// callers get a cache, a bounded number of requests in flight, and a provider
// fallback. They are not a replacement for a keyed, supported translation API.
package translate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// ProviderMicrosoft is the batch endpoint used by Edge's translation
	// front end. It takes a JSON array and echoes one result per input.
	ProviderMicrosoft = "microsoft"
	// ProviderGoogle is the HTML endpoint used by Google's translation
	// front end. It lacks a batch form, so one request carries one segment.
	ProviderGoogle = "google"

	defaultConcurrency = 3
	providerTimeout    = 10 * time.Second
)

// Result is a translated group of segments. Segments keep the order and length
// of the inputs; SourceLanguage is the endpoint's detected language code, or
// empty when the provider did not report one.
type Result struct {
	Segments       []string
	SourceLanguage string
	Provider       string
}

// Provider translates plain text segments into target, which is a canonical
// target from TargetLanguage. It returns one translation per segment and the
// source language code when known.
type Provider interface {
	Name() string
	Translate(ctx context.Context, segments []string, target string) (translations []string, sourceLanguage string, err error)
}

// Client translates segment groups with an ordered list of providers and
// remembers successful results for the rest of the process. Its zero value is
// not usable; use NewClient.
type Client struct {
	providers []Provider
	slots     chan struct{}

	mu    sync.Mutex
	cache map[string]Result
}

// NewClient returns a client that tries Microsoft first and falls back to
// Google. A nil HTTP client creates one with the provider timeout.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: providerTimeout}
	}
	return newClient(
		&microsoftProvider{http: httpClient, url: microsoftTranslateURL},
		&googleProvider{http: httpClient, url: googleTranslateURL, apiKey: googleTranslateAPIKey},
	)
}

func newClient(providers ...Provider) *Client {
	return &Client{
		providers: providers,
		slots:     make(chan struct{}, defaultConcurrency),
		cache:     make(map[string]Result),
	}
}

// Translate translates segments into target. Whitespace-only segments stay as
// they are and are not sent to a provider. A result already in the cache costs
// no request.
func (c *Client) Translate(ctx context.Context, segments []string, target string) (Result, error) {
	if c == nil {
		return Result{}, errors.New("translate: nil client")
	}
	target = TargetLanguage(target)
	active := make([]int, 0, len(segments))
	request := make([]string, 0, len(segments))
	for i, segment := range segments {
		if strings.TrimSpace(segment) == "" {
			continue
		}
		active = append(active, i)
		request = append(request, segment)
	}
	if len(request) == 0 {
		return Result{Segments: slices.Clone(segments)}, nil
	}
	key := cacheKey(target, segments)
	if result, ok := c.cached(key); ok {
		return result, nil
	}
	if err := c.acquire(ctx); err != nil {
		return Result{}, err
	}
	defer func() { <-c.slots }()
	// Another request for the same group may have finished while this one
	// waited for a slot.
	if result, ok := c.cached(key); ok {
		return result, nil
	}

	var errs []error
	for _, provider := range c.providers {
		if provider == nil {
			continue
		}
		attemptCtx, cancel := context.WithTimeout(ctx, providerTimeout)
		translations, source, err := provider.Translate(attemptCtx, request, target)
		cancel()
		if err == nil && len(translations) != len(request) {
			err = fmt.Errorf("got %d translations for %d segments", len(translations), len(request))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", provider.Name(), err))
			if ctx.Err() != nil {
				return Result{}, errors.Join(errs...)
			}
			continue
		}
		result := Result{
			Segments:       slices.Clone(segments),
			SourceLanguage: source,
			Provider:       provider.Name(),
		}
		for i, segment := range active {
			result.Segments[segment] = translations[i]
		}
		c.mu.Lock()
		c.cache[key] = cloneResult(result)
		c.mu.Unlock()
		return result, nil
	}
	if len(errs) == 0 {
		errs = append(errs, errors.New("no translation providers configured"))
	}
	return Result{}, errors.Join(errs...)
}

func (c *Client) cached(key string) (Result, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, ok := c.cache[key]
	if !ok {
		return Result{}, false
	}
	return cloneResult(result), true
}

func (c *Client) acquire(ctx context.Context) error {
	select {
	case c.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func cloneResult(result Result) Result {
	result.Segments = slices.Clone(result.Segments)
	return result
}

// cacheKey separates the target and every segment with a length prefix so two
// different groups cannot serialize to the same bytes.
func cacheKey(target string, segments []string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s", len(target), target)
	for _, segment := range segments {
		fmt.Fprintf(h, "%d:%s", len(segment), segment)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// TargetLanguage maps an interface locale to the canonical language to
// translate into. Chinese keeps its script; other locales use their base
// language. An empty or unusable locale falls back to English.
func TargetLanguage(locale string) string {
	locale = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(locale, "_", "-")))
	if locale == "" {
		return "en"
	}
	parts := strings.Split(locale, "-")
	base := parts[0]
	if len(base) < 2 || len(base) > 3 {
		return "en"
	}
	if base == "und" {
		return "en"
	}
	if base == "zh" {
		for _, part := range parts[1:] {
			switch part {
			case "hant", "tw", "hk", "mo":
				return "zh-Hant"
			}
		}
		return "zh-Hans"
	}
	return base
}

func googleTarget(target string) string {
	switch target {
	case "zh-Hans":
		return "zh-CN"
	case "zh-Hant":
		return "zh-TW"
	default:
		return target
	}
}
