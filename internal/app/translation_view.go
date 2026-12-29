package app

import (
	"strings"

	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// translationNoteStyle is the quiet, full-width switch between a translation
// and its original. The whole row is one touch target.
var translationNoteStyle = s.Of(
	s.Direction(s.Horizontal),
	s.Width(s.Fill),
	s.Align(s.Center),
	s.Gap(6),
	s.Padding(4, 0),
	s.MinHeight(32),
	s.Radius(8),
	s.Background(s.Transparent),
	s.Hover(s.Background(s.Palette.SurfaceHover)),
	s.Pressed(s.Background(s.Palette.SurfacePressed)),
	s.Cursor(s.CursorPointer),
)

// translationActionLabel names the icon button for its current state. idle
// is the initial action: translate this story or translate this comment.
func translationActionLabel(idle string, phase translationPhase, showingOriginal bool) string {
	switch phase {
	case translationLoading:
		return locales.TranslationTranslating()
	case translationReady:
		return translationNoteAction(showingOriginal)
	case translationFailed:
		return locales.TranslationRetry()
	default:
		return idle
	}
}

func translationNoteAction(showingOriginal bool) string {
	if showingOriginal {
		return locales.TranslationShowTranslation()
	}
	return locales.TranslationShowOriginal()
}

// translationNoteText says what the reader is looking at and which language
// the translation came from, when the provider told us.
func translationNoteText(sourceLanguage string, showingOriginal bool) string {
	if showingOriginal {
		return locales.TranslationOriginal()
	}
	if language := translationLanguageName(sourceLanguage); language != "" {
		return locales.TranslationFrom(language)
	}
	return locales.TranslationDone()
}

func translationLanguageName(code string) string {
	code = strings.TrimSpace(code)
	if code == "" {
		return ""
	}
	base := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
	if i := strings.IndexByte(base, '-'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "en":
		return locales.TranslationLanguageEnglish()
	case "zh":
		return locales.TranslationLanguageChinese()
	}
	if name := i18n.Autonym(code); name != "" {
		return name
	}
	return code
}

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
		}
		ui.Icon(iconTranslate).Style(attrs...)
	})
	return btn
}

func translationNote(label, action string, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(action).Tooltip(action).Style(translationNoteStyle).OnClick(onClick)
	btn.Children(func() {
		ui.Icon(iconTranslate).Style(s.Width(14), s.Height(14), s.TextColor(brand), s.NoShrink(true))
		ui.Text(label).Style(
			s.FontSize(12.5),
			s.TextColor(s.Palette.TextMuted),
			s.Grow(1),
			s.MaxLines(1),
		)
		ui.Text(action).Style(
			s.FontSize(12.5),
			s.FontWeight(s.Semibold),
			s.TextColor(brand),
			s.NoWrap(true),
			s.NoShrink(true),
		)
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
