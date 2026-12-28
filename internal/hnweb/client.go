// Package hnweb talks to Hacker News' website with a session from the app's
// sign-in view. The official API has no account or write endpoints, so web
// requests are the only way to use a signed-in account.
package hnweb

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// WebHost is the only origin the sign-in view may navigate to.
	WebHost = "news.ycombinator.com"
	// WebCookieDomain is the parent domain HN may store its cookies on.
	WebCookieDomain = "ycombinator.com"
	// DefaultBaseURL is the root of Hacker News' website.
	DefaultBaseURL = "https://" + WebHost
	// LoginURL opens HN's official sign-in form and returns to the feed.
	LoginURL = DefaultBaseURL + "/login?goto=news"

	maxResponseBytes = 4 << 20 // HN pages are far smaller
	userAgent        = "Hacknews/0.1 (+https://github.com/douglarek/hacknews)"
)

// ErrSignedOut reports that the cookies carry no signed-in Hacker News
// session.
var ErrSignedOut = errors.New("hnweb: signed out")

// Account is the Hacker News account a web session belongs to.
type Account struct {
	Username string
}

// HTTPError is a non-2xx answer from the website.
type HTTPError struct {
	URL    string
	Status int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("hnweb: %s: HTTP %d", e.URL, e.Status)
}

// Config configures a Client. The zero value uses Hacker News' website and
// an HTTP client with a 15-second timeout.
type Config struct {
	BaseURL    string
	HTTPClient *http.Client
}

// Client talks to a Hacker News website. The HTTP client refuses redirects
// to another origin, so a session cookie cannot follow a redirect off the
// site.
type Client struct {
	baseURL *url.URL
	http    *http.Client
}

// NewClient creates a Client. BaseURL, when empty, is DefaultBaseURL.
func NewClient(cfg Config) (*Client, error) {
	base := strings.TrimRight(cmp.Or(cfg.BaseURL, DefaultBaseURL), "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil ||
		(u.Scheme != "https" && u.Scheme != "http") ||
		u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("hnweb: invalid base URL %q", cfg.BaseURL)
	}
	u.Host = strings.ToLower(u.Host)

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	client := *httpClient
	previous := client.CheckRedirect
	origin := *u
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("hnweb: stopped after 10 redirects")
		}
		if !sameOrigin(req.URL, &origin) {
			return fmt.Errorf("hnweb: refused redirect off %s", origin.Host)
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &Client{baseURL: u, http: &client}, nil
}

// NewSession creates a session that sends cookies to the site. The cookies
// are copied, so the caller may reuse or change its slice.
func (c *Client) NewSession(cookies []*http.Cookie) *Session {
	cloned := make([]*http.Cookie, 0, len(cookies))
	for _, cookie := range cookies {
		if cookie == nil {
			continue
		}
		cloned = append(cloned, &http.Cookie{
			Name:    cookie.Name,
			Value:   cookie.Value,
			Domain:  cookie.Domain,
			Path:    cookie.Path,
			Expires: cookie.Expires,
			Secure:  cookie.Secure,
		})
	}
	return &Session{client: c, cookies: cloned}
}

// Session is an account's Hacker News website session. Its methods are safe
// for concurrent use; Verify copies the cookies into its own request.
type Session struct {
	client  *Client
	cookies []*http.Cookie
}

// Verify asks Hacker News' news page who the session belongs to. It returns
// ErrSignedOut when the cookies are absent or the page has no signed-in user.
// Any other error means the session could not be checked, not that it is
// invalid.
func (s *Session) Verify(ctx context.Context) (Account, error) {
	target, err := url.JoinPath(s.client.baseURL.String(), "news")
	if err != nil {
		return Account{}, fmt.Errorf("hnweb: build news URL: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Account{}, fmt.Errorf("hnweb: build request: %w", err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("User-Agent", userAgent)
	if !s.addCookies(req) {
		return Account{}, ErrSignedOut
	}

	resp, err := s.client.http.Do(req)
	if err != nil {
		return Account{}, fmt.Errorf("hnweb: GET %s: %w", target, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return Account{}, fmt.Errorf("hnweb: read %s: %w", target, err)
	}
	if len(body) > maxResponseBytes {
		return Account{}, fmt.Errorf("hnweb: %s: response larger than %d bytes", target, maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Account{}, &HTTPError{URL: target, Status: resp.StatusCode}
	}
	return parseAccount(req.URL, body)
}

// IsSiteURL reports whether raw is a page of Hacker News' website over its
// normal HTTPS origin. The sign-in view uses it to refuse every other URL.
func IsSiteURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.Hostname() == "" {
		return false
	}
	if !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Hostname(), WebHost) {
		return false
	}
	return u.Port() == "" || u.Port() == "443"
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}
