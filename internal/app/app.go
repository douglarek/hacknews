package app

import (
	"context"
	"strconv"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// appTitle names the app where the system needs a window title. The feed
// shell draws its own row of feed tabs and account entry; story and Focus
// pages draw a top bar with a back button.
const appTitle = "Hacknews"

// API is the part of the Hacker News client the app uses. Tests replace
// it with an in-memory feed so views load without a network.
type API interface {
	Feed(ctx context.Context, feed hn.Feed) ([]int, error)
	FeedFresh(ctx context.Context, feed hn.Feed) ([]int, error)
	Item(ctx context.Context, id int) (hn.Item, error)
	ItemFresh(ctx context.Context, id int) (hn.Item, error)
}

// storyRoute is what a story route needs to build its screen: the item
// the feed already has, and the feed it was opened from.
type storyRoute struct {
	story hn.Item
	tab   *feedTab
}

// App is the reader's model: the five feeds, their shared router and the
// stories routes refer to. Create it with New on the main thread.
type App struct {
	api   API
	feeds []*feedTab
	tab   *ui.Signal[int]
	// pages is where the horizontal strip of feed panes rests: swiping it
	// moves to a neighboring feed, and tapping a top feed tab scrolls it to
	// the chosen one.
	pages  *ui.ScrollState
	router *ui.Router
	win    *mygo.Window
	// rootActive follows whether the feed shell is the page in front. The
	// feeds use it so a hidden tab or a page beneath a story never starts
	// loading more stories on its own.
	rootActive *ui.Signal[bool]

	// stories are the items routes can show. They come from the feed row
	// that opened them; routes carry only ids.
	stories map[int]storyRoute

	// share opens the system share sheet. It is a field so tests can record
	// what would be shared without a real window.
	share func(win *mygo.Window, o mygo.ShareOptions) error

	// account is the native account screen's state and the bridge to the
	// WebView cookie store.
	account *accountModel

	// updates owns the canary updater's state, shared by the account page
	// builds and surviving its visits.
	updates *updater

	// translator turns the title, self text and comments into the language
	// the app is showing. The client keeps the session's translation cache.
	translator textTranslator

	// linkMode is where external links open: in the app's browser or in
	// the system browser. New sets the production persistence hooks;
	// tests can leave them nil or replace the saver.
	linkMode     *ui.Signal[int]
	loadLinkMode func() (int, bool)
	saveLinkMode func(int) error
	// autoTranslate is how much opens translated automatically: off, story
	// only, or story and comments. Like linkMode it is saved in preferences.
	autoTranslate     *ui.Signal[int]
	loadAutoTranslate func() (int, bool)
	saveAutoTranslate func(int) error
	// browser is the open link browser. It lives in an overlay above the
	// story page, so that page can split around it as it opens and closes.
	browser *ui.Signal[*browserSession]
	// browserSplit is how far the browser has opened over the source page:
	// 0 at rest, 1 with the browser filling the window. shellView makes it,
	// in the window.
	browserSplit *ui.Animated
	// browserDismiss lifts the browser's content with the pointer while
	// the source handle is dragged up to close it, so the handle follows
	// the finger as the story page comes back underneath. shellView makes
	// it too; at rest it is 0.
	browserDismiss *ui.Animated
}

// New builds an App whose feed requests go to api and whose account
// session is checked through web.
func New(api API, web *hnweb.Client) *App {
	a := newApp(api, webSession{client: web})
	a.loadLinkMode = loadLinkModeSetting
	a.saveLinkMode = saveLinkModeSetting
	a.loadAutoTranslate = loadAutoTranslateSetting
	a.saveAutoTranslate = saveAutoTranslateSetting
	return a
}

func newApp(api API, session accountSession) *App {
	a := &App{
		api:           api,
		tab:           ui.NewSignal(0),
		pages:         ui.NewScrollState(),
		router:        ui.NewRouter("/"),
		rootActive:    ui.NewSignal(true),
		stories:       make(map[int]storyRoute),
		account:       newAccountModel(session),
		updates:       newDefaultUpdater(),
		translator:    newDefaultTranslator(),
		linkMode:      ui.NewSignal(linkModeInApp),
		autoTranslate: ui.NewSignal(autoTranslateOff),
		browser:       ui.NewSignal[*browserSession](nil),
		share: func(win *mygo.Window, o mygo.ShareOptions) error {
			return win.Share(o)
		},
	}
	for i, feed := range []hn.Feed{hn.FeedTop, hn.FeedNew, hn.FeedBest, hn.FeedAsk, hn.FeedShow} {
		a.feeds = append(a.feeds, &feedTab{
			index:  i,
			feed:   feed,
			model:  newFeedModel(api, feed),
			scroll: ui.NewScrollState(),
		})
	}
	return a
}

// Setup makes one full-screen window. Its root is a router: "/" is the
// feed shell with the five feed tabs and the account entry, while story,
// Focus, account and sign-in pages are pushed over it. The in-app browser
// is an overlay on the story page, not a route. A single window has no
// native top bar; the feed shell and detail pages draw their own.
func (a *App) Setup() {
	a.loadSettings()
	a.updates.connectInstaller()
	a.updates.cleanupCache()
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:    appTitle,
		Width:    420,
		Height:   900,
		MinWidth: 320,
		Content:  ui.View(func() { a.shellView() }),
	})
}

// openStory pushes a story's discussion over the feed it came from. The
// feed shell stays mounted underneath, keeping every tab's scroll state.
func (a *App) openStory(t *feedTab, story hn.Item) {
	a.stories[story.ID] = storyRoute{story: story, tab: t}
	a.router.Push("/story/" + strconv.Itoa(story.ID))
}

// openFocus pushes a thread of its own, rooted at one comment. Deep replies
// become top-level comments, so their text gets the full width of a phone
// instead of spending it on indentation. The story page underneath stays
// mounted, so going back returns to the same place in the discussion.
func (a *App) openFocus(parent *storyDetail, node *commentNode) {
	story := parent.story.Peek()
	a.stories[story.ID] = storyRoute{story: story, tab: parent.tab}
	a.router.Push("/story/" + strconv.Itoa(story.ID) + "/thread/" + strconv.Itoa(node.id))
}
