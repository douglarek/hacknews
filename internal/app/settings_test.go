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
