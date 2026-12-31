package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/douglarek/hacknews/internal/translate"
	"github.com/egoist/mygo/ui"
)

const screenshotDir = "../../docs/screenshots"

const (
	screenshotStoryTitle  = "Show HN：用 Go 编写的 Android 原生 Hacker News 阅读器"
	screenshotRootComment = "第一条根评论，带斜体，还有一个链接。"
)

// screenshotTranslations turns the fixtures' English into the Chinese shown
// in the README screenshots. The URLs and inline code are not segments, so
// they stay exactly as written in the original comments.
var screenshotTranslations = map[string]string{
	"Show HN: A native Hacker News reader for Android, written in Go": screenshotStoryTitle,
	"This is the story's ":        "这是故事的",
	"self text":                   "自述正文",
	", with a ":                   "，并带有一个",
	"link":                        "链接",
	".":                           "。",
	"Root one with ":              "第一条根评论，带",
	"italic":                      "斜体",
	" and a ":                     "，还有一个",
	"A second paragraph with ":    "第二段包含",
	" code.":                      "代码。",
	"Root two text.":              "第二条根评论。",
	"Root three text.":            "第三条根评论。",
	"Root four text.":             "第四条根评论。",
	"Root five text.":             "第五条根评论。",
	"Root six text.":              "第六条根评论。",
	"Root seven text.":            "第七条根评论。",
	"Root eight text.":            "第八条根评论。",
	"Root nine text.":             "第九条根评论。",
	"First reply.":                "第一条回复。",
	"Second reply.":               "第二条回复。",
	"Third reply.":                "第三条回复。",
	"Fourth reply.":               "第四条回复。",
	"Fifth reply.":                "第五条回复。",
	"Sixth reply.":                "第六条回复。",
	"Seventh reply.":              "第七条回复。",
	"Eighth reply.":               "第八条回复。",
	"Level three comment with ":   "三级评论，带",
	"bold":                        "粗体",
	" words.":                     "文字。",
	"Second level-three comment.": "第二条三级评论。",
	"Third level-three comment.":  "第三条三级评论。",
	"Level four reply.":           "四级回复。",
	"Level five reply.":           "五级回复。",
	"Level six reply.":            "六级回复。",
	"Level seven reply.":          "七级回复。",
}

// screenshotTranslator is a local stand-in for the translation provider so
// the screenshots are deterministic and need no network.
type screenshotTranslator struct{}

func (screenshotTranslator) Translate(_ context.Context, segments []string, target string) (translate.Result, error) {
	out := make([]string, len(segments))
	for i, segment := range segments {
		out[i] = segment
		if target == "zh-Hans" {
			if translated, ok := screenshotTranslations[segment]; ok {
				out[i] = translated
			}
		}
	}
	return translate.Result{Segments: out, Provider: "screenshot"}, nil
}

// TestScreenshots writes the three light images used by the README under
// docs/screenshots from the real views and their native rendering. They show
// the Chinese interface with a signed-in reader and automatic translation,
// using an in-memory Hacker News and a deterministic local translator. It is
// opt-in so an ordinary test run does not touch the repository:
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
		tt.SetLocale("zh-Hans")
		tt.SetScale(2)
		tt.Frame()
		saveScreenshot(t, tt, "shell-light.png")
	})

	t.Run("story-route-light", func(t *testing.T) {
		a, _, story, _ := shellFixture(t)
		accountSessionOf(t, a).signIn("reader")
		a.translator = screenshotTranslator{}
		tt := newShellTester(t, a, 844)
		tt.SetLocale("zh-Hans")
		waitFor(t, tt, "top feed", func() bool { return a.feeds[0].model.status.Peek() == feedReady })
		a.autoTranslate.Set(autoTranslateAll)
		tt.Frame()
		if err := tt.Click(feedStoryLabel(story)); err != nil {
			t.Fatal(err)
		}
		settleRoute(tt)
		waitFor(t, tt, "signed-in translated story", func() bool {
			return a.account.state.Peek().kind == accountSignedIn &&
				tt.HasText(screenshotStoryTitle) &&
				tt.HasText(screenshotRootComment) &&
				tt.HasText(locales.ActionAddComment())
		})
		tt.SetScale(2)
		tt.Frame()
		saveScreenshot(t, tt, "story-route-light.png")
	})

	t.Run("comments-light", func(t *testing.T) {
		tt, d := newThreadTester(t, 390, 844)
		waitNode(t, tt, d, 1)
		waitFor(t, tt, "signed-in translated comments", func() bool {
			return tt.HasText(screenshotRootComment) &&
				tt.HasText(locales.ActionReplyTo("pg"))
		})
		tt.SetScale(2)
		scrollToComment(t, tt, screenshotRootComment, 48)
		saveScreenshot(t, tt, "comments-light.png")
	})
}

func newThreadTester(t *testing.T, width, height float32) (*ui.Tester, *storyDetail) {
	t.Helper()
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	accountSessionOf(t, a).signIn("reader")
	a.translator = screenshotTranslator{}
	d := newStoryDetailForTest(a, story, 0)
	tt := ui.NewTester(func() { a.storyView(d) }, width, height)
	tt.SetLocale("zh-Hans")
	a.autoTranslate.Set(autoTranslateAll)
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
