package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/egoist/mygo/ui"
)

const screenshotDir = "../../docs/screenshots"

// TestScreenshots writes the three images used by the README under
// docs/screenshots from the real views and their native rendering, with an
// in-memory Hacker News. It is opt-in so an ordinary test run does not touch
// the repository:
//
//	HACKNEWS_SCREENSHOTS=1 go test -run TestScreenshots ./internal/app
func TestScreenshots(t *testing.T) {
	if os.Getenv("HACKNEWS_SCREENSHOTS") == "" {
		t.Skip("set HACKNEWS_SCREENSHOTS=1 to write docs/screenshots")
	}
	if err := os.MkdirAll(screenshotDir, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("shell-light", func(t *testing.T) {
		tt, _ := newShellScreenshotTester(t)
		tt.SetScale(2)
		tt.Frame()
		saveScreenshot(t, tt, "shell-light.png")
	})

	t.Run("story-route-light", func(t *testing.T) {
		a, _, story, _ := shellFixture(t)
		tt := newShellTester(t, a, 844)
		waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
		tt.Frame()
		if err := tt.Click(feedStoryLabel(story)); err != nil {
			t.Fatal(err)
		}
		settleRoute(tt)
		tt.SetScale(2)
		tt.Frame()
		saveScreenshot(t, tt, "story-route-light.png")
	})

	t.Run("comments-light", func(t *testing.T) {
		tt, d := newThreadTester(t, 390, 844)
		waitNode(t, tt, d, 1)
		tt.SetScale(2)
		scrollToComment(t, tt, "Root one with italic and a link.", 48)
		saveScreenshot(t, tt, "comments-light.png")
	})
}

func newThreadTester(t *testing.T, width, height float32) (*ui.Tester, *storyDetail) {
	t.Helper()
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := ui.NewTester(func() { a.storyView(d) }, width, height)
	t.Cleanup(func() {
		if d.store != nil {
			d.store.Close()
		}
	})
	return tt, d
}

func newShellScreenshotTester(t *testing.T) (*ui.Tester, *App) {
	t.Helper()
	ids, items := feedFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	api.addFeed(hn.FeedTop, ids...)
	a := newTestApp(api)
	tt := ui.NewTester(func() { a.shellView() }, 390, 844)
	t.Cleanup(func() {
		for _, tab := range a.feeds {
			tab.model.Close()
		}
	})
	waitFor(t, tt, "shell feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
	tt.Frame()
	return tt, a
}

// scrollToComment scrolls the list until the comment's text shows near the
// top, leaving room for the header. Tester.Find returns the shown box, so
// the loop needs no assumptions about the list's scroll physics beyond the
// direction a wheel scrolls.
func scrollToComment(t *testing.T, tt *ui.Tester, text string, top float32) {
	t.Helper()
	center := ui.Point{X: 195, Y: 422}
	for range 12 {
		box, ok := tt.Find(text)
		if ok && box.Y <= top {
			return
		}
		if !ok {
			// The row may not be built yet; scroll down to bring it near.
			tt.Scroll(center, 0, 240)
			continue
		}
		step := min(box.Y-top, float32(240))
		if step <= 4 {
			return
		}
		tt.Scroll(center, 0, step)
	}
	if box, ok := tt.Find(text); !ok || box.Y > top+24 {
		t.Fatalf("comment text %q did not reach the top (box %+v, found %v)", text, box, ok)
	}
}

func saveScreenshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	img := tt.Image()
	path := filepath.Join(screenshotDir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%dx%d)", path, img.Bounds().Dx(), img.Bounds().Dy())
}
