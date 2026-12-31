package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnhtml"
	"github.com/douglarek/hacknews/internal/translate"
	"github.com/egoist/mygo/ui"
)

// translationTimeout covers waiting for a queue slot and trying both
// providers. Each provider attempt has its own shorter timeout.
const translationTimeout = 30 * time.Second

// textTranslator is the part of the translation client the reader uses.
// Tests replace it with a fake that never touches the network.
type textTranslator interface {
	Translate(ctx context.Context, segments []string, target string) (translate.Result, error)
}

func newDefaultTranslator() textTranslator { return translate.NewClient(nil) }

type translationPhase uint8

const (
	translationIdle translationPhase = iota
	translationLoading
	translationReady
	translationFailed
)

// translationState is one story's or comment's translation. target and
// fingerprint say which text the translations belong to; a refresh that
// changes the text makes the state stop matching, so the original shows and
// the translation action offers a fresh request.
type translationState struct {
	phase           translationPhase
	target          string
	fingerprint     string
	translations    []string
	showingOriginal bool
	// automatic marks a translation started by the auto setting, so its
	// failure stays quiet. autoSuppressed remembers the reader chose the
	// original, and keeps automatic translation from taking it back.
	automatic      bool
	autoSuppressed bool
	segments       int
	request        uint64
}

// translationDocument is the translatable content of one story or comment.
// Blocks keep their kind, and runs keep their styling and links; only the
// text chosen by segments is replaced.
type translationDocument struct {
	title  string
	blocks []hnhtml.Block
}

func storyTranslationDocument(story hn.Item) translationDocument {
	var blocks []hnhtml.Block
	if story.HasText() {
		blocks = hnhtml.Parse(story.Text)
	}
	return translationDocument{title: story.Title, blocks: blocks}
}

// segments returns the natural-language stretches to send to a translator,
// in render order. Code blocks, inline code and URLs shown as links stay out.
func (doc translationDocument) segments() []string {
	segments := make([]string, 0, len(doc.blocks)+1)
	if strings.TrimSpace(doc.title) != "" {
		segments = append(segments, doc.title)
	}
	for _, block := range doc.blocks {
		if block.Kind == hnhtml.Code {
			continue
		}
		for _, run := range block.Runs {
			if translatableRun(run) {
				segments = append(segments, run.Text)
			}
		}
	}
	return segments
}

func translatableRun(run hnhtml.Run) bool {
	if run.Code || strings.TrimSpace(run.Text) == "" {
		return false
	}
	if run.Link != "" {
		text := strings.TrimSpace(run.Text)
		lower := strings.ToLower(text)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
			strings.HasPrefix(lower, "mailto:") || strings.EqualFold(text, run.Link) {
			return false
		}
	}
	return true
}

// translated puts translations back into copies of the document's runs.
// A wrong number of translations leaves the document untouched. Chinese and
// Japanese do not put spaces between words, so a space that only separated
// two translated runs is dropped for those targets.
func (doc translationDocument) translated(translations []string, target string) translationDocument {
	if len(translations) != len(doc.segments()) {
		return doc
	}
	out := translationDocument{
		title:  doc.title,
		blocks: make([]hnhtml.Block, len(doc.blocks)),
	}
	next := 0
	if strings.TrimSpace(doc.title) != "" {
		out.title = translations[next]
		next++
	}
	for i, block := range doc.blocks {
		out.blocks[i] = block
		out.blocks[i].Runs = slices.Clone(block.Runs)
		if block.Kind == hnhtml.Code {
			continue
		}
		for j := range out.blocks[i].Runs {
			run := &out.blocks[i].Runs[j]
			if !translatableRun(*run) {
				continue
			}
			run.Text = preserveEdges(run.Text, normalizePunctuation(translations[next], target))
			next++
		}
		if !compactTranslationEdges(target) {
			continue
		}
		for j := 0; j+1 < len(out.blocks[i].Runs); j++ {
			left := &out.blocks[i].Runs[j]
			right := &out.blocks[i].Runs[j+1]
			if !translatableRun(*left) || !translatableRun(*right) {
				continue
			}
			left.Text = strings.TrimRight(left.Text, " \t")
			right.Text = strings.TrimLeft(right.Text, " \t")
		}
	}
	return out
}

func compactTranslationEdges(target string) bool {
	switch target {
	case "zh-Hans", "zh-Hant", "ja":
		return true
	default:
		return false
	}
}

// normalizePunctuation turns punctuation that stayed in a run of its own into
// the target language's full-width form. Only punctuation-only runs change;
// numbers, abbreviations and code keep their ASCII punctuation.
func normalizePunctuation(text, target string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return text
	}
	var replacement string
	switch target {
	case "zh-Hans", "zh-Hant":
		switch trimmed {
		case ".":
			replacement = "。"
		case ",":
			replacement = "，"
		case "?":
			replacement = "？"
		case "!":
			replacement = "！"
		case ":":
			replacement = "："
		case ";":
			replacement = "；"
		case "...":
			replacement = "……"
		}
	case "ja":
		switch trimmed {
		case ".":
			replacement = "。"
		case ",":
			replacement = "、"
		case "?":
			replacement = "？"
		case "!":
			replacement = "！"
		case ":":
			replacement = "："
		case ";":
			replacement = "；"
		case "...":
			replacement = "……"
		}
	}
	if replacement == "" {
		return text
	}
	return strings.Replace(text, trimmed, replacement, 1)
}

// preserveEdges keeps the spaces a run had around inline markup. Translators
// often trim them, which would join the neighboring run's words.
func preserveEdges(original, translated string) string {
	if strings.TrimSpace(original) == "" {
		return original
	}
	trimmed := strings.TrimSpace(translated)
	if trimmed == "" {
		return original
	}
	left := original[:len(original)-len(strings.TrimLeftFunc(original, unicode.IsSpace))]
	right := original[len(strings.TrimRightFunc(original, unicode.IsSpace)):]
	return left + trimmed + right
}

func fingerprintSegments(segments []string) string {
	h := sha256.New()
	for _, segment := range segments {
		fmt.Fprintf(h, "%d:%s", len(segment), segment)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// translationView is what one render needs: the chosen content and the
// effective state after checking that the translation matches the text and
// the interface language.
type translationView struct {
	phase           translationPhase
	target          string
	fingerprint     string
	showingOriginal bool
	// needsTranslation is false when the text's writing system matches the
	// target language, so automatic translation leaves it alone.
	needsTranslation bool
	// automatic says the current translation was started by the auto
	// setting; its failure does not show the error row.
	automatic    bool
	canTranslate bool
	title        string
	blocks       []hnhtml.Block
}

func (t *translationState) view(doc translationDocument, locale, originalTitle string) translationView {
	segments := doc.segments()
	fingerprint := fingerprintSegments(segments)
	target := translate.TargetLanguage(locale)
	phase := t.phase
	if phase == translationIdle || t.target != target || t.fingerprint != fingerprint {
		phase = translationIdle
	}
	view := translationView{
		phase:            phase,
		target:           target,
		fingerprint:      fingerprint,
		canTranslate:     len(segments) > 0,
		needsTranslation: translate.NeedsTranslation(target, segments),
		automatic:        t.automatic,
		title:            originalTitle,
		blocks:           doc.blocks,
	}
	if phase == translationReady {
		view.showingOriginal = t.showingOriginal
		if !t.showingOriginal && len(t.translations) == len(segments) {
			translated := doc.translated(t.translations, target)
			view.title = translated.title
			view.blocks = translated.blocks
		}
	}
	return view
}

func (d *storyDetail) storyTranslationView(story hn.Item, locale string) translationView {
	return d.translation.view(storyTranslationDocument(story), locale, story.Title)
}

func (d *storyDetail) commentTranslationView(n *commentNode, locale string) translationView {
	return n.translation.view(translationDocument{blocks: n.blocks}, locale, "")
}

// storyAutoPending reports whether automatic translation should start for the
// story now. It is read by a Watch, so a change to the setting, the story's
// text or the interface language changes the answer.
func (d *storyDetail) storyAutoPending(c *ui.Context) bool {
	if d == nil || d.app == nil || d.app.autoTranslate == nil {
		return false
	}
	mode := d.app.autoTranslate.Get()
	d.translationRev.Get()
	story := d.story.Get()
	locale := c.Locale()
	if mode < autoTranslateStory || d.app.translator == nil {
		return false
	}
	view := d.storyTranslationView(story, locale)
	return view.phase == translationIdle && view.needsTranslation && !d.translation.autoSuppressed
}

// commentAutoPending reports whether automatic translation should start for a
// mounted comment now. Comments only mount as they come near the screen, so
// this never translates an entire thread up front.
func (d *storyDetail) commentAutoPending(n *commentNode, locale string) bool {
	if d == nil || d.app == nil || d.app.autoTranslate == nil || n == nil {
		return false
	}
	mode := d.app.autoTranslate.Get()
	n.rev.Get()
	if mode != autoTranslateAll || d.app.translator == nil {
		return false
	}
	if n.local || n.item.Deleted || n.item.Dead {
		return false
	}
	view := d.commentTranslationView(n, locale)
	return view.phase == translationIdle && view.needsTranslation && !n.translation.autoSuppressed
}

func (d *storyDetail) autoTranslateStory() {
	if d == nil || d.app == nil || d.app.autoTranslate == nil || d.app.translator == nil {
		return
	}
	if d.app.autoTranslate.Get() < autoTranslateStory {
		return
	}
	c := ui.Current()
	story := d.story.Peek()
	view := d.storyTranslationView(story, c.Locale())
	if view.phase != translationIdle || !view.needsTranslation || d.translation.autoSuppressed {
		return
	}
	d.startStoryTranslation(view, true)
}

func (d *storyDetail) autoTranslateComment(n *commentNode) {
	if d == nil || d.app == nil || d.app.autoTranslate == nil || d.app.translator == nil || n == nil {
		return
	}
	if d.app.autoTranslate.Get() != autoTranslateAll {
		return
	}
	view := d.commentTranslationView(n, ui.Current().Locale())
	if view.phase != translationIdle || !view.needsTranslation || n.translation.autoSuppressed ||
		n.local || n.item.Deleted || n.item.Dead {
		return
	}
	d.startCommentTranslation(n, view, true)
}

// beginTranslationPage gives one mounted page a request context. A view that
// is built again (a language change, for example) cancels the work of the
// view it replaces.
func (d *storyDetail) beginTranslationPage() {
	if d.cancel != nil {
		d.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.ctx, d.cancel = ctx, cancel
	ui.OnCleanup(cancel)
}

func (d *storyDetail) translationRequestContext() (context.Context, context.CancelFunc) {
	parent := context.Background()
	if d.ctx != nil {
		parent = d.ctx
	}
	return context.WithTimeout(parent, translationTimeout)
}

func (d *storyDetail) storyTranslationAction() {
	if d == nil || d.app == nil || d.app.translator == nil {
		return
	}
	c := ui.Current()
	story := d.story.Peek()
	view := d.storyTranslationView(story, c.Locale())
	if !view.canTranslate || view.phase == translationLoading {
		return
	}
	if view.phase == translationReady {
		d.translation.showingOriginal = !view.showingOriginal
		d.translation.autoSuppressed = d.translation.showingOriginal
		d.bumpStoryTranslation()
		return
	}
	d.startStoryTranslation(view, false)
}

func (d *storyDetail) startStoryTranslation(view translationView, automatic bool) {
	story := d.story.Peek()
	segments := storyTranslationDocument(story).segments()
	if len(segments) == 0 {
		return
	}
	request := d.translation.request + 1
	d.translation = translationState{
		phase:       translationLoading,
		target:      view.target,
		fingerprint: view.fingerprint,
		segments:    len(segments),
		request:     request,
		automatic:   automatic,
	}
	d.bumpStoryTranslation()
	c := ui.Current()
	ctx, cancel := d.translationRequestContext()
	go func() {
		defer cancel()
		result, err := d.app.translator.Translate(ctx, segments, view.target)
		c.Post(func() { d.applyStoryTranslation(request, view.target, view.fingerprint, result, err) })
	}()
}

func (d *storyDetail) applyStoryTranslation(request uint64, target, fingerprint string, result translate.Result, err error) {
	if d.translation.request != request || d.translation.target != target || d.translation.fingerprint != fingerprint {
		return
	}
	if d.ctx != nil && d.ctx.Err() != nil {
		return
	}
	if fingerprintSegments(storyTranslationDocument(d.story.Peek()).segments()) != fingerprint {
		if d.translation.request == request {
			// The text changed while the request was in flight. Let a
			// later return to the old text start from idle, not from a
			// loading state whose request has already finished.
			d.translation = translationState{}
		}
		return
	}
	if err != nil || len(result.Segments) != d.translation.segments {
		d.translation.phase = translationFailed
	} else {
		d.translation.phase = translationReady
		d.translation.translations = slices.Clone(result.Segments)
		d.translation.showingOriginal = false
	}
	d.bumpStoryTranslation()
}

func (d *storyDetail) bumpStoryTranslation() {
	if d.translationRev != nil {
		d.translationRev.Set(d.translationRev.Peek() + 1)
	}
}

func (d *storyDetail) commentTranslationAction(n *commentNode) {
	if d == nil || d.app == nil || d.app.translator == nil || n == nil {
		return
	}
	view := d.commentTranslationView(n, ui.Current().Locale())
	if !view.canTranslate || view.phase == translationLoading || n.item.Deleted || n.item.Dead {
		return
	}
	if view.phase == translationReady {
		n.translation.showingOriginal = !view.showingOriginal
		n.translation.autoSuppressed = n.translation.showingOriginal
		n.rev.Set(n.rev.Peek() + 1)
		return
	}
	d.startCommentTranslation(n, view, false)
}

func (d *storyDetail) startCommentTranslation(n *commentNode, view translationView, automatic bool) {
	segments := translationDocument{blocks: n.blocks}.segments()
	if len(segments) == 0 {
		return
	}
	request := n.translation.request + 1
	n.translation = translationState{
		phase:       translationLoading,
		target:      view.target,
		fingerprint: view.fingerprint,
		segments:    len(segments),
		request:     request,
		automatic:   automatic,
	}
	n.rev.Set(n.rev.Peek() + 1)
	c := ui.Current()
	ctx, cancel := d.translationRequestContext()
	go func() {
		defer cancel()
		result, err := d.app.translator.Translate(ctx, segments, view.target)
		c.Post(func() { d.applyCommentTranslation(n, request, view.target, view.fingerprint, result, err) })
	}()
}

func (d *storyDetail) applyCommentTranslation(n *commentNode, request uint64, target, fingerprint string, result translate.Result, err error) {
	if n.translation.request != request || n.translation.target != target || n.translation.fingerprint != fingerprint {
		return
	}
	if d.ctx != nil && d.ctx.Err() != nil {
		return
	}
	if fingerprintSegments(translationDocument{blocks: n.blocks}.segments()) != fingerprint {
		if n.translation.request == request {
			n.translation = translationState{}
		}
		return
	}
	if err != nil || len(result.Segments) != n.translation.segments {
		n.translation.phase = translationFailed
	} else {
		n.translation.phase = translationReady
		n.translation.translations = slices.Clone(result.Segments)
		n.translation.showingOriginal = false
	}
	n.rev.Set(n.rev.Peek() + 1)
}
