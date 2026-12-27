package hn

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is the root of the official Hacker News API.
const DefaultBaseURL = "https://hacker-news.firebaseio.com/v0"

const (
	userAgent        = "Hacknews/0.1 (+https://github.com/douglarek/hacknews)"
	maxResponseBytes = 4 << 20 // an item or a list of 500 ids is far smaller
)

// ErrNotFound reports an id the API answered with JSON null.
var ErrNotFound = errors.New("hn: not found")

// HTTPError is a non-2xx answer from the API.
type HTTPError struct {
	URL     string
	Status  int
	Snippet string
}

func (e *HTTPError) Error() string {
	if e.Snippet == "" {
		return fmt.Sprintf("hn: %s: HTTP %d", e.URL, e.Status)
	}
	return fmt.Sprintf("hn: %s: HTTP %d: %s", e.URL, e.Status, e.Snippet)
}

// Config configures a Client. The zero value selects production defaults:
// the official endpoint, eight parallel requests, two attempts per request,
// and in-memory caches with a short lifetime. Zero TTLs use the defaults;
// negative TTLs disable that cache.
type Config struct {
	BaseURL       string
	HTTPClient    *http.Client
	FeedTTL       time.Duration
	ItemTTL       time.Duration
	UserTTL       time.Duration
	MaxConcurrent int
	MaxAttempts   int
	RetryDelay    time.Duration
	Now           func() time.Time
}

// Client talks to the official Hacker News API.
//
// It is safe for concurrent use. Requests that ask for the same document at
// the same time share one HTTP request, and successful answers are cached in
// memory so moving back and forth through a thread does not refetch it.
// Fresh variants bypass the cache for pull-to-refresh.
type Client struct {
	baseURL     string
	http        *http.Client
	feedTTL     time.Duration
	itemTTL     time.Duration
	userTTL     time.Duration
	maxAttempts int
	retryDelay  time.Duration
	now         func() time.Time

	sem chan struct{}

	mu       sync.Mutex
	cache    map[cacheKey]cacheEntry
	inflight map[cacheKey]*flight
}

type cacheKind uint8

const (
	cacheFeed cacheKind = iota + 1
	cacheItem
	cacheUser
)

type cacheKey struct {
	kind cacheKind
	id   string
}

type cacheEntry struct {
	data    []byte
	expires time.Time
}

type flight struct {
	done chan struct{}
	data []byte
	err  error
}

// NewClient builds a Client, rejecting a malformed base URL.
func NewClient(cfg Config) (*Client, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("hn: invalid base URL %q", cfg.BaseURL)
	}
	client := cfg.HTTPClient
	if client == nil {
		client = defaultHTTPClient()
	}
	ttl := func(d, fallback time.Duration) time.Duration {
		if d == 0 {
			return fallback
		}
		return d
	}
	maxConcurrent := max(cmp.Or(cfg.MaxConcurrent, 8), 1)
	c := &Client{
		baseURL:     base,
		http:        client,
		feedTTL:     ttl(cfg.FeedTTL, 2*time.Minute),
		itemTTL:     ttl(cfg.ItemTTL, 10*time.Minute),
		userTTL:     ttl(cfg.UserTTL, 10*time.Minute),
		maxAttempts: cmp.Or(cfg.MaxAttempts, 2),
		retryDelay:  cfg.RetryDelay,
		now:         cfg.Now,
		sem:         make(chan struct{}, maxConcurrent),
		cache:       make(map[cacheKey]cacheEntry),
		inflight:    make(map[cacheKey]*flight),
	}
	if c.maxAttempts < 1 {
		c.maxAttempts = 1
	}
	if c.retryDelay == 0 {
		c.retryDelay = 200 * time.Millisecond
	}
	if c.now == nil {
		c.now = time.Now
	}
	return c, nil
}

func defaultHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 8
	transport.IdleConnTimeout = 90 * time.Second
	return &http.Client{Transport: transport, Timeout: 15 * time.Second}
}

// Feed returns the ids of a story list, in the API's order.
func (c *Client) Feed(ctx context.Context, feed Feed) ([]int, error) {
	return c.feed(ctx, feed, false)
}

// FeedFresh is Feed without reading or joining the cache.
func (c *Client) FeedFresh(ctx context.Context, feed Feed) ([]int, error) {
	return c.feed(ctx, feed, true)
}

func (c *Client) feed(ctx context.Context, feed Feed, fresh bool) ([]int, error) {
	if !validFeed(feed) {
		return nil, fmt.Errorf("hn: unknown feed %q", feed)
	}
	data, err := c.get(ctx, cacheKey{kind: cacheFeed, id: string(feed)}, []string{string(feed) + ".json"}, c.feedTTL, fresh)
	if err != nil {
		return nil, err
	}
	var ids []int
	if err := json.Unmarshal(data, &ids); err != nil {
		return nil, fmt.Errorf("hn: decode %s: %w", feed, err)
	}
	if ids == nil {
		ids = []int{}
	}
	return ids, nil
}

func validFeed(feed Feed) bool {
	switch feed {
	case FeedTop, FeedNew, FeedBest, FeedAsk, FeedShow, FeedJob:
		return true
	default:
		return false
	}
}

// Item returns one story, comment, job or poll.
func (c *Client) Item(ctx context.Context, id int) (Item, error) {
	return c.item(ctx, id, false)
}

// ItemFresh is Item without reading or joining the cache.
func (c *Client) ItemFresh(ctx context.Context, id int) (Item, error) {
	return c.item(ctx, id, true)
}

func (c *Client) item(ctx context.Context, id int, fresh bool) (Item, error) {
	if id <= 0 {
		return Item{}, ErrNotFound
	}
	key := cacheKey{kind: cacheItem, id: strconv.Itoa(id)}
	data, err := c.get(ctx, key, []string{"item", key.id + ".json"}, c.itemTTL, fresh)
	if err != nil {
		return Item{}, err
	}
	var it *Item
	if err := json.Unmarshal(data, &it); err != nil {
		return Item{}, fmt.Errorf("hn: decode item %d: %w", id, err)
	}
	if it == nil {
		return Item{}, ErrNotFound
	}
	return *it, nil
}

// User returns a public profile.
func (c *Client) User(ctx context.Context, id string) (User, error) {
	return c.user(ctx, id, false)
}

// UserFresh is User without reading or joining the cache.
func (c *Client) UserFresh(ctx context.Context, id string) (User, error) {
	return c.user(ctx, id, true)
}

func (c *Client) user(ctx context.Context, id string, fresh bool) (User, error) {
	if strings.TrimSpace(id) == "" {
		return User{}, ErrNotFound
	}
	key := cacheKey{kind: cacheUser, id: id}
	data, err := c.get(ctx, key, []string{"user", url.PathEscape(id) + ".json"}, c.userTTL, fresh)
	if err != nil {
		return User{}, err
	}
	var u *User
	if err := json.Unmarshal(data, &u); err != nil {
		return User{}, fmt.Errorf("hn: decode user %q: %w", id, err)
	}
	if u == nil {
		return User{}, ErrNotFound
	}
	return *u, nil
}

// get fetches one JSON document and returns its bytes. It shares a request
// among every caller asking for the same key. A fresh call skips the cache
// it would read, but still joins a request already on its way.
func (c *Client) get(ctx context.Context, key cacheKey, path []string, ttl time.Duration, fresh bool) ([]byte, error) {
	now := c.now()
	c.mu.Lock()
	if !fresh {
		if entry, ok := c.cache[key]; ok && now.Before(entry.expires) {
			c.mu.Unlock()
			return entry.data, nil
		}
	}
	call, ok := c.inflight[key]
	if !ok {
		call = &flight{done: make(chan struct{})}
		c.inflight[key] = call
	}
	c.mu.Unlock()

	if !ok {
		endpoint, err := url.JoinPath(c.baseURL, path...)
		if err == nil {
			call.data, call.err = c.fetch(ctx, endpoint)
			if call.err == nil && ttl > 0 {
				c.mu.Lock()
				c.cache[key] = cacheEntry{data: call.data, expires: c.now().Add(ttl)}
				c.mu.Unlock()
			}
		} else {
			call.err = fmt.Errorf("hn: build endpoint: %w", err)
		}
		c.mu.Lock()
		delete(c.inflight, key)
		close(call.done)
		c.mu.Unlock()
	} else {
		select {
		case <-call.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if call.err != nil {
		return nil, call.err
	}
	return call.data, nil
}

// fetch performs one logical request, retrying transient failures while
// holding a concurrency slot.
func (c *Client) fetch(ctx context.Context, endpoint string) ([]byte, error) {
	if err := c.acquire(ctx); err != nil {
		return nil, err
	}
	defer func() { <-c.sem }()

	for attempt := 1; ; attempt++ {
		data, err := c.fetchOnce(ctx, endpoint)
		if err == nil {
			return data, nil
		}
		if attempt >= c.maxAttempts || !retryable(err) || ctx.Err() != nil {
			return nil, err
		}
		timer := time.NewTimer(c.retryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *Client) acquire(ctx context.Context) error {
	select {
	case c.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func retryable(err error) bool {
	if httpErr, ok := errors.AsType[*HTTPError](err); ok {
		return httpErr.Status == http.StatusTooManyRequests || httpErr.Status >= 500
	}
	return true
}

func (c *Client) fetchOnce(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("hn: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hn: GET %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("hn: read %s: %w", endpoint, err)
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("hn: %s: response larger than %d bytes", endpoint, maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet := strings.TrimSpace(string(data))
		if len(snippet) > 120 {
			snippet = snippet[:120] + "…"
		}
		return nil, &HTTPError{URL: endpoint, Status: resp.StatusCode, Snippet: snippet}
	}
	return data, nil
}
