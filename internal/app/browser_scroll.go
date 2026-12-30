package app

import (
	"crypto/rand"
	"strconv"
)

// browserScrollEvent reports the direction a page scrolled. seq makes every
// report a distinct value, so repeated scrolls still reach the source sheet
// after the reader has changed the sheet by hand in the meantime.
type browserScrollEvent struct {
	direction int8
	seq       int64
}

const (
	browserScrollUp   int8 = -1
	browserScrollDown int8 = 1
)

// browserScrollMarker returns the per-visit prefix for the scroll reports
// the page sends through console.debug. The random token keeps a page's own
// console output from moving the source sheet.
func browserScrollMarker() string {
	return "__hacknews_scroll_" + rand.Text() + ":"
}

// browserScrollDirection decodes one of the messages browserScrollScript
// sends. Anything else is the page's own console output.
func browserScrollDirection(text, marker string) int8 {
	switch text {
	case marker + "up":
		return browserScrollUp
	case marker + "down":
		return browserScrollDown
	default:
		return 0
	}
}

// browserScrollScript listens for page and inner-container scrolling and
// reports only the direction through console.debug. MyGo wraps console at
// document start because the browser page has a console listener, and it
// injects this script after that wrapper and before the page's own scripts.
// Capturing the wrapper here also keeps the report working if the page
// later replaces console.debug. The page gets no binding into Go.
func browserScrollScript(marker string) string {
	return `(() => {
		const send = console.debug.bind(console);
		const marker = ` + strconv.Quote(marker) + `;
		const last = new WeakMap();
		let lastDir = 0;
		let lastAt = 0;
		const track = (target) => {
			let y;
			if (target === document || target === window) {
				y = window.scrollY || document.documentElement.scrollTop || 0;
			} else if (target && target.nodeType === 1) {
				y = target.scrollTop || 0;
			} else {
				return;
			}
			const prev = last.get(target);
			last.set(target, y);
			if (prev === undefined) {
				return;
			}
			const dy = y - prev;
			if (Math.abs(dy) < 4) {
				return;
			}
			const now = performance.now();
			const dir = dy > 0 ? 1 : -1;
			if (dir !== lastDir || now - lastAt >= 120) {
				lastDir = dir;
				lastAt = now;
				send(marker + (dir > 0 ? "down" : "up"));
			}
		};
		last.set(document, window.scrollY || 0);
		window.addEventListener("scroll", () => track(document), {passive: true});
		document.addEventListener("scroll", (event) => track(event.target), {capture: true, passive: true});
	})();`
}
