package app

import (
	"strings"
	"time"
	"unicode"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type linkSourceKind uint8

const (
	linkSourceStory linkSourceKind = iota
	linkSourceComment
)

const (
	linkSourceBodyLimit = 600

	// browserSourceHandleHeight is the top strip of the source sheet, where
	// the reader drags it down to give the page more room. The handle sits
	// inside the sheet, so that its grabber and the source's top padding
	// keep the expanded card the same shape on every page.
	browserSourceHandleHeight float32 = 28
	// browserSourceDragSlop is how far a press may wander before it stops
	// being a tap of the handle and becomes a drag of the sheet.
	browserSourceDragSlop float32 = 4
	// browserSourceDismissPull is how far the fully open handle must be
	// pulled up before letting go dismisses the browser.
	browserSourceDismissPull float32 = 48
	// browserControlSize is the side of the round toolbar controls and of
	// the icon button inside the domain pill, in DIPs.
	browserControlSize float32 = 40
)

// linkSource is the story or comment that held the link being read. It is
// snapshot when the link opens: the browser page shows it at the bottom
// while the reader moves through the web page.
type linkSource struct {
	kind       linkSourceKind
	author     string
	title      string
	body       string
	domain     string
	points     int
	comments   int
	shareURL   string
	shareTitle string
	tab        *feedTab
}

func (d *storyDetail) linkSourceForStory(story hn.Item, title string) linkSource {
	title = strings.TrimSpace(title)
	if title == "" {
		title = locales.FeedUntitled()
	}
	return linkSource{
		kind:       linkSourceStory,
		author:     strings.TrimSpace(story.By),
		title:      title,
		domain:     story.Domain(),
		points:     story.Score,
		comments:   commentTotal(story),
		shareURL:   storyTarget(story),
		shareTitle: title,
		tab:        d.tab,
	}
}

func (d *storyDetail) linkSourceForComment(story hn.Item, n *commentNode, blocks []hnhtml.Block) linkSource {
	title := strings.TrimSpace(story.Title)
	body := linkSourceText(blocks)
	if body == "" {
		body = title
	}
	return linkSource{
		kind:       linkSourceComment,
		author:     commentAuthor(n.item),
		title:      title,
		body:       clipLinkSourceText(body),
		shareURL:   n.item.HackerNewsURL(),
		shareTitle: title,
		tab:        d.tab,
	}
}

func linkSourceText(blocks []hnhtml.Block) string {
	var b strings.Builder
	for i, block := range blocks {
		if i > 0 {
			b.WriteByte('\n')
		}
		if block.Kind == hnhtml.Code {
			b.WriteString(block.Code)
			continue
		}
		for _, run := range block.Runs {
			b.WriteString(run.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

func clipLinkSourceText(text string) string {
	runes := []rune(text)
	if len(runes) <= linkSourceBodyLimit {
		return text
	}
	return string(runes[:linkSourceBodyLimit]) + "…"
}

func (s linkSource) displayAuthor() string {
	if author := strings.TrimSpace(s.author); author != "" {
		return author
	}
	return "Hacker News"
}

func (s linkSource) kicker() string {
	kicker := "HACKER NEWS"
	if s.tab != nil {
		kicker += " · " + strings.ToUpper(feedTabTitle(s.tab.feed))
	}
	return kicker
}

func (s linkSource) meta() string {
	parts := make([]string, 0, 3)
	if s.domain != "" {
		parts = append(parts, s.domain)
	}
	if s.points > 0 {
		parts = append(parts, locales.FeedPoints(s.points))
	}
	parts = append(parts, locales.FeedComments(s.comments))
	return strings.Join(parts, " · ")
}

var (
	browserControlStyle = s.Of(
		s.Width(browserControlSize),
		s.Height(browserControlSize),
		s.Padding(0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(20),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.12)}),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
	browserDomainStyle = s.Of(
		s.Height(browserControlSize),
		s.Padding(0, 2, 0, 8),
		s.Radius(20),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.12)}),
		s.Align(s.Center),
		s.Justify(s.Center),
	)
	browserSourceSheetStyle = s.Of(
		s.Width(s.Fill),
		s.Background(s.Palette.Surface),
		s.Radius(18, 18, 0, 0),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
		// A finger that pulls the sheet down clips the source above the
		// sheet's edge as the page takes over the space.
		s.Overflow(s.Clip),
	)
	browserSourceHandleStyle = s.Of(
		s.Width(s.Fill),
		s.Height(browserSourceHandleHeight),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	)
	browserSourceGrabberStyle = s.Of(
		s.Width(36),
		s.Height(4),
		s.Radius(2),
		s.Background(s.Palette.BorderStrong),
	)
	browserIconActionStyle = s.Of(
		s.Width(browserControlSize),
		s.Height(browserControlSize),
		s.Padding(0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(20),
		s.Background(s.Transparent),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
	// browserSourceSheetAnimation settles the sheet at the next stop after
	// a drag. A curve over a fixed time ends when it says, so the source
	// content hides with the end of the motion rather than after the tail
	// of a spring.
	browserSourceSheetAnimation = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.EaseOut}
	// browserSourceScrollRevealAnimation lets the sheet spring back after
	// the page scrolls up, rather than snapping like a tap.
	browserSourceScrollRevealAnimation = ui.Snappy
)

// browserPageContent builds the browser route: the page fills the window,
// the controls float over its bottom edge, and the source sheet sits
// beneath the page.
func (a *App) browserPageContent(source *linkSource, scroll *ui.Signal[browserScrollEvent], host func() string, closeBrowser, openSystem, refresh, copyLink func(), loading func() bool, content func()) {
	ui.Column().Style(pageStyle).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			content()
			ui.Column().
				Style(
					s.Position(s.Absolute),
					s.Left(0),
					s.Right(0),
					s.Bottom(0),
				).
				PassThrough(true).
				Children(func() {
					a.browserToolbar(host, closeBrowser, openSystem, refresh, copyLink, loading)
				})
		})
		if source != nil {
			a.browserSourceSheet(source, closeBrowser, scroll)
		}
	})
}

func (a *App) browserToolbar(host func() string, closeBrowser, openSystem, refresh, copyLink func(), loading func() bool) {
	hasMenu := openSystem != nil || copyLink != nil
	ui.Row().
		Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(8),
			s.Padding(4, 12, 4, 12),
		).
		PassThrough(true).
		Children(func() {
			browserControlButton(iconClose, locales.ActionClose(), closeBrowser)
			ui.Row().
				Style(s.Grow(1), s.Justify(s.Center), s.MinWidth(0)).
				PassThrough(true).
				Children(func() {
					ui.Row().Style(browserDomainStyle).Children(func() {
						ui.Text(host).Style(
							s.MinWidth(0),
							s.FontSize(13),
							s.FontWeight(s.Medium),
							s.TextColor(s.Palette.TextMuted),
							s.SingleLine(true),
							s.TextAlign(s.Center),
							s.Ellipsis("…"),
						)
						if hasMenu {
							browserDomainMenuButton(openSystem, copyLink)
						}
					})
				})
			if refresh != nil {
				browserRefreshButton(refresh, loading)
			}
		})
}

func browserControlButton(icon *ui.SVG, label string, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(browserControlStyle).OnClick(onClick)
	btn.Children(func() {
		ui.Icon(icon).Style(s.Width(20), s.Height(20), s.NoShrink(true))
	})
	return btn
}

// browserRefreshButton is the reload button. While the page loads it shows
// a spinner and ignores taps, as the story page's refresh button does.
func browserRefreshButton(refresh func(), loading func() bool) ui.Element {
	label := locales.ActionReload()
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(browserControlStyle).OnClick(refresh)
	btn.Disabled(func() bool { return loading != nil && loading() })
	btn.Children(func() {
		ui.Show(func() bool { return loading != nil && loading() }, func() {
			ui.Spinner().Style(s.Width(18), s.Height(18))
		}, func() {
			ui.Icon(iconRefresh).Style(s.Width(20), s.Height(20), s.NoShrink(true))
		})
	})
	return btn
}

func browserDomainMenuButton(openSystem, copyLink func()) ui.Element {
	label := locales.BrowserMoreActions()
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(browserIconActionStyle, s.Width(32))
	btn.Children(func() {
		ui.Icon(iconDotsVertical).Style(s.Width(20), s.Height(20), s.NoShrink(true))
	})
	btn.Menu(func(m *ui.Menu) {
		if openSystem != nil {
			m.Item(locales.BrowserOpenInSystem()).OnClick(openSystem)
		}
		if copyLink != nil {
			m.Item(locales.ActionCopyLink()).OnClick(copyLink)
		}
	})
	return btn
}

func (a *App) browserSourceSheet(source *linkSource, onClose func(), scroll *ui.Signal[browserScrollEvent]) {
	c := ui.Current()
	safe := c.SafeArea()
	interactive := a.browserSplit != nil && a.browserDismiss != nil
	// travel is how far the handle must move up for the browser to close
	// completely: the content area below the story top bar. The story page
	// comes back underneath as the finger moves, one DIP per DIP.
	travel := func() float32 {
		s := safe.Get()
		return max(1, c.Size().Get().Height-s.Top-s.Bottom-detailTopBarHeight)
	}
	// height follows the finger and eases to the next stop when the handle
	// is let go. The sheet starts with its natural height and switches to
	// this value on the first press, once that height is measured.
	height := ui.NewAnimated(0, browserSourceSheetAnimation)
	fixed := ui.NewSignal(false)
	contentShown := ui.NewSignal(true)
	open := ui.NewSignal(true)
	var sheet ui.Element
	var fullHeight float32
	var dragStartX, dragStartY, dragStartH float32
	var openBeforeDrag bool
	var dragStartSplit, dragStartDismiss float32
	var dragging, moved, upDrag bool

	ensureHeight := func() {
		if fixed.Peek() {
			return
		}
		if h := sheet.Bounds().H; h > browserSourceHandleHeight {
			fullHeight = h
		}
		if fullHeight <= browserSourceHandleHeight {
			return
		}
		height.Jump(fullHeight)
		fixed.Set(true)
	}
	hideIfCollapsed := func() {
		if !open.Peek() && height.Settled() && !dragging {
			contentShown.Set(false)
		}
	}
	openSheet := func(want bool, animation ui.Animation) {
		ensureHeight()
		if fullHeight <= browserSourceHandleHeight {
			return
		}
		if want {
			contentShown.Set(true)
			open.Set(true)
			height.Animate(fullHeight, animation)
			return
		}
		open.Set(false)
		height.Animate(browserSourceHandleHeight, animation)
		hideIfCollapsed()
	}
	toggle := func() {
		openSheet(!open.Peek(), browserSourceSheetAnimation)
	}
	ui.Watch(height.Settled, func(rest, _ bool) {
		if rest && !open.Peek() && !dragging {
			contentShown.Set(false)
		}
	})
	if scroll != nil {
		ui.Watch(scroll.Get, func(ev, _ browserScrollEvent) {
			if ev.direction == 0 || dragging {
				return
			}
			if ev.direction == browserScrollDown {
				if open.Peek() {
					openSheet(false, browserSourceSheetAnimation)
				}
				return
			}
			if !open.Peek() {
				openSheet(true, browserSourceScrollRevealAnimation)
			}
		})
	}

	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Column().
			Style(
				browserSourceSheetStyle,
				s.Dynamic(func() s.Attr {
					if fixed.Get() {
						return s.Height(height.Get())
					}
					return s.Height(s.Auto)
				}),
			).
			Children(func() {
				browserSourceHandle(locales.BrowserSourceCard(), open,
					func(ev ui.PointerEvent) {
						switch ev.Kind {
						case ui.PointerPress:
							if ev.Button != 0 || dragging {
								return
							}
							dragging, moved = true, false
							upDrag = false
							openBeforeDrag = open.Peek()
							dragStartX, dragStartY = ev.Window.X, ev.Window.Y
							if interactive {
								a.browserSplit.Stop()
								a.browserDismiss.Stop()
								dragStartSplit = a.browserSplit.Peek()
								dragStartDismiss = a.browserDismiss.Peek()
							}
							ensureHeight()
							if fullHeight <= browserSourceHandleHeight {
								dragging = false
								return
							}
							height.Stop()
							dragStartH = height.Peek()
							if dragStartH > browserSourceHandleHeight {
								contentShown.Set(true)
							}
						case ui.PointerMove:
							if !dragging {
								return
							}
							dx := ev.Window.X - dragStartX
							dy := ev.Window.Y - dragStartY
							if !moved {
								if dx <= browserSourceDragSlop && dx >= -browserSourceDragSlop &&
									dy <= browserSourceDragSlop && dy >= -browserSourceDragSlop {
									return
								}
								moved = true
								// Dragging up from the handle starts closing the
								// browser; dragging down still collapses the
								// source card.
								if interactive && dy < 0 {
									upDrag = true
								}
							}
							if upDrag {
								up := max(0, dragStartY-ev.Window.Y)
								p := min(max(dragStartSplit-up/travel(), 0), 1)
								d := min(max(dragStartDismiss+(dragStartSplit-p)*travel(), 0), travel())
								a.browserSplit.Jump(p)
								a.browserDismiss.Jump(d)
								return
							}
							h := dragStartH - dy
							if fullHeight > browserSourceHandleHeight {
								h = min(h, fullHeight)
							}
							h = max(h, browserSourceHandleHeight)
							height.Jump(h)
							contentShown.Set(h > browserSourceHandleHeight+1)
						case ui.PointerRelease:
							if !dragging {
								return
							}
							dragging = false
							if !moved {
								upDrag = false
								toggle()
								return
							}
							if upDrag {
								up := dragStartY - ev.Window.Y
								upDrag = false
								if onClose != nil && up >= browserSourceDismissPull {
									onClose()
									return
								}
								a.browserSplit.Animate(1, browserSplitAnimation)
								a.browserDismiss.Animate(0, browserSplitAnimation)
								return
							}
							rawH := dragStartH - (ev.Window.Y - dragStartY)
							if onClose != nil && dragStartY-ev.Window.Y >= browserSourceDismissPull {
								onClose()
								return
							}
							middle := browserSourceHandleHeight + (fullHeight-browserSourceHandleHeight)/2
							openSheet(rawH >= middle, browserSourceSheetAnimation)
						case ui.PointerCancel:
							if !dragging {
								return
							}
							wasUp := upDrag
							dragging, moved, upDrag = false, false, false
							if wasUp {
								a.browserSplit.Animate(1, browserSplitAnimation)
								a.browserDismiss.Animate(0, browserSplitAnimation)
								return
							}
							openSheet(openBeforeDrag, browserSourceSheetAnimation)
						}
					},
					func(k ui.KeyEvent) bool {
						if k.Mods != 0 || k.Repeat {
							return false
						}
						if k.Key != ui.KeyEnter && k.Key != ui.KeySpace {
							return false
						}
						toggle()
						return true
					},
				)
				ui.Show(func() bool { return contentShown.Get() }, func() {
					a.browserSourceDetails(source, onClose)
				})
			}).
			Ref(&sheet)
	})
}

func browserSourceHandle(label string, open *ui.Signal[bool], onPointer func(ui.PointerEvent), onKey func(ui.KeyEvent) bool) ui.Element {
	handle := ui.Column().
		Style(browserSourceHandleStyle).
		Focusable().
		Role(ui.RoleButton).
		Label(label).
		Expanded(open).
		DragAxis(s.Vertical).
		OnPointer(onPointer).
		OnKey(onKey)
	handle.Children(func() {
		ui.Box().Style(browserSourceGrabberStyle)
	})
	return handle
}

func (a *App) browserSourceDetails(source *linkSource, onClose func()) {
	c := ui.Current()
	author := source.displayAuthor()
	ui.Column().
		Style(
			s.Width(s.Fill),
			s.Padding(4, contentInset, 14, contentInset),
			s.Gap(8),
		).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				browserSourceAvatar(author)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					ui.Text(author).Style(
						s.FontSize(14.5),
						s.FontWeight(s.Semibold),
						s.MaxLines(1),
					)
					ui.Text(source.kicker()).Style(
						s.FontSize(11.5),
						s.TextColor(s.Palette.TextMuted),
						s.MaxLines(1),
					)
				})
			})
			if source.kind == linkSourceComment {
				ui.Text(source.body).Style(
					s.FontSize(14),
					s.LineHeight(1.4),
					s.MaxLines(3),
				)
			} else {
				ui.Text(source.title).Style(
					s.FontSize(15.5),
					s.FontWeight(s.Semibold),
					s.LineHeight(1.3),
					s.MaxLines(2),
				)
				ui.Text(source.meta()).Style(
					s.FontSize(12),
					s.TextColor(s.Palette.TextMuted),
					s.MaxLines(1),
				)
			}
			ui.Row().
				Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4), s.PaddingTop(2)).
				Children(func() {
					browserSourceAction(iconChat, locales.BrowserBackToDiscussion(), onClose)
					browserSourceAction(iconShare, locales.BrowserShareSource(), func() {
						if a.share == nil {
							appToast(c, toastKindError, locales.StoryShareUnavailable())
							return
						}
						if err := a.share(a.win, mygo.ShareOptions{
							URL:   source.shareURL,
							Title: source.shareTitle,
						}); err != nil {
							appToast(c, toastKindError, locales.StoryShareUnavailable())
						}
					})
				})
		})
}

func browserSourceAction(icon *ui.SVG, label string, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(browserIconActionStyle).OnClick(onClick)
	btn.Children(func() {
		ui.Icon(icon).Style(s.Width(20), s.Height(20), s.NoShrink(true))
	})
	return btn
}

func browserSourceAvatar(author string) ui.Element {
	badge := ui.Box().Style(
		s.Width(36),
		s.Height(36),
		s.Radius(18),
		s.Background(brandWash),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	)
	initial := linkSourceInitial(author)
	badge.Children(func() {
		if initial == "" {
			ui.Icon(iconUser).Style(s.Width(18), s.Height(18), s.TextColor(brand))
			return
		}
		ui.Text(initial).Style(
			s.FontSize(15),
			s.FontWeight(s.Semibold),
			s.TextColor(brand),
		)
	})
	return badge
}

func linkSourceInitial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return ""
}
