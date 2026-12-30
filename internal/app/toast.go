package app

import (
	"errors"

	"github.com/douglarek/hacknews/internal/hnweb"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type toastKind uint8

const (
	toastKindInfo toastKind = iota
	toastKindSuccess
	toastKindWarning
	toastKindError
)

func (k toastKind) mygoType() string {
	switch k {
	case toastKindSuccess:
		return "success"
	case toastKindWarning:
		return "warning"
	case toastKindError:
		return "error"
	default:
		return ""
	}
}

func toastKindOf(t ui.Toast) toastKind {
	switch t.Type {
	case "success":
		return toastKindSuccess
	case "warning":
		return toastKindWarning
	case "error":
		return toastKindError
	default:
		return toastKindInfo
	}
}

// appToast is the app's only way to show a toast. It keeps the toast's type
// semantic so the themed viewport can use the theme's palette for it.
func appToast(c *ui.Context, kind toastKind, message string) {
	if c == nil || message == "" {
		return
	}
	c.AddToast(ui.Toast{ID: message, Title: message, Type: kind.mygoType()})
}

// writeErrorToastKind keeps sign-in and rate-limit messages as warnings,
// while a failed write or a network error is an error.
func writeErrorToastKind(err error) toastKind {
	if errors.Is(err, hnweb.ErrSignedOut) || errors.Is(err, hnweb.ErrRateLimited) {
		return toastKindWarning
	}
	return toastKindError
}

var (
	toastCardStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(10),
		s.Padding(10, 14),
		s.Radius(12),
		s.MaxWidth(480),
		s.Background(s.Palette.Surface),
		s.TextColor(s.Palette.Text),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, 0.2)}),
	)
	toastTitleStyle = s.Of(
		s.FontSize(14),
		s.FontWeight(s.Medium),
		s.LineHeight(1.35),
	)
	toastDescriptionStyle = s.Of(
		s.FontSize(12.5),
		s.TextColor(s.Palette.TextMuted),
		s.LineHeight(1.35),
	)
	toastActionStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Padding(6, 10),
		s.Radius(8),
		s.Background(brand.Alpha(0.14)),
		s.TextColor(brand),
		s.Hover(s.Background(brand.Alpha(0.22))),
		s.Pressed(s.Background(brand.Alpha(0.3))),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	)
	toastActionTextStyle = s.Of(
		s.FontSize(13),
		s.FontWeight(s.Semibold),
		s.TextColor(brand),
	)
)

func toastKindLook(kind toastKind) (*ui.SVG, s.Color) {
	switch kind {
	case toastKindSuccess:
		return iconCheck, s.Palette.Success
	case toastKindWarning:
		return iconAlert, s.Palette.Warning
	case toastKindError:
		return iconAlert, s.Palette.Danger
	default:
		return iconInfo, brand
	}
}

// toastViewport makes every toast use the app's theme: the same surface,
// border and text colors as its cards, with a semantic accent that follows
// the theme's light and dark palettes.
func toastViewport() {
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(
			s.Position(s.Absolute),
			s.Left(16),
			s.Right(16),
			s.Bottom(16),
			s.Gap(8),
			s.Align(s.Center),
		)
	}, func(t ui.ToastParts) {
		icon, accent := toastKindLook(toastKindOf(t.Toast))
		t.Root.Style(toastCardStyle, s.BorderColor(accent.Alpha(0.35)))
		ui.Icon(icon).Style(
			s.Width(18),
			s.Height(18),
			s.TextColor(accent),
			s.NoShrink(true),
		)
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(t.Title).Style(toastTitleStyle)
			if t.Description != "" {
				ui.Text(t.Description).Style(toastDescriptionStyle)
			}
		})
		if t.Action != "" {
			t.ActionButton().Style(toastActionStyle).Children(func() {
				ui.Text(t.Action).Style(toastActionTextStyle)
			})
		}
	})
}
