package app

import (
	"net/url"
	"strings"

	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// accountPage is the native account screen. The sign-in form itself lives
// in the WebView on /account/login; everything else stays native.
func (a *App) accountPage(r *ui.Route) {
	c := ui.Current()
	// A sign-in route sits over this page, so the account page stays
	// mounted. Checking whenever it becomes active again means a successful
	// sign-in is picked up even if the reader came back before the WebView
	// reported its final page.
	ui.Watch(r.Active, func(active, _ bool) {
		if active {
			a.account.Start(c)
		}
	})
	ui.Column().
		Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Gap(12),
			s.Padding(32, 32),
		).
		Children(func() {
			ui.Dynamic(func() {
				state := a.account.state.Get()
				switch state.kind {
				case accountChecking:
					ui.Icon(iconUser).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
					ui.Text(locales.AccountChecking()).Style(
						s.FontSize(15),
						s.TextColor(s.Palette.TextMuted),
						s.TextAlign(s.Center),
						s.LineHeight(1.4),
					)
				case accountSignedOut:
					a.accountSignedOutView()
				case accountSignedIn, accountSignOutFailed:
					a.accountSignedInView(state)
				case accountCheckFailed:
					a.accountCheckFailedView()
				}
			})
		})
}

func (a *App) accountSignedOutView() {
	ui.Icon(iconUser).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
	ui.Text(locales.AccountSignInLead()).Style(
		s.FontSize(23),
		s.FontWeight(s.Bold),
		s.LineHeight(1.22),
		s.TextAlign(s.Center),
	)
	ui.Text(locales.AccountSignInBody()).Style(
		s.FontSize(14),
		s.TextColor(s.Palette.TextMuted),
		s.TextAlign(s.Center),
		s.LineHeight(1.4),
		s.MaxWidth(300),
	)
	ui.Box().Style(s.Height(4))
	primaryAction(locales.AccountSignInTitle(), nil, func() {
		a.router.Push("/account/login")
	})
}

func (a *App) accountSignedInView(state accountState) {
	ui.Icon(iconUser).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
	ui.Text(locales.AccountSignedInAs()).Style(
		s.FontSize(15),
		s.TextColor(s.Palette.TextMuted),
		s.TextAlign(s.Center),
	)
	ui.Text(state.username).Style(
		s.FontSize(23),
		s.FontWeight(s.Bold),
		s.LineHeight(1.22),
		s.TextAlign(s.Center),
		s.MaxLines(1),
	)
	if state.kind == accountSignOutFailed {
		ui.Text(locales.AccountSignOutFailed()).Style(
			s.FontSize(14),
			s.TextColor(s.Palette.TextMuted),
			s.TextAlign(s.Center),
			s.LineHeight(1.4),
			s.MaxWidth(300),
		)
	}
	ui.Box().Style(s.Height(4))
	softAction(locales.AccountSignOut(), nil, a.account.SignOut)
}

func (a *App) accountCheckFailedView() {
	ui.Icon(iconCloudOff).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
	ui.Text(locales.AccountCheckFailedTitle()).Style(
		s.FontSize(19),
		s.FontWeight(s.Semibold),
		s.TextAlign(s.Center),
	)
	ui.Text(locales.AccountCheckFailedBody()).Style(
		s.FontSize(14),
		s.TextColor(s.Palette.TextMuted),
		s.TextAlign(s.Center),
		s.LineHeight(1.4),
		s.MaxWidth(300),
	)
	ui.Box().Style(s.Height(4))
	primaryAction(locales.ActionTryAgain(), nil, a.account.Retry)
}

// accountLoginPage is the only web view in the app. It loads Hacker News'
// own sign-in page as an untrusted page, refuses every other origin, and
// asks the session bridge to check the cookies after a navigation away from
// the sign-in form.
func (a *App) accountLoginPage() {
	c := ui.Current()
	if a.win == nil {
		a.accountSignInUnavailableView()
		return
	}
	wv, err := a.win.NewWebView(mygo.WebViewOptions{
		Page: mygo.PageOptions{Untrusted: true},
	})
	if err != nil {
		a.accountSignInUnavailableView()
		return
	}
	page := wv.Page()
	loadFailed := ui.NewSignal(false)
	closed := false
	loadedURL := ""

	offWillNavigate := page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if !hnweb.IsSiteURL(e.URL) {
			e.PreventDefault()
		}
	})
	offDidNavigate := page.OnDidNavigate(func(target string) {
		if closed {
			return
		}
		loadedURL = target
	})
	offDidFinish := page.OnDidFinishLoad(func() {
		if closed {
			return
		}
		target := loadedURL
		c.Post(func() {
			if closed || !shouldCheckAfterSignIn(target) {
				return
			}
			a.account.Refresh(c)
		})
	})
	offDidFail := page.OnDidFailLoad(func(loadErr *mygo.LoadError) {
		if closed || (loadErr != nil && loadErr.URL != "" && !hnweb.IsSiteURL(loadErr.URL)) {
			return
		}
		c.Post(func() {
			if !closed {
				loadFailed.Set(true)
			}
		})
	})

	ui.OnCleanup(func() {
		closed = true
		offWillNavigate()
		offDidNavigate()
		offDidFinish()
		offDidFail()
		wv.Destroy()
	})

	retry := func() {
		if closed {
			return
		}
		loadFailed.Set(false)
		if err := page.LoadURL(hnweb.LoginURL); err != nil {
			loadFailed.Set(true)
		}
	}
	if err := page.LoadURL(hnweb.LoginURL); err != nil {
		c.Post(func() {
			if !closed {
				loadFailed.Set(true)
			}
		})
	}

	ui.Watch(func() bool {
		return a.account.state.Get().kind == accountSignedIn
	}, func(signedIn, _ bool) {
		if signedIn {
			a.router.Back()
		}
	})

	ui.Column().
		Style(s.Width(s.Fill), s.Height(s.Fill)).
		Children(func() {
			ui.Show(func() bool { return loadFailed.Get() }, func() {
				accountSignInFailedView(retry)
			}, func() {
				ui.WebView(wv).Style(s.Grow(1))
			})
		})
}

// shouldCheckAfterSignIn reports whether a finished page is past HN's
// sign-in form. A failed sign-in stays on /login; a successful one lands
// on the feed, usually /news. Checking only after leaving /login avoids
// asking about the session while the form is still open.
func shouldCheckAfterSignIn(raw string) bool {
	if !hnweb.IsSiteURL(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.TrimSuffix(u.Path, "/") != "/login"
}

func (a *App) accountSignInUnavailableView() {
	accountStatusMessage(
		iconCloudOff,
		locales.AccountSignInUnavailableTitle(),
		locales.AccountSignInUnavailableBody(),
		nil,
	)
}

func accountSignInFailedView(retry func()) {
	accountStatusMessage(
		iconCloudOff,
		locales.AccountSignInUnavailableTitle(),
		locales.AccountSignInFailedBody(),
		retry,
	)
}

func accountStatusMessage(icon *ui.SVG, title, body string, retry func()) {
	ui.Column().
		Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Gap(12),
			s.Padding(32, 32),
		).
		Children(func() {
			ui.Icon(icon).Style(s.Width(44), s.Height(44), s.TextColor(s.Palette.TextMuted))
			ui.Text(title).Style(
				s.FontSize(19),
				s.FontWeight(s.Semibold),
				s.TextAlign(s.Center),
			)
			ui.Text(body).Style(
				s.FontSize(14),
				s.TextColor(s.Palette.TextMuted),
				s.TextAlign(s.Center),
				s.LineHeight(1.4),
				s.MaxWidth(300),
			)
			if retry != nil {
				ui.Box().Style(s.Height(4))
				primaryAction(locales.ActionTryAgain(), nil, retry)
			}
		})
}
