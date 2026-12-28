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
