package app

import "github.com/egoist/mygo/plugins/preferences"

const (
	linkModeInApp = iota
	linkModeSystem
)

const (
	linkModePreferenceKey = "openLinks"
	linkModeValueInApp    = "in-app"
	linkModeValueSystem   = "system"
)

// loadLinkModeSetting reads the saved link mode. A missing or unknown value
// leaves the default, in-app.
func loadLinkModeSetting() (int, bool) {
	var value string
	if !preferences.Get(linkModePreferenceKey, &value) {
		return 0, false
	}
	return parseLinkModeSetting(value)
}

func saveLinkModeSetting(mode int) error {
	return preferences.Set(linkModePreferenceKey, linkModeSettingValue(mode))
}

func parseLinkModeSetting(value string) (int, bool) {
	switch value {
	case linkModeValueInApp:
		return linkModeInApp, true
	case linkModeValueSystem:
		return linkModeSystem, true
	default:
		return 0, false
	}
}

func linkModeSettingValue(mode int) string {
	if mode == linkModeSystem {
		return linkModeValueSystem
	}
	return linkModeValueInApp
}

// loadSettings applies saved preferences before the window's views are
// built. It runs from Setup, after the app is ready to use its data
// directory.
func (a *App) loadSettings() {
	if a.loadLinkMode == nil {
		return
	}
	if mode, ok := a.loadLinkMode(); ok {
		a.linkMode.Set(mode)
	}
}
