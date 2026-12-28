package app

import (
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/i18n"
)

// feedTabTitle is the short name of a feed, for the top feed tabs and the
// story header.
func feedTabTitle(feed hn.Feed) string {
	switch feed {
	case hn.FeedTop:
		return locales.FeedTopTab()
	case hn.FeedNew:
		return locales.FeedNewTab()
	case hn.FeedBest:
		return locales.FeedBestTab()
	case hn.FeedAsk:
		return locales.FeedAskTab()
	case hn.FeedShow:
		return locales.FeedShowTab()
	default:
		return string(feed)
	}
}

// feedWindowTitle is the title of a feed's window and top bar.
func feedWindowTitle(feed hn.Feed) string {
	switch feed {
	case hn.FeedTop:
		return locales.FeedTopWindow()
	case hn.FeedNew:
		return locales.FeedNewWindow()
	case hn.FeedBest:
		return locales.FeedBestWindow()
	case hn.FeedAsk:
		return locales.FeedAskWindow()
	case hn.FeedShow:
		return locales.FeedShowWindow()
	default:
		return string(feed)
	}
}

// relativeAge says how long ago an item was posted, in the compact CLDR
// style: "3h ago" and "3小时前" on one side, "yesterday" and "昨天" on the
// other. The unit is chosen here, rounded down, and the words, the plural
// and the digits come from the locale's CLDR data.
func relativeAge(unix int64, now time.Time, locale string) string {
	if unix <= 0 {
		return ""
	}
	d := max(now.Sub(time.Unix(unix, 0)), 0)
	var value float64
	var unit i18n.RelativeTimeUnit
	switch {
	case d < time.Minute:
		value, unit = 0, i18n.RelativeSecond
	case d < time.Hour:
		value, unit = float64(d/time.Minute), i18n.RelativeMinute
	case d < 24*time.Hour:
		value, unit = float64(d/time.Hour), i18n.RelativeHour
	case d < 30*24*time.Hour:
		value, unit = float64(d/(24*time.Hour)), i18n.RelativeDay
	case d < 365*24*time.Hour:
		value, unit = float64(d/(30*24*time.Hour)), i18n.RelativeMonth
	default:
		value, unit = float64(d/(365*24*time.Hour)), i18n.RelativeYear
	}
	return i18n.FormatRelativeTime(locale, -value, unit, i18n.RelativeTimeOptions{
		Style: i18n.RelativeNarrow,
		Auto:  true,
	})
}
