package app

import (
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The app keeps the system palette for surfaces and text, and adds a small
// orange family of its own for Hacker News' identity. Every color in the
// family is a light/dark pair, so it follows the phone's appearance.
var (
	brand      = s.LightDark(s.Hex("#d9480f"), s.Hex("#ffa94d"))
	brandWash  = s.LightDark(s.Hex("#fff5ed"), s.Hex("#241710"))
	brandSolid = s.LightDark(s.Hex("#d9480f"), s.Hex("#ff922b"))
	brandHover = s.LightDark(s.Hex("#b93c0a"), s.Hex("#ffa94d"))
	brandPress = s.LightDark(s.Hex("#9c3308"), s.Hex("#ffc078"))
	onBrand    = s.LightDark(s.RGB(255, 255, 255), s.RGB(30, 18, 10))
)

// backToTopAfter is how far down, in DIPs, content must scroll before the
// floating back-to-top button appears: a little less than one phone
// screen, so the reader has lost the top of the page but can still see
// content from it.
const backToTopAfter = 600

var (
	pageStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
	)

	// Buttons drawn by the app wear the HN orange instead of the system's
	// accent, for the main action of a screen. The icon buttons are
	// deliberately square: each is a full 40 DIP touch target.
	primaryActionStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(8),
		s.Padding(10, 16),
		s.MinHeight(48),
		s.Radius(12),
		s.Background(brandSolid),
		s.TextColor(onBrand),
		s.Hover(s.Background(brandHover)),
		s.Pressed(s.Background(brandPress)),
		s.Cursor(s.CursorPointer),
	)
	iconButtonStyle = s.Of(
		s.Width(40),
		s.Height(40),
		s.Padding(0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(20),
		s.Background(s.Palette.Background),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
	// storyIconButtonStyle is the quiet button on the story's orange-wash
	// header: same 40 DIP target, no circle of its own, so it sits on the
	// wash instead of floating above it.
	storyIconButtonStyle = s.Of(iconButtonStyle, s.Background(brandWash))
	// storyCompactIconButtonStyle keeps a full target with hit slop while
	// fitting the six-icon action row of a link post that also has text.
	storyCompactIconButtonStyle = s.Of(
		storyIconButtonStyle,
		s.Width(36),
		s.Height(36),
		s.Radius(18),
		s.HitSlop(2),
	)
	// storyPrimaryActionStyle is the compact main action of a story header.
	// It keeps the text and icon but no longer stretches across the row, so
	// the vote, favorite and other action icons can stay full size.
	storyPrimaryActionStyle = s.Of(
		primaryActionStyle,
		s.Grow(1),
		s.MinWidth(0),
		s.Gap(6),
		s.Padding(8, 12),
		s.MinHeight(40),
		s.Radius(10),
	)
	softButtonStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
		s.Padding(8, 12),
		s.MinHeight(40),
		s.Radius(10),
		s.Background(s.Palette.Surface),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
	// settingsTrackStyle is the full-width quiet track holding a settings
	// choice, as a segmented control.
	settingsTrackStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Stretch),
		s.Width(s.Fill),
		s.Padding(3),
		s.Gap(2),
		s.Radius(14),
		s.Background(s.Palette.Surface),
	)
	// settingsOptionStyle is one option in that track. The chosen one wears
	// the HN wash with orange text and check, the same family as the
	// selected feed tab, rather than the system's accent.
	settingsOptionStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(5),
		s.Grow(1),
		s.MinHeight(42),
		s.Padding(0, 12),
		s.Radius(11),
		s.Background(s.Transparent),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
		s.Checked(s.Background(brandWash), s.TextColor(brand)),
	)
	// outlineButtonStyle is the quiet pill action on a card: a thin HN
	// line and orange label around the card's surface, as the sign-out
	// button on the account card.
	outlineButtonStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
		s.Padding(0, 16),
		s.MinHeight(36),
		s.Radius(18),
		s.Background(s.Transparent),
		s.BorderWidth(1),
		s.BorderColor(brand.Alpha(0.4)),
		s.TextColor(brand),
		s.Hover(s.Background(brandWash)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
	// filledActionStyle is the HN-orange filled pill action of a settings
	// row, as the update section's download or install button.
	filledActionStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
		s.Padding(0, 16),
		s.MinHeight(36),
		s.Radius(18),
		s.Background(brandSolid),
		s.TextColor(onBrand),
		s.Hover(s.Background(brandHover)),
		s.Pressed(s.Background(brandPress)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
	// accountCardStyle is the quiet rounded card holding the account state
	// at the top of the account page.
	accountCardStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(12),
		s.Padding(14, 14),
		s.Radius(16),
		s.Background(s.Palette.Surface),
	)
	// backToTopStyle floats over a long discussion or feed, so it keeps its
	// own surface and hairline instead of sitting directly on the content.
	backToTopStyle = s.Of(
		s.Width(44),
		s.Height(44),
		s.Padding(0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(22),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.TextColor(brand),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
	// newCommentsPillStyle is the "N new comments" chip that floats at the
	// top of a refreshed discussion.
	newCommentsPillStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(5),
		s.Height(36),
		s.Padding(0, 14),
		s.Radius(18),
		s.Background(brandSolid),
		s.TextColor(onBrand),
		s.Hover(s.Background(brandHover)),
		s.Pressed(s.Background(brandPress)),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)

	// Do not add s.BreakAll to body text: it splits ordinary English words
	// in the middle of a line on narrow screens. Long URLs and inline code
	// opt into BreakAll on their own runs in comment.go.
	bodyText = s.Of(
		s.FontSize(15),
		s.LineHeight(1.48),
		s.TextColor(s.Palette.Text),
	)
	metaText = s.Of(
		s.FontSize(12.5),
		s.TextColor(s.Palette.TextMuted),
	)
	commentAuthorText = s.Of(
		s.FontSize(13.5),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Palette.Text),
		s.NoWrap(true),
	)
	kickerText = s.Of(
		s.FontSize(11.5),
		s.FontWeight(s.Semibold),
		s.LetterSpacing(0.8),
		s.TextColor(brand),
	)
	feedTitleText = s.Of(
		s.FontSize(17),
		s.FontWeight(s.Semibold),
		s.LineHeight(1.3),
		s.TextColor(s.Palette.Text),
	)
	largeTitleText = s.Of(
		s.FontSize(23),
		s.FontWeight(s.Bold),
		s.LineHeight(1.22),
		s.TextColor(s.Palette.Text),
	)
)

// primaryAction builds a filled HN-orange action button with an optional
// leading icon. label is both what is drawn and what assistive technology
// reads.
func primaryAction(label string, icon *ui.SVG, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(label).OnClick(onClick).Style(primaryActionStyle)
	btn.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(18), s.Height(18), s.NoShrink(true))
		}
		ui.Text(label).Style(s.FontSize(14.5), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	return btn
}

// storyPrimaryAction is primaryAction in the compact story header form: the
// same label and leading icon, at the height of the action icons beside it.
func storyPrimaryAction(label string, icon *ui.SVG, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(label).OnClick(onClick).Style(storyPrimaryActionStyle)
	btn.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(18), s.Height(18), s.NoShrink(true))
		}
		ui.Text(label).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.MaxLines(1), s.Ellipsis("…"))
	})
	return btn
}

// iconAction is a quiet icon-only button, 40 DIP square, used in headers.
// label names the action for assistive technology and tests.
func iconAction(icon *ui.SVG, label string, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(iconButtonStyle)
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		ui.Icon(icon).Style(s.Width(20), s.Height(20))
	})
	return btn
}

// backToTopButton is the floating control that brings a long discussion or
// feed back to its top. label names the action for assistive technology
// and tests.
func backToTopButton(onClick func()) {
	label := locales.ActionBackToTop()
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(backToTopStyle).OnClick(onClick)
	btn.Children(func() {
		ui.Icon(iconBackToTop).Style(s.Width(20), s.Height(20), s.NoShrink(true))
	})
}

// softAction is a low-emphasis button with a visible label, for secondary
// actions such as retrying a failed comment.
func softAction(label string, icon *ui.SVG, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(label).OnClick(onClick).Style(softButtonStyle)
	btn.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		}
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	return btn
}

// outlineAction is a pill action on a card, as the sign-out button of the
// account card.
func outlineAction(label string, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(label).OnClick(onClick).Style(outlineButtonStyle)
	btn.Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	return btn
}

// separator draws a hairline in the palette's border color.
func separator() ui.Element {
	return ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
}
