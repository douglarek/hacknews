package app

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

// storyTextProgram builds a self post whose text has the given number of
// paragraphs; each one is long enough to wrap at phone width.
func storyTextProgram(paragraphs int) string {
	var b strings.Builder
	for i := 1; i <= paragraphs; i++ {
		fmt.Fprintf(&b, "<p>Paragraph %d of the self post, with enough words that it takes a line or two on a narrow phone screen.</p>", i)
	}
	return b.String()
}

func storyWithLongText(paragraphs int) hn.Item {
	story, _ := threadFixture()
	story.URL = ""
	story.Text = storyTextProgram(paragraphs)
	story.Kids = nil
	story.Descendants = 0
	return story
}

// storyTextTester renders a self post in a tall window, so the whole header
// and the discussion header after it are laid out.
func storyTextTester(t *testing.T, paragraphs int) (*ui.Tester, *storyDetail) {
	t.Helper()
	api := newFakeAPI()
	a := newTestApp(api)
	d := newStoryDetailForTest(a, storyWithLongText(paragraphs), 0)
	tt := newStoryTester(t, d, 4000)
	return tt, d
}

// discussionY returns the top of the discussion header, which follows the
// story header: its position is the story header's height.
func discussionY(t *testing.T, tt *ui.Tester) float32 {
	t.Helper()
	r, ok := tt.Find(locales.StoryDiscussion())
	if !ok {
		t.Fatalf("no discussion header among %v", tt.Texts())
	}
	return r.Y
}

func TestStoryTextFoldsLongSelfPost(t *testing.T) {
	tt, _ := storyTextTester(t, 12)
	waitFor(t, tt, "fold control", func() bool { return tt.HasText(locales.StoryShowFullText()) })
	tt.Frame()
	if tt.HasText(locales.StoryHideFullText()) {
		t.Error("a folded long text already offers to collapse")
	}
	if !tt.HasText("Paragraph 1 of the self post") {
		t.Error("the folded text does not show its beginning")
	}
	folded := discussionY(t, tt)

	if err := tt.Click(locales.StoryShowFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "expanded text", func() bool { return tt.HasText(locales.StoryHideFullText()) })
	tt.Frame()
	expanded := discussionY(t, tt)
	if expanded <= folded+100 {
		t.Errorf("expanding the text did not grow the header: discussion moved from %.1f to %.1f", folded, expanded)
	}
	if !tt.HasText("Paragraph 12 of the self post") {
		t.Errorf("the expanded text does not show its end: %v", tt.Texts())
	}

	if err := tt.Click(locales.StoryHideFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "folded text again", func() bool { return tt.HasText(locales.StoryShowFullText()) })
	tt.Frame()
	if again := discussionY(t, tt); math.Abs(float64(again-folded)) > 1 {
		t.Errorf("folding the text again left the header %.1f high, want %.1f", again, folded)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestStoryTextFoldKeepsAFixedHeight(t *testing.T) {
	// Two self posts of very different lengths stop at the same folded
	// height, so the discussion header lands in the same place for both.
	y := func(paragraphs int) float32 {
		tt, _ := storyTextTester(t, paragraphs)
		waitFor(t, tt, "fold control", func() bool { return tt.HasText(locales.StoryShowFullText()) })
		tt.Frame()
		return discussionY(t, tt)
	}
	short, long := y(8), y(24)
	if math.Abs(float64(short-long)) > 0.5 {
		t.Errorf("folded header heights differ: 8 paragraphs -> discussion at %.1f, 24 -> %.1f", short, long)
	}
}

func TestStoryShortTextHasNoFoldControl(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 3000)
	waitFor(t, tt, "self text", func() bool { return tt.HasText("This is the story's") })
	tt.Frame()
	tt.Frame()
	if !tt.HasText("This is the story's") {
		t.Errorf("short self text was not shown: %v", tt.Texts())
	}
	for _, control := range []string{locales.StoryShowFullText(), locales.StoryHideFullText()} {
		if tt.HasText(control) {
			t.Errorf("a short self text offers %q: %v", control, tt.Texts())
		}
	}
}

func TestStoryTextFoldInSimplifiedChinese(t *testing.T) {
	tt, _ := storyTextTester(t, 12)
	tt.SetLocale("zh-Hans")
	waitFor(t, tt, "fold control in Chinese", func() bool { return tt.HasText("展开全文") })
	tt.Frame()
	if err := tt.Click("展开全文"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "expanded text in Chinese", func() bool { return tt.HasText("收起") })
	if !tt.HasText("第 12 段") && !tt.HasText("Paragraph 12 of the self post") {
		t.Errorf("expanded Chinese view does not show the end of the text: %v", tt.Texts())
	}
}
