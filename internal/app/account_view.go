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
	ui.ScrollView().
		Style(s.Grow(1)).
		Scrollbars(false).
		Children(func() {
			ui.Column().
				Style(
					s.Width(s.Fill),
					s.Align(s.Start),
					s.Gap(20),
					s.Padding(20, 20, 24, 20),
				).
				Children(func() {
					ui.Dynamic(func() {
						state := a.account.state.Get()
						switch state.kind {
						case accountChecking:
							accountCheckingView()
						case accountSignedOut:
							a.accountSignedOutView()
						case accountSignedIn, accountSignOutFailed:
							a.accountSignedInView(state)
						case accountCheckFailed:
							a.accountCheckFailedView()
						}
					})
					ui.Show(func() bool { return activitySignedIn(a.account.state.Get()) }, func() {
						separator()
						a.accountActivitySection()
					})
					separator()
					a.accountLinkSetting(c)
					separator()
					a.accountAutoTranslateSetting(c)
					if a.updates != nil && a.updates.available() {
						separator()
						a.accountUpdateSection(c)
					}
				})
		})
}

func accountAvatar(icon *ui.SVG, failed bool) ui.Element {
	background := brandWash
	color := brand
	if failed {
		background = s.Palette.Surface
		color = s.Palette.TextMuted
	}
	badge := ui.Box().Style(
		s.Width(48),
		s.Height(48),
		s.Radius(24),
		s.Background(background),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	)
	badge.Children(func() {
		ui.Icon(icon).Style(s.Width(24), s.Height(24), s.TextColor(color))
	})
	return badge
}

func accountCheckingView() {
	ui.Row().Style(accountCardStyle).Children(func() {
		accountAvatar(iconUser, false)
		ui.Text(locales.AccountChecking()).Style(
			s.Grow(1),
			s.MinWidth(0),
			s.FontSize(14),
			s.TextColor(s.Palette.TextMuted),
			s.LineHeight(1.4),
		)
	})
}

func (a *App) accountSignedOutView() {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(14)).Children(func() {
		ui.Row().Style(accountCardStyle).Children(func() {
			accountAvatar(iconUser, false)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(locales.AccountSignInLead()).Style(
					s.FontSize(18),
					s.FontWeight(s.Semibold),
					s.LineHeight(1.25),
				)
				ui.Text(locales.AccountSignInBody()).Style(
					s.FontSize(13),
					s.TextColor(s.Palette.TextMuted),
					s.LineHeight(1.35),
				)
			})
		})
		primaryAction(locales.AccountSignInTitle(), nil, func() {
			a.router.Push("/account/login")
		})
	})
}

func (a *App) accountSignedInView(state accountState) {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(10)).Children(func() {
		ui.Row().Style(accountCardStyle).Children(func() {
			accountAvatar(iconUser, false)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(locales.AccountSignedInAs()).Style(
					s.FontSize(12.5),
					s.TextColor(s.Palette.TextMuted),
				)
				ui.Text(state.username).Style(
					s.FontSize(18),
					s.FontWeight(s.Semibold),
					s.LineHeight(1.22),
					s.MaxLines(1),
				)
			})
			outlineAction(locales.AccountSignOut(), a.account.SignOut)
		})
		if state.kind == accountSignOutFailed {
			ui.Text(locales.AccountSignOutFailed()).Style(
				s.FontSize(13.5),
				s.TextColor(s.Palette.TextMuted),
				s.LineHeight(1.35),
			)
		}
	})
}

func (a *App) accountCheckFailedView() {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(14)).Children(func() {
		ui.Row().Style(accountCardStyle).Children(func() {
			accountAvatar(iconCloudOff, true)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(locales.AccountCheckFailedTitle()).Style(
					s.FontSize(19),
					s.FontWeight(s.Semibold),
					s.LineHeight(1.25),
				)
				ui.Text(locales.AccountCheckFailedBody()).Style(
					s.FontSize(13.5),
					s.TextColor(s.Palette.TextMuted),
					s.LineHeight(1.4),
				)
			})
		})
		primaryAction(locales.ActionTryAgain(), nil, a.account.Retry)
	})
}

func (a *App) accountLinkSetting(c *ui.Context) {
	saved := false
	ui.Watch(a.linkMode.Get, func(mode, _ int) {
		if !saved {
			saved = true
			return
		}
		if a.saveLinkMode == nil {
			return
		}
		if err := a.saveLinkMode(mode); err != nil {
			appToast(c, toastKindError, locales.SettingsSaveFailed())
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(locales.SettingsOpenLinks()).Style(
			s.FontSize(14),
			s.FontWeight(s.Semibold),
		)
		choice := ui.SegmentedBase(a.linkMode)
		choice.Group.Label(locales.SettingsOpenLinks()).Style(settingsTrackStyle).Children(func() {
			for _, option := range []struct {
				label string
				mode  int
			}{
				{locales.SettingsLinksInApp(), linkModeInApp},
				{locales.SettingsLinksSystem(), linkModeSystem},
			} {
				option := option
				choice.Segment().Label(option.label).Style(settingsOptionStyle).Children(func() {
					ui.Show(func() bool { return a.linkMode.Get() == option.mode }, func() {
						ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.TextColor(brand), s.NoShrink(true))
					})
					ui.Text(option.label).Style(
						s.FontSize(14),
						s.NoWrap(true),
						s.Dynamic(func() s.Attr {
							if a.linkMode.Get() == option.mode {
								return s.FontWeight(s.Semibold)
							}
							return s.FontWeight(s.Medium)
						}),
					)
				})
			}
		})
		ui.Text(func() string {
			if a.linkMode.Get() == linkModeInApp {
				return locales.SettingsLinksInAppHint()
			}
			return locales.SettingsLinksSystemHint()
		}).Style(
			s.FontSize(12),
			s.TextColor(s.Palette.TextMuted),
			s.LineHeight(1.35),
		)
	})
}

func (a *App) accountAutoTranslateSetting(c *ui.Context) {
	saved := false
	ui.Watch(a.autoTranslate.Get, func(mode, _ int) {
		if !saved {
			saved = true
			return
		}
		if a.saveAutoTranslate == nil {
			return
		}
		if err := a.saveAutoTranslate(mode); err != nil {
			appToast(c, toastKindError, locales.SettingsSaveFailed())
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(locales.SettingsAutoTranslate()).Style(
			s.FontSize(14),
			s.FontWeight(s.Semibold),
		)
		choice := ui.SegmentedBase(a.autoTranslate)
		choice.Group.Label(locales.SettingsAutoTranslate()).Style(settingsTrackStyle).Children(func() {
			for _, option := range []struct {
				label string
				mode  int
			}{
				{locales.SettingsAutoTranslateOff(), autoTranslateOff},
				{locales.SettingsAutoTranslateStory(), autoTranslateStory},
				{locales.SettingsAutoTranslateAll(), autoTranslateAll},
			} {
				option := option
				choice.Segment().Label(option.label).Style(settingsOptionStyle).Children(func() {
					ui.Show(func() bool { return a.autoTranslate.Get() == option.mode }, func() {
						ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.TextColor(brand), s.NoShrink(true))
					})
					ui.Text(option.label).Style(
						s.FontSize(14),
						s.NoWrap(true),
						s.Dynamic(func() s.Attr {
							if a.autoTranslate.Get() == option.mode {
								return s.FontWeight(s.Semibold)
							}
							return s.FontWeight(s.Medium)
						}),
					)
				})
			}
		})
		ui.Text(func() string {
			switch a.autoTranslate.Get() {
			case autoTranslateStory:
				return locales.SettingsAutoTranslateStoryHint()
			case autoTranslateAll:
				return locales.SettingsAutoTranslateAllHint()
			default:
				return locales.SettingsAutoTranslateOffHint()
			}
		}).Style(
			s.FontSize(12),
			s.TextColor(s.Palette.TextMuted),
			s.LineHeight(1.35),
		)
	})
}

// accountLoginPage loads Hacker News' own sign-in page as an untrusted
// page, refuses every other origin, and asks the session bridge to check
// the cookies after a navigation away from the sign-in form. The in-app
// browser is the app's other web view.
func (a *App) accountLoginPage(r *ui.Route) {
	c := ui.Current()
	r.KeepAlive(false)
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
		return r.Active() && a.account.state.Get().kind == accountSignedIn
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
	statusMessage(
		iconCloudOff,
		locales.AccountSignInUnavailableTitle(),
		locales.AccountSignInUnavailableBody(),
		nil,
	)
}

func accountSignInFailedView(retry func()) {
	statusMessage(
		iconCloudOff,
		locales.AccountSignInUnavailableTitle(),
		locales.AccountSignInFailedBody(),
		retry,
	)
}

func statusMessage(icon *ui.SVG, title, body string, retry func()) {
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
