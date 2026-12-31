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

const (
	autoTranslateOff = iota
	autoTranslateStory
	autoTranslateAll
)

const (
	autoTranslatePreferenceKey = "autoTranslate"
	autoTranslateValueOff      = "off"
	autoTranslateValueStory    = "story"
	autoTranslateValueAll      = "all"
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

// loadAutoTranslateSetting reads how much content opens translated. A missing
// or unknown value leaves the default, off.
func loadAutoTranslateSetting() (int, bool) {
	var value string
	if !preferences.Get(autoTranslatePreferenceKey, &value) {
		return 0, false
	}
	return parseAutoTranslateSetting(value)
}

func saveAutoTranslateSetting(mode int) error {
	return preferences.Set(autoTranslatePreferenceKey, autoTranslateSettingValue(mode))
}

func parseAutoTranslateSetting(value string) (int, bool) {
	switch value {
	case autoTranslateValueOff:
		return autoTranslateOff, true
	case autoTranslateValueStory:
		return autoTranslateStory, true
	case autoTranslateValueAll:
		return autoTranslateAll, true
	default:
		return 0, false
	}
}

func autoTranslateSettingValue(mode int) string {
	switch mode {
	case autoTranslateStory:
		return autoTranslateValueStory
	case autoTranslateAll:
		return autoTranslateValueAll
	default:
		return autoTranslateValueOff
	}
}

// loadSettings applies saved preferences before the window's views are
// built. It runs from Setup, after the app is ready to use its data
// directory.
func (a *App) loadSettings() {
	if a.loadLinkMode != nil {
		if mode, ok := a.loadLinkMode(); ok {
			a.linkMode.Set(mode)
		}
	}
	if a.loadAutoTranslate != nil {
		if mode, ok := a.loadAutoTranslate(); ok {
			a.autoTranslate.Set(mode)
		}
	}
}
