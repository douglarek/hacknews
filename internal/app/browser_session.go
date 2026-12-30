package app

import (
	"strings"
	"time"

	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// browserSplitAnimation moves the source page's top bar and content apart
// while the browser comes out between them, and back together as it leaves.
// An eased curve over the whole motion makes both halves visibly travel;
// a spring would spend most of its travel in the first few frames.
var browserSplitAnimation = ui.Animation{Duration: 420 * time.Millisecond, Ease: ui.EaseInOut}

const (
	// The browser starts as an exact gap between the top bar and the
	// content. Once the split is under way, the gap's lower edge moves down
	// over the content and the content fades, so the browser's own source
	// sheet does not sit beside the story's content as two footers.
	browserSplitCoverStart float32 = 0.55
	browserSplitCoverEnd   float32 = 0.90
)

func splitSmooth(t float32) float32 {
	t = min(max(t, 0), 1)
	return t * t * (3 - 2*t)
}

// browserSplitTopBarProgress lets the top bar fade and lift over the whole
// split, while the browser's top edge rises over it, so its departure is
// visible rather than clipped away.
func browserSplitTopBarProgress(p float32) float32 {
	return min(max(p, 0), 1)
}

// browserSplitGapBottom is the lower edge of the browser's growing window
// into the window, in DIPs. It follows the story content's top until the
// split is well under way, then reaches the bottom while the content fades.
func browserSplitGapBottom(p, height float32) float32 {
	top := detailTopBarHeight + max(0, height-detailTopBarHeight)*p
	if p <= browserSplitCoverStart {
		return top
	}
	if p >= browserSplitCoverEnd {
		return height
	}
	start := detailTopBarHeight + max(0, height-detailTopBarHeight)*browserSplitCoverStart
	t := splitSmooth((p - browserSplitCoverStart) / (browserSplitCoverEnd - browserSplitCoverStart))
	return start + (height-start)*t
}

// browserSplitContentOpacity keeps the story's content visible during the
// first part of the split and fades it as the browser covers it.
func browserSplitContentOpacity(p float32) float32 {
	if p <= browserSplitCoverStart {
		return 1
	}
	if p >= browserSplitCoverEnd {
		return 0
	}
	return 1 - splitSmooth((p-browserSplitCoverStart)/(browserSplitCoverEnd-browserSplitCoverStart))
}

// browserSession is one link opened over the story page that held it. It
// owns the WebView and lives until its closing split has finished.
type browserSession struct {
	app       *App
	source    *linkSource
	target    browserTarget
	host      *ui.Signal[string]
	pageTitle *ui.Signal[string]
	closing   bool
	closed    bool
	wv        *mygo.WebView
	page      *mygo.Page
	offs      []func()
}

// browserOverlayFrame puts the browser between the top bar and content of
// the story page above it. As the split opens, the clip grows from the seam
// at the top bar's edge until the browser fills the content area. The
// overlay is laid out inside the system's safe area, so the source sheet
// and the controls stay above the bottom inset; only the sheet's surface
// extends under it.
func (a *App) browserOverlayFrame(body func()) {
	c := ui.Current()
	safe := c.SafeArea()
	// The shell the overlay lives in already sits inside the top and bottom
	// system insets. Everything the browser lays out is in that content
	// area, never the full window height.
	contentHeight := func() float32 {
		s := safe.Get()
		return max(0, c.Size().Get().Height-s.Top-s.Bottom)
	}
	bottomInset := func() float32 { return safe.Get().Bottom }
	progress := func() float32 { return min(max(a.browserSplit.Get(), 0), 1) }
	dismiss := func() float32 {
		if a.browserDismiss == nil {
			return 0
		}
		return max(0, a.browserDismiss.Get())
	}
	travel := func() float32 { return max(1, contentHeight()-detailTopBarHeight) }
	gapTop := func() float32 {
		if c.Size().Get().Height <= detailTopBarHeight {
			return 0
		}
		return detailTopBarHeight * (1 - browserSplitTopBarProgress(progress()))
	}
	gapHeight := func() float32 {
		h := contentHeight()
		if h <= detailTopBarHeight {
			return 0
		}
		p := progress()
		return browserSplitGapBottom(p, h) - gapTop()
	}
	ui.Column().
		Style(
			style.Position(style.Absolute),
			style.Left(0),
			style.Right(0),
			style.Top(0),
			style.Height(func() float32 { return contentHeight() + bottomInset() }),
		).
		Children(func() {
			ui.Column().
				Style(
					style.Position(style.Absolute),
					style.Left(0),
					style.Right(0),
					style.Top(gapTop),
					style.Height(gapHeight),
					style.Overflow(style.Clip),
				).
				Children(func() {
					ui.Column().
						Style(
							style.Position(style.Absolute),
							style.Left(0),
							style.Right(0),
							style.Top(func() float32 { return -gapTop() - dismiss() }),
							style.Height(contentHeight),
						).
						Children(body)
				})
			// Keep the sheet's surface under the system's bottom inset. It
			// paints only that inset area, below the content the browser
			// lays out, so the handle and controls never sit in it.
			ui.Box().Style(
				style.Position(style.Absolute),
				style.Left(0),
				style.Right(0),
				style.Top(contentHeight),
				style.Height(bottomInset),
				style.Background(style.Palette.Surface),
				ui.LiveOpacity(func() float32 {
					opacity := 1 - browserSplitContentOpacity(progress())
					// Once a dismiss drag lifts the sheet off the bottom,
					// the inset under the gesture bar is no longer the
					// sheet's surface.
					return opacity * (1 - min(dismiss()/travel(), 1))
				}),
			)
		})
}

func (s *browserSession) view() {
	a := s.app
	c := ui.Current()
	ui.OnCleanup(s.destroy)
	ui.Watch(func() float32 { return a.browserSplit.Get() }, func(p float32, _ float32) {
		if s.closing && p <= 0.001 && a.browser.Peek() == s {
			if a.browserDismiss != nil {
				a.browserDismiss.Jump(0)
			}
			a.browser.Set(nil)
		}
	})
	if a.win == nil {
		s.fallback(c)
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
		s.fallback(c)
		return
	}
	page := wv.Page()
	s.wv, s.page = wv, page
	loadFailed := ui.NewSignal(false)
	// loading shows the reload button's spinner: it follows the page's
	// loads and stays for a moment after a manual reload so the tap has
	// feedback even when the page reloads from the cache at once.
	loading := ui.NewSignal(false)
	pageLoading := ui.NewSignal(false)
	var reloadSeq int
	var minLoading bool
	startLoad := func(minShow time.Duration) {
		reloadSeq++
		seq := reloadSeq
		minLoading = minShow > 0
		pageLoading.Set(true)
		loading.Set(true)
		if minShow > 0 {
			c.After(minShow, func() {
				if s.closed || seq != reloadSeq {
					return
				}
				minLoading = false
				if !pageLoading.Peek() {
					loading.Set(false)
				}
			})
		}
	}
	finishLoad := func() {
		c.Post(func() {
			if s.closed {
				return
			}
			pageLoading.Set(false)
			if !minLoading {
				loading.Set(false)
			}
		})
	}
	currentURL := ui.NewSignal(s.target.URL)
	sourceScroll := ui.NewSignal(browserScrollEvent{})
	systemAction := func() {
		if u := currentURL.Peek(); u != "" {
			c.OpenURL(u)
		}
	}
	copyLink := func() {
		if u := currentURL.Peek(); u != "" {
			c.WriteClipboard(u)
			appToast(c, toastKindSuccess, locales.ActionLinkCopied())
		}
	}

	// target="_blank" and window.open() should stay in this browser,
	// unlike the login view where the default untrusted behavior denies
	// them. A script-opened window without a user gesture is refused.
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if s.closed || !req.UserInitiated {
			return nil
		}
		target := req.URL
		if _, ok := httpsBrowserTarget(target); ok {
			c.Post(func() {
				if s.closed {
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
				if !s.closed {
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
					if !s.closed {
						c.OpenURL(target)
					}
				})
			}
		}
	})
	s.offs = append(s.offs, offWillNavigate)
	offDidNavigate := page.OnDidNavigate(func(target string) {
		if s.closed {
			return
		}
		next, ok := httpsBrowserTarget(target)
		if !ok {
			return
		}
		c.Post(func() {
			if s.closed {
				return
			}
			currentURL.Set(next.URL)
			s.host.Set(next.Host)
			s.pageTitle.Set("")
			loadFailed.Set(false)
		})
	})
	s.offs = append(s.offs, offDidNavigate)
	offPageTitle := page.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		if s.closed {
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
			if !s.closed {
				s.pageTitle.Set(titleText)
			}
		})
	})
	s.offs = append(s.offs, offPageTitle)
	offDidFail := page.OnDidFailLoad(func(loadErr *mygo.LoadError) {
		if s.closed {
			return
		}
		failed := browserTarget{}
		if loadErr != nil {
			failed, _ = httpsBrowserTarget(loadErr.URL)
		}
		c.Post(func() {
			if s.closed {
				return
			}
			if failed.URL != "" {
				currentURL.Set(failed.URL)
				s.host.Set(failed.Host)
				s.pageTitle.Set("")
			}
			loadFailed.Set(true)
		})
		finishLoad()
	})
	s.offs = append(s.offs, offDidFail)
	offDidFinish := page.OnDidFinishLoad(func() {
		if s.closed {
			return
		}
		finishLoad()
	})
	s.offs = append(s.offs, offDidFinish)
	// The preload script reports only the scroll direction. It runs before
	// the page's own scripts, and this listener is in place before the page
	// loads, so MyGo's console wrapper is part of the page from the start.
	var scrollSeq int64
	offConsole := page.OnConsoleMessage(func(m mygo.ConsoleMessage) {
		if s.closed {
			return
		}
		direction := browserScrollDirection(m.Text, scrollMarker)
		if direction == 0 {
			return
		}
		c.Post(func() {
			if s.closed {
				return
			}
			scrollSeq++
			sourceScroll.Set(browserScrollEvent{direction: direction, seq: scrollSeq})
		})
	})
	s.offs = append(s.offs, offConsole)
	retry := func() {
		if s.closed {
			return
		}
		target := currentURL.Peek()
		loadFailed.Set(false)
		startLoad(0)
		if err := page.LoadURL(target); err != nil {
			loadFailed.Set(true)
		}
	}
	refreshAction := func() {
		if s.closed {
			return
		}
		if loadFailed.Peek() {
			retry()
			return
		}
		startLoad(450 * time.Millisecond)
		page.Reload()
	}
	startLoad(0)
	if err := page.LoadURL(s.target.URL); err != nil {
		c.Post(func() {
			if !s.closed {
				loadFailed.Set(true)
			}
		})
	}

	a.browserOverlayFrame(func() {
		a.browserPageContent(s.source, sourceScroll, s.host.Get, a.closeBrowser, systemAction, refreshAction, copyLink, loading.Get, func() {
			ui.Show(func() bool { return loadFailed.Get() }, func() {
				statusMessage(
					iconCloudOff,
					locales.BrowserLoadFailedTitle(),
					locales.BrowserLoadFailedBody(),
					retry,
				)
			}, func() {
				ui.WebView(wv).Style(style.Grow(1))
			})
		})
	})
}

func (s *browserSession) fallback(c *ui.Context) {
	target := s.target
	s.app.browserOverlayFrame(func() {
		s.app.browserPageContent(s.source, nil, func() string { return target.Host }, s.app.closeBrowser, func() {
			c.OpenURL(target.URL)
		}, nil, func() {
			c.WriteClipboard(target.URL)
			appToast(c, toastKindSuccess, locales.ActionLinkCopied())
		}, nil, func() {
			statusMessage(
				iconCloudOff,
				locales.BrowserUnavailableTitle(),
				locales.BrowserUnavailableBody(),
				nil,
			)
		})
	})
}

func (s *browserSession) title() string {
	if t := strings.TrimSpace(s.pageTitle.Get()); t != "" {
		return t
	}
	if h := strings.TrimSpace(s.host.Get()); h != "" {
		return h
	}
	return locales.BrowserWindowTitle()
}

func (s *browserSession) back() {
	if s.closing {
		return
	}
	if s.page != nil && s.page.CanGoBack() {
		s.page.GoBack()
		return
	}
	s.app.closeBrowser()
}

func (s *browserSession) destroy() {
	if s.closed {
		return
	}
	s.closed = true
	for _, off := range s.offs {
		off()
	}
	s.offs = nil
	if s.page != nil {
		s.page.SetWindowOpenHandler(nil)
	}
	if s.wv != nil {
		s.wv.Destroy()
	}
}
