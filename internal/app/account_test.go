package app

import (
	"errors"
	"testing"

	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

func accountSessionOf(t *testing.T, a *App) *fakeAccountSession {
	t.Helper()
	session, ok := a.account.session.(*fakeAccountSession)
	if !ok {
		t.Fatalf("account session is %T, want *fakeAccountSession", a.account.session)
	}
	return session
}

func openAccountPage(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click(locales.AccountWindowTitle()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
}

func TestAccountSignedInAndSignOut(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)

	waitFor(t, tt, "signed-in account", func() bool {
		return a.account.state.Peek().kind == accountSignedIn && tt.HasText("alice")
	})
	for _, want := range []string{
		locales.AccountWindowTitle(),
		locales.AccountSignedInAs(),
		"alice",
		locales.AccountSignOut(),
	} {
		if !tt.HasText(want) {
			t.Errorf("signed-in account page is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText(locales.AccountSignInLead()) {
		t.Errorf("signed-in account page shows the sign-in prompt: %v", tt.Texts())
	}
	if box, ok := tt.Find("alice"); !ok || box.Y > 250 {
		t.Errorf("signed-in username is not near the top: %+v, found %v", box, ok)
	}
	activityBox, activityFound := tt.Find(locales.AccountActivityTitle())
	if !activityFound || activityBox.Y > 300 {
		t.Errorf("activity section is not below the top account section: %+v, found %v", activityBox, activityFound)
	}
	if box, ok := tt.Find(locales.SettingsOpenLinks()); !ok || box.Y <= activityBox.Y {
		t.Errorf("link setting is not below the activity section: %+v, found %v", box, ok)
	}

	if err := tt.Click(locales.AccountSignOut()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "signed-out account after sign out", func() bool {
		return a.account.state.Peek().kind == accountSignedOut && tt.HasText(locales.AccountSignInLead())
	})
	if tt.HasText("alice") {
		t.Errorf("username still shown after signing out: %v", tt.Texts())
	}
	if verify, clear := session.calls(); verify != 1 || clear != 1 {
		t.Errorf("check/sign-out calls = %d/%d, want 1/1", verify, clear)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestAccountCheckFailureAndRetry(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	session.failVerify(errors.New("offline"))
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)

	waitFor(t, tt, "failed account check", func() bool {
		return a.account.state.Peek().kind == accountCheckFailed
	})
	for _, want := range []string{
		locales.AccountCheckFailedTitle(),
		locales.AccountCheckFailedBody(),
		locales.ActionTryAgain(),
	} {
		if !tt.HasText(want) {
			t.Errorf("failed account check is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("alice") || tt.HasText(locales.AccountSignInLead()) {
		t.Errorf("failed check shows an account or sign-in prompt: %v", tt.Texts())
	}

	session.failVerify(nil)
	if err := tt.Click(locales.ActionTryAgain()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "account after retry", func() bool {
		return a.account.state.Peek().kind == accountSignedIn && tt.HasText("alice")
	})
	if verify, _ := session.calls(); verify != 2 {
		t.Errorf("verification calls = %d, want 2", verify)
	}
}

func TestAccountSignOutFailureCanRetry(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	session.signIn("alice")
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-in account", func() bool {
		return a.account.state.Peek().kind == accountSignedIn
	})

	session.failClear(errors.New("cookie store unavailable"))
	if err := tt.Click(locales.AccountSignOut()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "failed sign out", func() bool {
		return a.account.state.Peek().kind == accountSignOutFailed && tt.HasText(locales.AccountSignOutFailed())
	})
	if !tt.HasText("alice") || !tt.HasText(locales.AccountSignOut()) {
		t.Errorf("failed sign out lost the account or retry action: %v", tt.Texts())
	}
	if state := a.account.state.Peek(); state.kind != accountSignOutFailed || state.username != "alice" {
		t.Errorf("account state = %+v, want sign-out failure for alice", state)
	}
	if _, clear := session.calls(); clear != 1 {
		t.Errorf("clear calls = %d, want 1", clear)
	}

	session.failClear(nil)
	if err := tt.Click(locales.AccountSignOut()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "signed out after retry", func() bool {
		return a.account.state.Peek().kind == accountSignedOut && tt.HasText(locales.AccountSignInLead())
	})
	if tt.HasText("alice") {
		t.Errorf("username still shown after signing out: %v", tt.Texts())
	}
	if _, clear := session.calls(); clear != 2 {
		t.Errorf("clear calls = %d, want 2", clear)
	}
}

func TestAccountLinkSetting(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	var saved []int
	a.saveLinkMode = func(mode int) error {
		saved = append(saved, mode)
		return nil
	}
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed out account page", func() bool {
		return a.account.state.Peek().kind == accountSignedOut
	})

	if a.linkMode.Peek() != linkModeInApp {
		t.Fatalf("default link mode = %d, want in-app", a.linkMode.Peek())
	}
	if !tt.Checked(locales.SettingsLinksInApp()) || tt.Checked(locales.SettingsLinksSystem()) {
		t.Errorf("link mode segments are not showing in-app: %v", tt.Texts())
	}
	if !tt.HasText(locales.SettingsLinksInAppHint()) {
		t.Errorf("in-app link hint is missing: %v", tt.Texts())
	}

	if err := tt.Click(locales.SettingsLinksSystem()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "system-browser link mode", func() bool {
		return a.linkMode.Peek() == linkModeSystem && tt.HasText(locales.SettingsLinksSystemHint())
	})
	if len(saved) != 1 || saved[0] != linkModeSystem {
		t.Errorf("saved link modes = %v, want [%d]", saved, linkModeSystem)
	}
	if !tt.Checked(locales.SettingsLinksSystem()) || tt.Checked(locales.SettingsLinksInApp()) {
		t.Errorf("link mode segments are not showing system browser: %v", tt.Texts())
	}

	if err := tt.Click(locales.SettingsLinksInApp()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "in-app link mode again", func() bool {
		return a.linkMode.Peek() == linkModeInApp && tt.HasText(locales.SettingsLinksInAppHint())
	})
	if len(saved) != 2 || saved[1] != linkModeInApp {
		t.Errorf("saved link modes = %v, want [%d %d]", saved, linkModeSystem, linkModeInApp)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestLinkModeSettingValues(t *testing.T) {
	for _, tt := range []struct {
		value string
		mode  int
		ok    bool
	}{
		{linkModeValueInApp, linkModeInApp, true},
		{linkModeValueSystem, linkModeSystem, true},
		{"", 0, false},
		{"never", 0, false},
	} {
		mode, ok := parseLinkModeSetting(tt.value)
		if mode != tt.mode || ok != tt.ok {
			t.Errorf("parseLinkModeSetting(%q) = %d, %v; want %d, %v", tt.value, mode, ok, tt.mode, tt.ok)
		}
	}
	if linkModeSettingValue(linkModeSystem) != linkModeValueSystem ||
		linkModeSettingValue(linkModeInApp) != linkModeValueInApp {
		t.Errorf("link mode values do not round-trip")
	}
}

func TestAccountAutoTranslateSetting(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	var saved []int
	a.saveAutoTranslate = func(mode int) error {
		saved = append(saved, mode)
		return nil
	}
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed out account page", func() bool {
		return a.account.state.Peek().kind == accountSignedOut
	})

	if a.autoTranslate.Peek() != autoTranslateOff {
		t.Fatalf("default auto-translate mode = %d, want off", a.autoTranslate.Peek())
	}
	if !tt.Checked(locales.SettingsAutoTranslateOff()) ||
		tt.Checked(locales.SettingsAutoTranslateStory()) ||
		tt.Checked(locales.SettingsAutoTranslateAll()) {
		t.Errorf("auto-translate segments are not showing off: %v", tt.Texts())
	}
	if !tt.HasText(locales.SettingsAutoTranslateOffHint()) {
		t.Errorf("off auto-translate hint is missing: %v", tt.Texts())
	}

	if err := tt.Click(locales.SettingsAutoTranslateStory()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "auto-translate story mode", func() bool {
		return a.autoTranslate.Peek() == autoTranslateStory &&
			tt.HasText(locales.SettingsAutoTranslateStoryHint())
	})
	if !tt.Checked(locales.SettingsAutoTranslateStory()) || tt.Checked(locales.SettingsAutoTranslateOff()) {
		t.Errorf("auto-translate segments are not showing story mode: %v", tt.Texts())
	}
	if len(saved) != 1 || saved[0] != autoTranslateStory {
		t.Errorf("saved auto-translate modes = %v, want [%d]", saved, autoTranslateStory)
	}

	if err := tt.Click(locales.SettingsAutoTranslateAll()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "auto-translate all mode", func() bool {
		return a.autoTranslate.Peek() == autoTranslateAll &&
			tt.HasText(locales.SettingsAutoTranslateAllHint())
	})
	if len(saved) != 2 || saved[1] != autoTranslateAll {
		t.Errorf("saved auto-translate modes = %v, want [%d %d]", saved, autoTranslateStory, autoTranslateAll)
	}

	if err := tt.Click(locales.SettingsAutoTranslateOff()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "auto-translate off again", func() bool {
		return a.autoTranslate.Peek() == autoTranslateOff &&
			tt.HasText(locales.SettingsAutoTranslateOffHint())
	})
	if len(saved) != 3 || saved[2] != autoTranslateOff {
		t.Errorf("saved auto-translate modes = %v, want [%d %d %d]", saved, autoTranslateStory, autoTranslateAll, autoTranslateOff)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestAccountRechecksWhenReturningFromSignIn(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	session := accountSessionOf(t, a)
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed out account page", func() bool {
		return a.account.state.Peek().kind == accountSignedOut
	})

	if err := tt.Click(locales.AccountSignInTitle()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	// Stand in for the WebView's sign-in: the cookies arrive while the
	// login route is in front, then the reader comes back to the account.
	session.signIn("alice")
	if err := tt.Click(locales.ActionBack()); err != nil {
		t.Fatal(err)
	}
	settleRoute(tt)
	waitFor(t, tt, "account rechecked after returning", func() bool {
		return a.account.state.Peek().kind == accountSignedIn && tt.HasText("alice")
	})
	if verify, _ := session.calls(); verify != 1 {
		t.Errorf("verification calls = %d, want 1", verify)
	}
}

func TestAccountKeepsKnownUserWhenCheckFails(t *testing.T) {
	m := newAccountModel(newFakeAccountSession())
	defer m.Close()

	m.state.Set(accountState{kind: accountSignedIn, username: "alice"})
	m.apply(m.gen, hnweb.Account{}, errors.New("offline"))
	if state := m.state.Peek(); state.kind != accountSignedIn || state.username != "alice" {
		t.Errorf("state after failed recheck = %+v, want signed-in alice", state)
	}

	m.state.Set(accountState{kind: accountSignedIn, username: "alice"})
	m.apply(m.gen, hnweb.Account{}, hnweb.ErrSignedOut)
	if state := m.state.Peek(); state.kind != accountSignedOut {
		t.Errorf("state after signed-out answer = %+v, want signed out", state)
	}

	m.apply(m.gen, hnweb.Account{}, errors.New("offline"))
	if state := m.state.Peek(); state.kind != accountCheckFailed {
		t.Errorf("state after failed check of a signed-out account = %+v, want check failed", state)
	}
}

func TestShouldCheckAfterSignIn(t *testing.T) {
	tests := []struct {
		url  string
		want bool
	}{
		{"https://news.ycombinator.com/news", true},
		{"https://news.ycombinator.com/", true},
		{"https://news.ycombinator.com/item?id=1", true},
		{"https://news.ycombinator.com/login?goto=news", false},
		{"https://news.ycombinator.com/login/", false},
		{"http://news.ycombinator.com/news", false},
		{"https://evil.example/news", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := shouldCheckAfterSignIn(tt.url); got != tt.want {
			t.Errorf("shouldCheckAfterSignIn(%q) = %v, want %v", tt.url, got, tt.want)
		}
	}
}
