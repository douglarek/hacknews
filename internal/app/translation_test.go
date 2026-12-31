package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/douglarek/hacknews/internal/translate"
)

func TestTranslationDocumentPreservesStructureAndSkipsCodeAndURLs(t *testing.T) {
	doc := storyTranslationDocument(hn.Item{
		Title: "A title",
		Text: `<p>Hello <b>bold</b> and <a href="https://example.com">link</a> ` +
			`<a href="https://url.example/x">https://url.example/x</a> ` +
			`<code>inline()</code> end.</p>` +
			`<blockquote>Quoted</blockquote>` +
			`<pre><code>go test ./...</code></pre>`,
	})
	segments := doc.segments()
	wantSegments := []string{"A title", "Hello ", "bold", " and ", "link", " end.", "Quoted"}
	if !slices.Equal(segments, wantSegments) {
		t.Fatalf("segments = %q, want %q", segments, wantSegments)
	}
	translations := []string{"标题", "你好", "粗体", "和", "链接", "结束。", "引用"}
	translated := doc.translated(translations, "en")
	if translated.title != "标题" {
		t.Errorf("title = %q, want 标题", translated.title)
	}
	if len(translated.blocks) != 3 {
		t.Fatalf("blocks = %d, want paragraph, quote and code", len(translated.blocks))
	}
	paragraph := translated.blocks[0]
	if paragraph.Kind != hnhtml.Paragraph {
		t.Errorf("first block kind = %v, want paragraph", paragraph.Kind)
	}
	wantRuns := []hnhtml.Run{
		{Text: "你好 "},
		{Text: "粗体", Bold: true},
		{Text: " 和 "},
		{Text: "链接", Link: "https://example.com"},
		{Text: " "},
		{Text: "https://url.example/x", Link: "https://url.example/x"},
		{Text: " "},
		{Text: "inline()", Code: true},
		{Text: " 结束。"},
	}
	if !slices.Equal(paragraph.Runs, wantRuns) {
		t.Errorf("paragraph runs = %+v, want %+v", paragraph.Runs, wantRuns)
	}
	if translated.blocks[1].Kind != hnhtml.Quote || translated.blocks[1].Runs[0].Text != "引用" {
		t.Errorf("quote block = %+v, want translated quote", translated.blocks[1])
	}
	if translated.blocks[2].Kind != hnhtml.Code || translated.blocks[2].Code != "go test ./..." {
		t.Errorf("code block = %+v, want code untouched", translated.blocks[2])
	}

	// A mismatched count must not truncate or shift content.
	unchanged := doc.translated([]string{"only one"}, "en")
	if unchanged.title != doc.title || !slices.Equal(unchanged.blocks[0].Runs, doc.blocks[0].Runs) {
		t.Errorf("mismatched translations changed the document: %+v", unchanged)
	}

	chinese := doc.translated([]string{"标题", "你好", "粗体", "和", "链接", "结束。", "引用"}, "zh-Hans")
	if got, want := chinese.blocks[0].Runs[0].Text, "你好"; got != want {
		t.Errorf("Chinese run = %q, want no trailing space %q", got, want)
	}
	if got, want := chinese.blocks[0].Runs[2].Text, "和"; got != want {
		t.Errorf("Chinese bold boundary = %q, want %q", got, want)
	}
	// A space next to untranslated code stays, so code keeps its distance
	// from the surrounding words.
	if got := chinese.blocks[0].Runs[4].Text; got != " " {
		t.Errorf("space before the URL = %q, want kept", got)
	}
	punctuated := translationDocument{blocks: []hnhtml.Block{{
		Runs: []hnhtml.Run{{Text: "Link"}, {Text: "."}},
	}}}
	zh := punctuated.translated([]string{"链接", "."}, "zh-Hans")
	if got, want := zh.blocks[0].Runs[1].Text, "。"; got != want {
		t.Errorf("Chinese full stop = %q, want %q", got, want)
	}
}

type fakeTranslator struct {
	mu       sync.Mutex
	calls    int
	segments [][]string
	targets  []string
	err      error
	block    <-chan struct{}
}

func newFakeTranslator() *fakeTranslator { return &fakeTranslator{} }

func (f *fakeTranslator) Translate(ctx context.Context, segments []string, target string) (translate.Result, error) {
	f.mu.Lock()
	f.calls++
	f.segments = append(f.segments, slices.Clone(segments))
	f.targets = append(f.targets, target)
	block := f.block
	err := f.err
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return translate.Result{}, ctx.Err()
		}
	}
	if err != nil {
		return translate.Result{}, err
	}
	translations := make([]string, len(segments))
	for i, segment := range segments {
		translations[i] = "译 " + segment
	}
	return translate.Result{
		Segments:       translations,
		SourceLanguage: "en",
		Provider:       "fake",
	}, nil
}

func (f *fakeTranslator) setError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeTranslator) setBlock(ch <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.block = ch
}

func (f *fakeTranslator) snapshot() (calls int, segments [][]string, targets []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, slices.Clone(f.segments), slices.Clone(f.targets)
}

func TestStoryTranslationSwitchesBetweenTranslationAndOriginal(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	fake := newFakeTranslator()
	a.translator = fake
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	tt.SetLocale("zh-Hans")
	waitNode(t, tt, d, 1)
	tt.Frame()

	if err := tt.Click(locales.StoryShowFullText()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "self text expanded", func() bool { return tt.HasText("This is the story's") })

	if err := tt.Click(locales.TranslationStoryAction()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "story translation", func() bool {
		return d.translation.phase == translationReady &&
			tt.HasText("译 "+story.Title) &&
			tt.HasText("译 This is the story's") &&
			!tt.HasText("已翻译自") &&
			!tt.HasText("正在显示原文")
	})
	calls, seen, targets := fake.snapshot()
	if calls != 1 {
		t.Fatalf("translation calls = %d, want 1", calls)
	}
	if targets[0] != "zh-Hans" {
		t.Errorf("target = %q, want zh-Hans from the Chinese interface", targets[0])
	}
	wantSegments := []string{
		story.Title,
		"This is the story's ",
		"self text",
		", with a ",
		"link",
		".",
	}
	if !slices.Equal(seen[0], wantSegments) {
		t.Errorf("translated segments = %q, want %q", seen[0], wantSegments)
	}

	if err := tt.Click(locales.TranslationShowOriginal()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "original story", func() bool {
		return d.translation.showingOriginal &&
			tt.HasText(story.Title) &&
			!tt.HasText("译 "+story.Title) &&
			!tt.HasText("正在显示原文") &&
			tt.HasText(locales.TranslationShowTranslation())
	})
	if calls, _, _ := fake.snapshot(); calls != 1 {
		t.Errorf("showing the original made %d translation calls, want 1", calls)
	}

	if err := tt.Click(locales.TranslationShowTranslation()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "translated story again", func() bool {
		return !d.translation.showingOriginal &&
			tt.HasText("译 "+story.Title) &&
			tt.HasText("译 This is the story's")
	})
	if calls, _, _ := fake.snapshot(); calls != 1 {
		t.Errorf("showing the translation again made %d translation calls, want 1", calls)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
}

func TestCommentTranslationShowsOriginalWhileLoadingAndRetries(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	fake := newFakeTranslator()
	release := make(chan struct{})
	fake.setBlock(release)
	a.translator = fake
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	n := waitNode(t, tt, d, 1)
	tt.Frame()

	if err := tt.Click(locales.TranslationCommentAction()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "comment translation loading", func() bool {
		return n.translation.phase == translationLoading
	})
	if !tt.HasText("Root one with") || tt.HasText("译 ") {
		t.Errorf("original comment not shown while translating: %v", tt.Texts())
	}
	close(release)
	waitFor(t, tt, "comment translation", func() bool {
		return n.translation.phase == translationReady &&
			tt.HasText("译 Root one with") &&
			!tt.HasText("已翻译自") &&
			!tt.HasText("正在显示原文")
	})
	// Code is never sent, so it stays exactly as written in both views.
	if !tt.HasText("go test ./...") || !tt.HasText("inline()") {
		t.Errorf("code disappeared after translation: %v", tt.Texts())
	}
	if calls, _, _ := fake.snapshot(); calls != 1 {
		t.Errorf("translation calls = %d, want 1", calls)
	}

	if err := tt.Click(locales.TranslationShowOriginal()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "original comment", func() bool {
		return n.translation.showingOriginal &&
			!tt.HasText("译 ") &&
			!tt.HasText("正在显示原文")
	})
	if calls, _, _ := fake.snapshot(); calls != 1 {
		t.Errorf("showing the original made %d translation calls, want 1", calls)
	}

	// An edit changes the text: the old translation stops matching, the
	// original shows, and translating again fetches the edited comment.
	n.item.Text = `<p>Edited comment with <code>x()</code>.</p>`
	n.blocks = hnhtml.Parse(n.item.Text)
	n.rev.Set(n.rev.Peek() + 1)
	waitFor(t, tt, "edited comment", func() bool {
		return d.commentTranslationView(n, "zh-Hans").phase == translationIdle &&
			tt.HasText("Edited comment with") &&
			!tt.HasText("译 ")
	})
	if err := tt.Click(locales.TranslationCommentAction()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "edited comment translation", func() bool {
		return n.translation.phase == translationReady && tt.HasText("译 Edited comment with")
	})
	if calls, seen, _ := fake.snapshot(); calls != 2 || !slices.Equal(seen[1], []string{"Edited comment with ", "."}) {
		t.Errorf("second translation = %d calls, segments %q", calls, seen)
	}
}

func TestCommentTranslationFailureCanBeRetried(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	fake := newFakeTranslator()
	fake.setError(errors.New("offline"))
	a.translator = fake
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	n := waitNode(t, tt, d, 1)
	tt.Frame()

	if err := tt.Click(locales.TranslationCommentAction()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "translation failure", func() bool {
		return n.translation.phase == translationFailed && tt.HasText(locales.TranslationFailed())
	})
	if !tt.HasText("Root one with") || tt.HasText("译 ") {
		t.Errorf("failed translation did not keep the original comment: %v", tt.Texts())
	}
	fake.setError(nil)
	if err := tt.Click(locales.ActionRetry()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "retried translation", func() bool {
		return n.translation.phase == translationReady &&
			tt.HasText("译 Root one with") &&
			!tt.HasText(locales.TranslationFailed())
	})
	if calls, _, _ := fake.snapshot(); calls != 2 {
		t.Errorf("translation calls = %d, want 2 after retry", calls)
	}
}

func TestStoryTranslationDropsLateResultAfterTextChanges(t *testing.T) {
	story, items := threadFixture()
	api := newFakeAPI()
	api.addItems(sliceValues(items)...)
	a := newTestApp(api)
	fake := newFakeTranslator()
	release := make(chan struct{})
	fake.setBlock(release)
	a.translator = fake
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	waitNode(t, tt, d, 1)
	tt.Frame()

	if err := tt.Click(locales.TranslationStoryAction()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "story translation loading", func() bool {
		return d.translation.phase == translationLoading
	})
	updated := story
	updated.Title = "An edited story title"
	d.story.Set(updated)
	waitFor(t, tt, "edited story without a translation", func() bool {
		return d.storyTranslationView(updated, "").phase == translationIdle &&
			tt.HasText(updated.Title) &&
			!tt.HasText("译 "+story.Title) &&
			tt.HasText(locales.TranslationStoryAction())
	})

	close(release)
	fake.setBlock(nil)
	waitFor(t, tt, "late result discarded", func() bool {
		return d.translation.phase == translationIdle && d.translation.request == 0
	})
	if err := tt.Click(locales.TranslationStoryAction()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "edited story translation", func() bool {
		return d.translation.phase == translationReady && tt.HasText("译 "+updated.Title)
	})
	if calls, seen, _ := fake.snapshot(); calls != 2 || !slices.Equal(seen[1][:1], []string{updated.Title}) {
		t.Errorf("translations = %d calls, second segments %q", calls, seen)
	}
}

const autoTranslationCommentID = 201

// autoTranslationStoryFixture is a story with one English comment. It keeps
// automatic translation tests to one story and one comment, so call counts
// stay deterministic.
func autoTranslationStoryFixture(t *testing.T, title, text string) (*App, *fakeTranslator, hn.Item) {
	t.Helper()
	story := hn.Item{
		ID:          200,
		Type:        "story",
		By:          "pg",
		Time:        testNow.Add(-time.Hour).Unix(),
		Title:       title,
		URL:         "https://example.com/story",
		Text:        text,
		Score:       10,
		Descendants: 1,
		Kids:        []int{autoTranslationCommentID},
	}
	comment := hn.Item{
		ID:     autoTranslationCommentID,
		Type:   "comment",
		Parent: story.ID,
		By:     "alice",
		Time:   testNow.Add(-time.Minute).Unix(),
		Text:   "<p>A comment in English.</p>",
	}
	api := newFakeAPI()
	api.addItems(story, comment)
	a := newTestApp(api)
	fake := newFakeTranslator()
	a.translator = fake
	return a, fake, story
}

func TestAutoTranslateStoryModeLeavesCommentsManual(t *testing.T) {
	a, fake, story := autoTranslationStoryFixture(t, "A story in English", "<p>Story body in English.</p>")
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	tt.SetLocale("zh-Hans")
	a.autoTranslate.Set(autoTranslateStory)

	waitFor(t, tt, "story auto translated", func() bool {
		return d.translation.phase == translationReady && tt.HasText("译 "+story.Title)
	})
	n := waitNode(t, tt, d, autoTranslationCommentID)
	tt.Frame()
	if n.translation.phase != translationIdle {
		t.Errorf("comment translation phase = %d in story-only mode, want idle", n.translation.phase)
	}
	calls, _, targets := fake.snapshot()
	if calls != 1 || targets[0] != "zh-Hans" {
		t.Errorf("translation calls = %d, targets %v; want one to zh-Hans", calls, targets)
	}
}

func TestAutoTranslateCommentsWhenTheyMountInAllMode(t *testing.T) {
	a, fake, story := autoTranslationStoryFixture(t, "A story in English", "<p>Story body in English.</p>")
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	tt.SetLocale("zh-Hans")
	a.autoTranslate.Set(autoTranslateAll)

	n := waitNode(t, tt, d, autoTranslationCommentID)
	waitFor(t, tt, "story and comment auto translated", func() bool {
		return d.translation.phase == translationReady &&
			n.translation.phase == translationReady &&
			tt.HasText("译 "+story.Title) &&
			tt.HasText("译 A comment in English.")
	})
	if calls, _, _ := fake.snapshot(); calls != 2 {
		t.Errorf("translation calls = %d, want 2 (story and comment)", calls)
	}
}

func TestAutoTranslateSkipsContentInTheInterfaceLanguage(t *testing.T) {
	for _, tc := range []struct {
		name      string
		locale    string
		title     string
		text      string
		wantCalls int
	}{
		{
			name:      "Chinese story in Chinese interface",
			locale:    "zh-Hans",
			title:     "我用 Go 写了一个客户端",
			text:      "<p>这是中文自述。</p>",
			wantCalls: 0,
		},
		{
			name:      "English story in English interface",
			locale:    "en",
			title:     "A story in English",
			text:      "<p>English self text.</p>",
			wantCalls: 0,
		},
		{
			name:      "Chinese story in English interface",
			locale:    "en",
			title:     "我用 Go 写了一个客户端",
			text:      "<p>这是中文自述。</p>",
			wantCalls: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, fake, story := autoTranslationStoryFixture(t, tc.title, tc.text)
			d := newStoryDetailForTest(a, story, 0)
			tt := newStoryTester(t, d, 5000)
			tt.SetLocale(tc.locale)
			a.autoTranslate.Set(autoTranslateStory)
			waitNode(t, tt, d, autoTranslationCommentID)
			tt.Frame()
			if tc.wantCalls > 0 {
				waitFor(t, tt, "auto-translated story in the interface language", func() bool {
					return d.translation.phase == translationReady && tt.HasText("译 "+story.Title)
				})
			} else if d.translation.phase != translationIdle || tt.HasText("译 "+story.Title) {
				t.Errorf("same-language story was auto-translated: phase %d, texts %v", d.translation.phase, tt.Texts())
			}
			if calls, _, _ := fake.snapshot(); calls != tc.wantCalls {
				t.Errorf("translation calls = %d, want %d", calls, tc.wantCalls)
			}
		})
	}
}

func TestAutoTranslateStartsWhenTheSettingTurnsOn(t *testing.T) {
	a, fake, story := autoTranslationStoryFixture(t, "A story in English", "<p>Story body in English.</p>")
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	tt.SetLocale("zh-Hans")
	waitNode(t, tt, d, autoTranslationCommentID)
	tt.Frame()
	if calls, _, _ := fake.snapshot(); calls != 0 {
		t.Fatalf("translation calls before enabling auto = %d, want 0", calls)
	}

	a.autoTranslate.Set(autoTranslateStory)
	waitFor(t, tt, "story auto translated after enabling", func() bool {
		return d.translation.phase == translationReady && tt.HasText("译 "+story.Title)
	})
}

func TestAutoTranslateFailureStaysQuietUntilManualRetry(t *testing.T) {
	a, fake, story := autoTranslationStoryFixture(t, "A story in English", "<p>Story body in English.</p>")
	fake.setError(errors.New("offline"))
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	tt.SetLocale("zh-Hans")
	a.autoTranslate.Set(autoTranslateStory)

	waitFor(t, tt, "quiet story auto-translation failure", func() bool {
		return d.translation.phase == translationFailed
	})
	if !d.translation.automatic {
		t.Error("automatic failure lost its automatic mark")
	}
	if tt.HasText(locales.TranslationFailed()) {
		t.Errorf("automatic failure shows the error row: %v", tt.Texts())
	}
	if !tt.HasText(story.Title) {
		t.Errorf("failed translation did not keep the original: %v", tt.Texts())
	}

	// Retrying from the icon is manual, so another failure may show the
	// error row and its retry action.
	if err := tt.Click(locales.TranslationRetry()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "manual retry failure", func() bool {
		return d.translation.phase == translationFailed &&
			!d.translation.automatic &&
			tt.HasText(locales.TranslationFailed())
	})
	fake.setError(nil)
	if err := tt.Click(locales.ActionRetry()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "manual retry after the error row", func() bool {
		return d.translation.phase == translationReady && tt.HasText("译 "+story.Title)
	})
	if calls, _, _ := fake.snapshot(); calls != 3 {
		t.Errorf("translation calls = %d, want 3 (auto, manual failure, manual retry)", calls)
	}
}

func TestAutoTranslateCommentFailureStaysQuiet(t *testing.T) {
	a, fake, story := autoTranslationStoryFixture(t, "我用 Go 写了一个客户端", "<p>这是中文自述。</p>")
	fake.setError(errors.New("offline"))
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	tt.SetLocale("zh-Hans")
	a.autoTranslate.Set(autoTranslateAll)

	n := waitNode(t, tt, d, autoTranslationCommentID)
	waitFor(t, tt, "quiet comment auto-translation failure", func() bool {
		return d.translation.phase == translationIdle && n.translation.phase == translationFailed
	})
	if !n.translation.automatic {
		t.Error("automatic comment failure lost its automatic mark")
	}
	if tt.HasText(locales.TranslationFailed()) {
		t.Errorf("automatic comment failure shows the error row: %v", tt.Texts())
	}
	if !tt.HasText("A comment in English.") {
		t.Errorf("failed comment translation did not keep the original: %v", tt.Texts())
	}

	if err := tt.Click(locales.TranslationRetry()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "manual comment retry failure", func() bool {
		return n.translation.phase == translationFailed &&
			!n.translation.automatic &&
			tt.HasText(locales.TranslationFailed())
	})
	fake.setError(nil)
	if err := tt.Click(locales.ActionRetry()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "manual comment retry success", func() bool {
		return n.translation.phase == translationReady && tt.HasText("译 A comment in English.")
	})
}

func TestAutoTranslateDoesNotRetakeOriginalAfterTextChanges(t *testing.T) {
	a, fake, story := autoTranslationStoryFixture(t, "Original title", "<p>Original text.</p>")
	d := newStoryDetailForTest(a, story, 0)
	tt := newStoryTester(t, d, 5000)
	tt.SetLocale("zh-Hans")
	a.autoTranslate.Set(autoTranslateStory)

	waitFor(t, tt, "auto-translated story", func() bool {
		return d.translation.phase == translationReady && tt.HasText("译 "+story.Title)
	})
	if err := tt.Click(locales.TranslationShowOriginal()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "original after auto-translation", func() bool {
		return d.translation.showingOriginal && tt.HasText(story.Title) && !tt.HasText("译 "+story.Title)
	})

	updated := story
	updated.Title = "Edited title"
	updated.Text = "<p>Edited text.</p>"
	d.story.Set(updated)
	waitFor(t, tt, "edited story stays original", func() bool {
		return d.storyTranslationView(updated, "zh-Hans").phase == translationIdle &&
			tt.HasText(updated.Title) &&
			!tt.HasText("译 "+updated.Title)
	})
	tt.Frame()
	if calls, _, _ := fake.snapshot(); calls != 1 {
		t.Errorf("translation calls = %d after manual original and text change, want 1", calls)
	}

	if err := tt.Click(locales.TranslationStoryAction()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "manual translation of edited story", func() bool {
		return d.translation.phase == translationReady && tt.HasText("译 "+updated.Title)
	})
	if calls, _, _ := fake.snapshot(); calls != 2 {
		t.Errorf("translation calls = %d after manual translation, want 2", calls)
	}
}
