package hnweb

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// parseAccount reads the username from the header of a signed-in Hacker
// News page. Only links inside span.pagetop count; a story or comment can
// link to other users in the same page.
func parseAccount(pageURL *url.URL, body []byte) (Account, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return Account{}, fmt.Errorf("hnweb: parse news page: %w", err)
	}

	pagetops := 0
	username := ""
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "span" && hasClass(n, "pagetop") {
			pagetops++
			walkLinks(n, func(link *html.Node) {
				if username != "" {
					return
				}
				href, ok := attr(link, "href")
				if !ok {
					return
				}
				if name, ok := accountFromLink(pageURL, href); ok {
					username = name
				}
			})
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)

	switch {
	case username != "":
		return Account{Username: username}, nil
	case pagetops > 0:
		return Account{}, ErrSignedOut
	default:
		return Account{}, errors.New("hnweb: news page has no Hacker News header")
	}
}

func walkLinks(n *html.Node, fn func(*html.Node)) {
	if n.Type == html.ElementNode && n.Data == "a" {
		fn(n)
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walkLinks(child, fn)
	}
}

func accountFromLink(pageURL *url.URL, href string) (string, bool) {
	ref, err := url.Parse(href)
	if err != nil {
		return "", false
	}
	u := pageURL.ResolveReference(ref)
	if !sameOrigin(u, pageURL) || u.Path != "/user" {
		return "", false
	}
	name := strings.TrimSpace(u.Query().Get("id"))
	if !validUsername(name) {
		return "", false
	}
	return name, true
}

func validUsername(name string) bool {
	if name == "" || len(name) > 64 || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func hasClass(n *html.Node, want string) bool {
	class, _ := attr(n, "class")
	for field := range strings.FieldsSeq(class) {
		if field == want {
			return true
		}
	}
	return false
}

func attr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, name) {
			return a.Val, true
		}
	}
	return "", false
}

// addCookies adds the cookies a request to req.URL should send: matching
// domain, path and Secure, and not expired. It reports whether any were
// added.
func (s *Session) addCookies(req *http.Request) bool {
	added := false
	now := time.Now()
	for _, cookie := range s.cookies {
		if cookie.Name == "" || !cookieApplies(cookie, req.URL, now) {
			continue
		}
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
		added = true
	}
	return added
}

func cookieApplies(cookie *http.Cookie, u *url.URL, now time.Time) bool {
	if !cookie.Expires.IsZero() && !cookie.Expires.After(now) {
		return false
	}
	if cookie.Secure && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	domain := strings.ToLower(strings.TrimPrefix(cookie.Domain, "."))
	if domain != "" && host != domain && !strings.HasSuffix(host, "."+domain) {
		return false
	}
	cookiePath := cookie.Path
	if cookiePath == "" {
		cookiePath = "/"
	}
	requestPath := u.Path
	if requestPath == "" {
		requestPath = "/"
	}
	if !strings.HasPrefix(requestPath, cookiePath) {
		return false
	}
	if len(requestPath) > len(cookiePath) && !strings.HasSuffix(cookiePath, "/") &&
		requestPath[len(cookiePath)] != '/' {
		return false
	}
	return true
}
