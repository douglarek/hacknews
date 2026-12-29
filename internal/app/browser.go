package app

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

func (a *App) openInAppBrowser(raw string, source linkSource) {
	target, ok := httpsBrowserTarget(raw)
	if !ok {
		return
	}
	a.browserVisit++
	a.browserSources[a.browserVisit] = source
	location := "/browser/" + strconv.Itoa(a.browserVisit) + "?url=" + url.QueryEscape(target.URL)
	a.router.Push(location)
}

// browserPage is one article opened in the app. Every open has its own
// router entry, so its WebView history is kept with that article.
func (a *App) browserPage(r *ui.Route) {
	c := ui.Current()
	r.KeepAlive(false)
	r.Transition(ui.PageSlideFade)
	visit, _ := strconv.Atoi(r.Param("visit"))
	var source *linkSource
	if saved, ok := a.browserSources[visit]; ok {
		source = &saved
	}
	target, ok := httpsBrowserTarget(r.Query("url"))
	if !ok {
		r.Title(locales.BrowserWindowTitle())
		a.browserFallbackPage(source, "", nil, nil)
		return
	}
	openTarget := func() { c.OpenURL(target.URL) }
	copyTarget := func() {
		c.WriteClipboard(target.URL)
		c.Toast(locales.ActionLinkCopied())
	}
	if a.win == nil {
		r.Title(locales.BrowserWindowTitle())
		a.browserFallbackPage(source, target.Host, openTarget, copyTarget)
		return
	}
	scrollMarker := browserScrollMarker()
	wv, err := a.win.NewWebView(mygo.WebViewOptions{
		Page: mygo.PageOptions{
			Untrusted:     true,
			PinchZoom:     true,
			PreloadScript: browserScrollScript(scrollMarker),
		},
	})
	if err != nil {
		r.Title(locales.BrowserWindowTitle())
		a.browserFallbackPage(source, target.Host, openTarget, copyTarget)
		return
	}
	page := wv.Page()
	loadFailed := ui.NewSignal(false)
	host := ui.NewSignal(target.Host)
	pageTitle := ui.NewSignal("")
	currentURL := ui.NewSignal(target.URL)
	sourceScroll := ui.NewSignal(browserScrollEvent{})
	title := func() string {
		if t := strings.TrimSpace(pageTitle.Get()); t != "" {
			return t
		}
		if h := strings.TrimSpace(host.Get()); h != "" {
			return h
		}
		return locales.BrowserWindowTitle()
	}
	r.Title(title)

	closed := false
	closeBrowser := func() {
		if closed {
			return
		}
		a.router.Back()
	}
	goBack := func() {
		if closed {
			return
		}
		if page.CanGoBack() {
			page.GoBack()
			return
		}
		a.router.Back()
	}
	r.PreventPop(true)
	r.OnPopAttempt(goBack)

	systemAction := func() {
		if u := currentURL.Peek(); u != "" {
			c.OpenURL(u)
		}
	}
	copyLink := func() {
		if u := currentURL.Peek(); u != "" {
			c.WriteClipboard(u)
			c.Toast(locales.ActionLinkCopied())
		}
	}

	// target="_blank" and window.open() should stay in this browser,
	// unlike the login view where the default untrusted behavior denies
	// them. A script-opened window without a user gesture is refused.
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if closed || !req.UserInitiated {
			return nil
		}
		target := req.URL
		if _, ok := httpsBrowserTarget(target); ok {
			c.Post(func() {
				if closed {
					return
				}
				if err := page.LoadURL(target); err != nil {
					loadFailed.Set(true)
				}
			})
			return nil
		}
		if _, ok := parseWebURL(target); ok {
			c.Post(func() {
				if !closed {
					c.OpenURL(target)
				}
			})
		}
		return nil
	})

	offWillNavigate := page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		target := e.URL
		if _, ok := httpsBrowserTarget(target); ok {
			return
		}
		e.PreventDefault()
		// An HTTP link cannot load in this release build; hand it to the
		// system browser, as the setting's dispatcher does for top-level
		// links. Script redirects and non-web schemes stay blocked.
		if e.UserInitiated {
			if _, ok := parseWebURL(target); ok {
				c.Post(func() {
					if !closed {
						c.OpenURL(target)
					}
				})
			}
		}
	})
	offDidNavigate := page.OnDidNavigate(func(target string) {
		if closed {
			return
		}
		next, ok := httpsBrowserTarget(target)
		if !ok {
			return
		}
		c.Post(func() {
			if closed {
				return
			}
			currentURL.Set(next.URL)
			host.Set(next.Host)
			pageTitle.Set("")
			loadFailed.Set(false)
		})
	})
	offPageTitle := page.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		if closed {
			return
		}
		if e != nil {
			e.PreventDefault()
		}
		titleText := ""
		if e != nil {
			titleText = strings.TrimSpace(e.Title)
		}
		c.Post(func() {
			if !closed {
				pageTitle.Set(titleText)
			}
		})
	})
	offDidFail := page.OnDidFailLoad(func(loadErr *mygo.LoadError) {
		if closed {
			return
		}
		failed := browserTarget{}
		if loadErr != nil {
			failed, _ = httpsBrowserTarget(loadErr.URL)
		}
		c.Post(func() {
			if closed {
				return
			}
			if failed.URL != "" {
				currentURL.Set(failed.URL)
				host.Set(failed.Host)
				pageTitle.Set("")
			}
			loadFailed.Set(true)
		})
	})
	// The preload script reports only the scroll direction. It runs before
	// the page's own scripts, and this listener is in place before the page
	// loads, so MyGo's console wrapper is part of the page from the start.
	var scrollSeq int64
	offConsole := page.OnConsoleMessage(func(m mygo.ConsoleMessage) {
		if closed {
			return
		}
		direction := browserScrollDirection(m.Text, scrollMarker)
		if direction == 0 {
			return
		}
		c.Post(func() {
			if closed {
				return
			}
			scrollSeq++
			sourceScroll.Set(browserScrollEvent{direction: direction, seq: scrollSeq})
		})
	})

	ui.OnCleanup(func() {
		closed = true
		offWillNavigate()
		offDidNavigate()
		offPageTitle()
		offDidFail()
		offConsole()
		page.SetWindowOpenHandler(nil)
		wv.Destroy()
	})

	retry := func() {
		if closed {
			return
		}
		target := currentURL.Peek()
		loadFailed.Set(false)
		if err := page.LoadURL(target); err != nil {
			loadFailed.Set(true)
		}
	}
	refreshAction := func() {
		if closed {
			return
		}
		if loadFailed.Peek() {
			retry()
			return
		}
		page.Reload()
	}
	if err := page.LoadURL(target.URL); err != nil {
		c.Post(func() {
			if !closed {
				loadFailed.Set(true)
			}
		})
	}

	a.browserPageContent(source, sourceScroll, host.Get, closeBrowser, systemAction, refreshAction, copyLink, func() {
		ui.Show(func() bool { return loadFailed.Get() }, func() {
			statusMessage(
				iconCloudOff,
				locales.BrowserLoadFailedTitle(),
				locales.BrowserLoadFailedBody(),
				retry,
			)
		}, func() {
			ui.WebView(wv).Style(s.Grow(1))
		})
	})
}

func (a *App) browserFallbackPage(source *linkSource, host string, openSystem, copyLink func()) {
	a.browserPageContent(source, nil, func() string { return host }, func() { a.router.Back() }, openSystem, nil, copyLink, func() {
		statusMessage(
			iconCloudOff,
			locales.BrowserUnavailableTitle(),
			locales.BrowserUnavailableBody(),
			nil,
		)
	})
}
