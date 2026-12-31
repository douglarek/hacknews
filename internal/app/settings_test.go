package app

import "testing"

func TestLoadSettings(t *testing.T) {
	a := newTestApp(newFakeAPI())
	a.loadLinkMode = func() (int, bool) { return linkModeSystem, true }
	a.loadSettings()
	if got := a.linkMode.Peek(); got != linkModeSystem {
		t.Errorf("loaded link mode = %d, want system", got)
	}

	before := a.linkMode.Peek()
	a.loadLinkMode = func() (int, bool) { return 0, false }
	a.loadSettings()
	if got := a.linkMode.Peek(); got != before {
		t.Errorf("missing preference changed link mode from %d to %d", before, got)
	}
}

func TestLoadAutoTranslateSetting(t *testing.T) {
	a := newTestApp(newFakeAPI())
	a.loadAutoTranslate = func() (int, bool) { return autoTranslateAll, true }
	a.loadSettings()
	if got := a.autoTranslate.Peek(); got != autoTranslateAll {
		t.Errorf("loaded auto-translate mode = %d, want all", got)
	}

	before := a.autoTranslate.Peek()
	a.loadAutoTranslate = func() (int, bool) { return 0, false }
	a.loadSettings()
	if got := a.autoTranslate.Peek(); got != before {
		t.Errorf("missing preference changed auto-translate mode from %d to %d", before, got)
	}
}

func TestAutoTranslateSettingValues(t *testing.T) {
	for _, tt := range []struct {
		value string
		mode  int
		ok    bool
	}{
		{autoTranslateValueOff, autoTranslateOff, true},
		{autoTranslateValueStory, autoTranslateStory, true},
		{autoTranslateValueAll, autoTranslateAll, true},
		{"", 0, false},
		{"never", 0, false},
	} {
		mode, ok := parseAutoTranslateSetting(tt.value)
		if mode != tt.mode || ok != tt.ok {
			t.Errorf("parseAutoTranslateSetting(%q) = %d, %v; want %d, %v", tt.value, mode, ok, tt.mode, tt.ok)
		}
	}
	for _, mode := range []int{autoTranslateOff, autoTranslateStory, autoTranslateAll} {
		value := autoTranslateSettingValue(mode)
		if got, ok := parseAutoTranslateSetting(value); !ok || got != mode {
			t.Errorf("auto-translate mode %d does not round-trip through %q", mode, value)
		}
	}
}
