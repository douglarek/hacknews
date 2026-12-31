package app

import (
	"strconv"

	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// accountUpdateSection is the account page's software update block: what
// version this build is, that it follows the canary channel, the latest
// check or download state, and the one action that fits it.
func (a *App) accountUpdateSection(c *ui.Context) {
	u := a.updates
	if u == nil || !u.available() {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(10)).Children(func() {
		ui.Text(locales.SettingsUpdateTitle()).Style(s.FontSize(15), s.FontWeight(s.Semibold))
		ui.Row().Style(accountCardStyle).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(appTitle).Style(s.FontSize(16), s.FontWeight(s.Semibold))
					ui.Text(locales.SettingsUpdateCanary()).Style(
						s.FontSize(11.5),
						s.FontWeight(s.Semibold),
						s.TextColor(brand),
						s.Background(brandWash),
						s.Padding(2, 8),
						s.Radius(6),
						s.NoWrap(true),
					)
				})
				ui.Text(locales.SettingsUpdateVersion(u.currentVersion)).Style(
					s.FontSize(13),
					s.LineHeight(1.35),
				)
				ui.Text(locales.SettingsUpdateCanaryHint()).Style(
					s.FontSize(12.5),
					s.TextColor(s.Palette.TextMuted),
					s.LineHeight(1.35),
				)
			})
		})
		ui.Text(func() string { return updateStatusText(u) }).Style(
			s.FontSize(13),
			s.LineHeight(1.4),
			s.Dynamic(func() s.Attr {
				switch u.phase.Get() {
				case updateAvailable, updateReady, updateNeedsPermission, updateInstalling, updateInstalled, updateFailed:
					return s.TextColor(brand)
				case updateUpToDate:
					return s.TextColor(s.Palette.Text)
				default:
					return s.TextColor(s.Palette.TextMuted)
				}
			}),
		)
		ui.Show(func() bool { return u.phase.Get() == updateDownloading }, func() {
			ui.Row().
				Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(s.Palette.Surface)).
				Children(func() {
					ui.Box().Style(s.Dynamic(func() s.Attr {
						p := u.progress.Get()
						if p < 0 {
							p = 0
						} else if p > 1 {
							p = 1
						}
						return s.Of(s.Height(4), s.Radius(2), s.Background(brandSolid), s.Width(s.Percent(p*100)))
					}))
				})
		})
		ui.Dynamic(func() { updateActionButton(c, u) })
	})
}

func updateStatusText(u *updater) string {
	switch u.phase.Get() {
	case updateChecking:
		return locales.SettingsUpdateChecking()
	case updateUpToDate:
		return locales.SettingsUpdateUpToDate()
	case updateAvailable:
		return locales.SettingsUpdateAvailable(u.latestVersion.Get())
	case updateDownloading:
		p := int(u.progress.Get()*100 + 0.5)
		if p < 0 {
			p = 0
		} else if p > 100 {
			p = 100
		}
		return locales.SettingsUpdateDownloading(strconv.Itoa(p))
	case updateReady:
		return locales.SettingsUpdateReady()
	case updateNeedsPermission:
		return locales.SettingsUpdatePermission()
	case updateInstalling:
		return locales.SettingsUpdateInstalling()
	case updateInstalled:
		return locales.SettingsUpdateInstalled()
	case updateFailed:
		switch u.failure.Get() {
		case updateCheckFailed:
			return locales.SettingsUpdateFailedCheck()
		case updateDownloadFailed:
			return locales.SettingsUpdateFailedDownload()
		case updateChecksumFailed:
			return locales.SettingsUpdateFailedChecksum()
		case updateInstallFailed:
			return locales.SettingsUpdateFailedInstall()
		}
	}
	return locales.SettingsUpdateIdle()
}

// updateActionButton makes the one action that fits the current phase:
// check while there is nothing to install, download while a release is
// available, install once the APK is ready, and the matching retry after a
// failure. It is rebuilt by Dynamic when the phase changes.
func updateActionButton(c *ui.Context, u *updater) {
	phase, failure := u.phase.Get(), u.failure.Get()
	switch phase {
	case updateChecking:
		updateButton(locales.SettingsUpdateCheckingButton(), false, true, nil)
	case updateAvailable:
		updateButton(locales.SettingsUpdateDownload(), true, false, func() { u.download(c) })
	case updateDownloading:
		updateButton(locales.SettingsUpdateDownloadingButton(), true, true, nil)
	case updateReady, updateNeedsPermission, updateInstalling:
		updateButton(locales.SettingsUpdateInstall(), true, false, func() { u.install(c) })
	case updateInstalled:
		// The replacement is installed; this process keeps running the old
		// build until the reader restarts the app.
		return
	case updateFailed:
		switch failure {
		case updateDownloadFailed, updateChecksumFailed:
			updateButton(locales.SettingsUpdateDownloadAgain(), true, false, func() { u.download(c) })
		case updateInstallFailed:
			updateButton(locales.SettingsUpdateInstall(), true, false, func() { u.install(c) })
		default:
			updateButton(locales.SettingsUpdateRetry(), false, false, func() { u.check(c) })
		}
	default: // idle, upToDate
		updateButton(locales.SettingsUpdateCheck(), false, false, func() { u.check(c) })
	}
}

func updateButton(label string, filled, busy bool, onClick func()) {
	btnStyle := outlineButtonStyle
	ink := brand
	if filled {
		btnStyle = filledActionStyle
		ink = onBrand
	}
	btn := ui.ButtonBase().Label(label).Style(btnStyle)
	if busy {
		btn.Disabled(true)
	} else if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		if busy {
			ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(ink), s.NoShrink(true))
		}
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}
