package app

import (
	"github.com/douglarek/hacknews/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// translationActionLabel names the icon button for its current state. idle
// is the initial action: translate this story or translate this comment.
func translationActionLabel(idle string, phase translationPhase, showingOriginal bool) string {
	switch phase {
	case translationLoading:
		return locales.TranslationTranslating()
	case translationReady:
		return translationToggleLabel(showingOriginal)
	case translationFailed:
		return locales.TranslationRetry()
	default:
		return idle
	}
}

// translationToggleLabel describes what clicking the translation icon does:
// while the translation shows it offers the original, and while the original
// shows it offers the translation again.
func translationToggleLabel(showingOriginal bool) string {
	if showingOriginal {
		return locales.TranslationShowTranslation()
	}
	return locales.TranslationShowOriginal()
}

// translationButton is the single control that starts a translation and
// switches between the translation and the original. The icon alone shows
// which text is on screen: muted while the original shows, brand-coloured
// while the translation shows.
func translationButton(style s.Attr, phase translationPhase, showingOriginal bool, idle string, onClick func()) ui.Element {
	label := translationActionLabel(idle, phase, showingOriginal)
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(style).OnClick(onClick)
	btn.Disabled(phase == translationLoading)
	btn.Children(func() {
		if phase == translationLoading {
			ui.Spinner().Style(s.Width(18), s.Height(18), s.NoShrink(true))
			return
		}
		attrs := []s.Attr{s.Width(20), s.Height(20)}
		if phase == translationReady && !showingOriginal {
			attrs = append(attrs, s.TextColor(brand))
		} else if phase == translationReady {
			attrs = append(attrs, s.TextColor(s.Palette.TextMuted))
		}
		ui.Icon(iconTranslate).Style(attrs...)
	})
	return btn
}

func translationFailureRow(onRetry func()) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingTop(4))
	row.Children(func() {
		ui.Icon(iconCloudOff).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(locales.TranslationFailed()).Style(
			s.FontSize(13),
			s.TextColor(s.Palette.TextMuted),
			s.Grow(1),
			s.LineHeight(1.35),
		)
		softAction(locales.ActionRetry(), nil, onRetry)
	})
	return row
}
