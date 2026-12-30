package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// accountCheckTimeout bounds one sign-in check. The web client has its own
// timeout too; this one covers a client the app did not configure.
const accountCheckTimeout = 20 * time.Second

// accountSession is the bridge between the WebView's cookies and the Go
// client. Cookies and Clear run on the UI thread because they use the
// platform's cookie store; Verify runs on a worker goroutine.
type accountSession interface {
	Cookies() ([]*http.Cookie, error)
	Verify(ctx context.Context, cookies []*http.Cookie) (hnweb.Account, error)
	Activity(ctx context.Context, cookies []*http.Cookie, username string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error)
	ItemActionStates(ctx context.Context, cookies []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error)
	PerformAction(ctx context.Context, cookies []*http.Cookie, link, referer string) (map[int]hnweb.ItemActions, error)
	PostComment(ctx context.Context, cookies []*http.Cookie, parentID, storyID int, text string) error
	CommentEditText(ctx context.Context, cookies []*http.Cookie, commentID int) (string, error)
	EditComment(ctx context.Context, cookies []*http.Cookie, commentID int, text string) error
	DeleteComment(ctx context.Context, cookies []*http.Cookie, commentID, storyID int) error
	DeleteStory(ctx context.Context, cookies []*http.Cookie, storyID int) error
	SubmitStory(ctx context.Context, cookies []*http.Cookie, title, link, text string) (hnweb.SubmittedStory, error)
	Clear() error
}

// webSession reads Hacker News cookies from MyGo's shared WebView cookie
// store and checks them through hnweb. Passwords never pass through it.
type webSession struct {
	client *hnweb.Client
}

func (s webSession) Cookies() ([]*http.Cookie, error) {
	// Android's WebView lists cookies only for a URL, so ask for the cookies
	// a request to HN's news page would send. hnweb then narrows them by
	// domain/path/Secure again before sending anything.
	stored, err := mygo.Cookies.List(mygo.CookieFilter{URL: hnweb.DefaultBaseURL + "/news"})
	if err != nil {
		return nil, fmt.Errorf("read Hacker News cookies: %w", err)
	}
	cookies := make([]*http.Cookie, 0, len(stored))
	for _, c := range stored {
		cookies = append(cookies, &http.Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Expires:  c.Expires,
			Secure:   c.Secure,
			HttpOnly: c.HTTPOnly,
		})
	}
	return cookies, nil
}

func (s webSession) Verify(ctx context.Context, cookies []*http.Cookie) (hnweb.Account, error) {
	return s.client.NewSession(cookies).Verify(ctx)
}

func (s webSession) Activity(ctx context.Context, cookies []*http.Cookie, username string, req hnweb.ActivityRequest) (hnweb.ActivityPage, error) {
	return s.client.NewSession(cookies).Activity(ctx, username, req)
}

func (s webSession) ItemActionStates(ctx context.Context, cookies []*http.Cookie, itemID int) (map[int]hnweb.ItemActions, error) {
	return s.client.NewSession(cookies).ItemActionStates(ctx, itemID)
}

func (s webSession) PerformAction(ctx context.Context, cookies []*http.Cookie, link, referer string) (map[int]hnweb.ItemActions, error) {
	return s.client.NewSession(cookies).PerformAction(ctx, link, referer)
}

func (s webSession) PostComment(ctx context.Context, cookies []*http.Cookie, parentID, storyID int, text string) error {
	return s.client.NewSession(cookies).PostComment(ctx, parentID, storyID, text)
}

func (s webSession) CommentEditText(ctx context.Context, cookies []*http.Cookie, commentID int) (string, error) {
	return s.client.NewSession(cookies).CommentEditText(ctx, commentID)
}

func (s webSession) EditComment(ctx context.Context, cookies []*http.Cookie, commentID int, text string) error {
	return s.client.NewSession(cookies).EditComment(ctx, commentID, text)
}

func (s webSession) DeleteComment(ctx context.Context, cookies []*http.Cookie, commentID, storyID int) error {
	return s.client.NewSession(cookies).DeleteComment(ctx, commentID, storyID)
}

func (s webSession) SubmitStory(ctx context.Context, cookies []*http.Cookie, title, link, text string) (hnweb.SubmittedStory, error) {
	return s.client.NewSession(cookies).SubmitStory(ctx, title, link, text)
}

func (s webSession) DeleteStory(ctx context.Context, cookies []*http.Cookie, storyID int) error {
	return s.client.NewSession(cookies).DeleteStory(ctx, storyID)
}

func (s webSession) Clear() error {
	// The in-app browser can hold cookies for other sites too, so sign out
	// only Hacker News. Android's WebView lists cookies per URL, not per
	// domain; the session cookie's path is "/", which the site root lists.
	targets := []string{
		hnweb.DefaultBaseURL + "/",
		hnweb.DefaultBaseURL + "/news",
	}
	type cookieKey struct {
		name, domain, path string
	}
	seen := make(map[cookieKey]struct{})
	var errs []error
	for _, target := range targets {
		stored, err := mygo.Cookies.List(mygo.CookieFilter{URL: target})
		if err != nil {
			errs = append(errs, fmt.Errorf("read Hacker News cookies: %w", err))
			continue
		}
		for _, c := range stored {
			key := cookieKey{name: c.Name, domain: c.Domain, path: c.Path}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if err := mygo.Cookies.Delete(c); err != nil {
				errs = append(errs, fmt.Errorf("delete a Hacker News cookie: %w", err))
			}
		}
	}
	return errors.Join(errs...)
}

type accountKind uint8

const (
	accountChecking accountKind = iota
	accountSignedOut
	accountSignedIn
	accountCheckFailed
	accountSignOutFailed
)

type accountState struct {
	kind     accountKind
	username string
}

// accountModel owns the shown sign-in state. It asks the web session who
// the cookies belong to; it never reads or stores a password.
type accountModel struct {
	session accountSession
	state   *ui.Signal[accountState]

	c      *ui.Context
	ctx    context.Context
	stop   context.CancelFunc
	check  context.CancelFunc
	gen    int
	closed bool
}

func newAccountModel(session accountSession) *accountModel {
	ctx, stop := context.WithCancel(context.Background())
	return &accountModel{
		session: session,
		state:   ui.NewSignal(accountState{kind: accountChecking}),
		ctx:     ctx,
		stop:    stop,
	}
}

func (m *accountModel) Close() {
	if m.closed {
		return
	}
	m.closed = true
	if m.check != nil {
		m.check()
	}
	m.stop()
}

// Start checks the cookies when the account page is shown. It is safe to
// call again when the window's view is rebuilt; the previous check is
// canceled and its result ignored.
func (m *accountModel) Start(c *ui.Context) {
	if m.closed || c == nil {
		return
	}
	m.c = c
	m.launch(c)
}

// Refresh checks the cookies after the sign-in view reports a page load.
func (m *accountModel) Refresh(c *ui.Context) {
	if m.closed || c == nil {
		return
	}
	m.c = c
	m.launch(c)
}

// Retry shows the checking state again after a failed check.
func (m *accountModel) Retry() {
	if m.closed || m.c == nil || m.state.Peek().kind != accountCheckFailed {
		return
	}
	m.state.Set(accountState{kind: accountChecking})
	m.launch(m.c)
}

func (m *accountModel) launch(c *ui.Context) {
	if m.closed {
		return
	}
	if m.check != nil {
		m.check()
	}
	ctx, cancel := context.WithTimeout(m.ctx, accountCheckTimeout)
	m.check = cancel
	m.gen++
	gen := m.gen
	// Reading the platform cookie store is a UI-thread operation; only the
	// HTTP check goes to the worker goroutine.
	cookies, cookieErr := m.session.Cookies()
	go func() {
		var account hnweb.Account
		err := cookieErr
		switch {
		case err != nil:
		case len(cookies) == 0:
			err = hnweb.ErrSignedOut
		default:
			account, err = m.session.Verify(ctx, cookies)
		}
		cancel()
		c.Post(func() {
			m.apply(gen, account, err)
		})
	}()
}

func (m *accountModel) apply(gen int, account hnweb.Account, err error) {
	if m.closed || gen != m.gen {
		return
	}
	previous := m.state.Peek()
	switch {
	case err == nil && account.Username != "":
		m.state.Set(accountState{kind: accountSignedIn, username: account.Username})
	case err == nil:
		m.state.Set(accountState{kind: accountCheckFailed})
	case errors.Is(err, hnweb.ErrSignedOut):
		m.state.Set(accountState{kind: accountSignedOut})
	case previous.kind == accountSignedIn || previous.kind == accountSignOutFailed:
		// The account was already known. A network failure while checking
		// it again should not replace a usable signed-in screen.
	default:
		m.state.Set(accountState{kind: accountCheckFailed})
	}
}

// SignOut forgets the Hacker News cookies. If clearing them fails, the
// account stays on screen so the action can be retried.
func (m *accountModel) SignOut() {
	if m.closed {
		return
	}
	previous := m.state.Peek()
	if previous.kind != accountSignedIn && previous.kind != accountSignOutFailed {
		return
	}
	if m.check != nil {
		m.check()
	}
	m.gen++
	if err := m.session.Clear(); err != nil {
		m.state.Set(accountState{kind: accountSignOutFailed, username: previous.username})
		return
	}
	m.state.Set(accountState{kind: accountSignedOut})
}
