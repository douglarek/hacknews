package app

import (
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
)

// browserTarget is an HTTPS page the in-app browser can load.
type browserTarget struct {
	URL  string
	Host string
}

// parseWebURL accepts only plain http(s) URLs without credentials. The
// in-app browser loads HTTPS; http links keep going to the system browser.
func parseWebURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Hostname() == "" {
		return nil, false
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return nil, false
	}
	return u, true
}

func httpsBrowserTarget(raw string) (browserTarget, bool) {
	u, ok := parseWebURL(raw)
	if !ok || !strings.EqualFold(u.Scheme, "https") {
		return browserTarget{}, false
	}
	return browserTarget{URL: u.String(), Host: strings.ToLower(u.Host)}, true
}

// openExternal opens raw according to the reader's link setting. Hacker News
// item links are handled by the caller before reaching this; Android release
// builds do not allow the HTTP cleartext that an HTTP page would need, so
// those links also stay with the system browser.
func (a *App) openExternal(c *ui.Context, raw string, source linkSource) {
	if a.linkMode.Peek() == linkModeInApp {
		if target, ok := httpsBrowserTarget(raw); ok {
			a.openInAppBrowser(target.URL, source)
			return
		}
	}
	c.OpenURL(raw)
}

// openInAppBrowser opens a link over the story page that holds it. The story
// page stays current and visible under the browser's split transition.
func (a *App) openInAppBrowser(raw string, source linkSource) {
	target, ok := httpsBrowserTarget(raw)
	if !ok || a.browser.Get() != nil {
		return
	}
	a.browser.Set(&browserSession{
		app:       a,
		source:    &source,
		target:    target,
		host:      ui.NewSignal(target.Host),
		pageTitle: ui.NewSignal(""),
	})
	a.browserSplit.Jump(0)
	if a.browserDismiss != nil {
		a.browserDismiss.Jump(0)
	}
	a.browserSplit.Animate(1, browserSplitAnimation)
}

// closeBrowser starts the browser's closing transition. The session lives
// until the split has closed completely.
func (a *App) closeBrowser() {
	s := a.browser.Peek()
	if s == nil || s.closing {
		return
	}
	s.closing = true
	a.browserSplit.Animate(0, browserSplitAnimation)
	// A browser closed before its opening frame never moved the split, so
	// there is no value change for the session's watch to see.
	if a.browserSplit.Peek() <= 0.001 {
		if a.browserDismiss != nil {
			a.browserDismiss.Jump(0)
		}
		a.browser.Set(nil)
	}
}

// browserBack goes back in the browser's web history, or closes the browser
// when there is no earlier page.
func (a *App) browserBack() {
	if s := a.browser.Peek(); s != nil {
		s.back()
	}
}
