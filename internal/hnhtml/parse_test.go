package hnhtml

import (
	"reflect"
	"testing"
)

func TestParseInlineMarkup(t *testing.T) {
	got := Parse(`Hello <i>world</i> <a href="https://example.com/x">link</a>! &amp; more`)
	want := []Block{{Runs: []Run{
		{Text: "Hello "},
		{Text: "world", Italic: true},
		{Text: " "},
		{Text: "link", Link: "https://example.com/x"},
		{Text: "! & more"},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse:\n got %#v\nwant %#v", got, want)
	}
}

func TestParseParagraphsAndBreaks(t *testing.T) {
	got := Parse(`<p>First.</p><p>Second <b>bold</b><br>line.</p>`)
	want := []Block{
		{Runs: []Run{{Text: "First."}}},
		{Runs: []Run{{Text: "Second "}, {Text: "bold", Bold: true}, {Text: "\nline."}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse:\n got %#v\nwant %#v", got, want)
	}
}

func TestParseCodeBlockPreservesWhitespace(t *testing.T) {
	got := Parse("<p>Before</p><pre><code>line 1\n  line 2\n</code></pre><p>After</p>")
	if len(got) != 3 {
		t.Fatalf("blocks = %#v", got)
	}
	if got[1].Kind != Code || got[1].Code != "line 1\n  line 2" {
		t.Fatalf("code block = %#v", got[1])
	}
	if got[0].Runs[0].Text != "Before" || got[2].Runs[0].Text != "After" {
		t.Fatalf("surrounding paragraphs = %#v", got)
	}
}

func TestParseQuote(t *testing.T) {
	got := Parse(`<blockquote><p>Quoted <i>words</i>.</p></blockquote>`)
	want := []Block{{
		Kind: Quote,
		Runs: []Run{{Text: "Quoted "}, {Text: "words", Italic: true}, {Text: "."}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse:\n got %#v\nwant %#v", got, want)
	}
}

func TestParseLists(t *testing.T) {
	got := Parse(`<ul><li>one</li><li>two</li></ul><ol><li>first</li><li>second</li></ol>`)
	want := []Block{
		{Runs: []Run{{Text: "• one"}}},
		{Runs: []Run{{Text: "• two"}}},
		{Runs: []Run{{Text: "1. first"}}},
		{Runs: []Run{{Text: "2. second"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse:\n got %#v\nwant %#v", got, want)
	}
}

func TestParseInlineCodeAndUnsafeLinks(t *testing.T) {
	got := Parse(`<p>Run <code>go test</code> and <a href="javascript:alert(1)">click</a> or <a href="item?id=42">this</a>.</p>`)
	if len(got) != 1 {
		t.Fatalf("blocks = %#v", got)
	}
	runs := got[0].Runs
	if len(runs) != 5 {
		t.Fatalf("runs = %#v", runs)
	}
	if runs[1].Text != "go test" || !runs[1].Code {
		t.Fatalf("code run = %#v", runs[1])
	}
	if runs[2].Text != " and click or " || runs[2].Link != "" {
		t.Fatalf("unsafe link = %#v", runs[2])
	}
	if runs[3].Text != "this" || runs[3].Link != "https://news.ycombinator.com/item?id=42" {
		t.Fatalf("relative link = %#v", runs[3])
	}
	if runs[4].Text != "." || runs[4].Link != "" {
		t.Fatalf("punctuation after link = %#v", runs[4])
	}
}

func TestParseDropsScriptsAndUnknownTags(t *testing.T) {
	got := Parse(`<script>alert(1)</script><p>safe <span>text</span></p>`)
	want := []Block{{Runs: []Run{{Text: "safe text"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse:\n got %#v\nwant %#v", got, want)
	}
}

func TestParseEmptyAndMalformedInput(t *testing.T) {
	if got := Parse("   "); got != nil {
		t.Fatalf("empty input = %#v", got)
	}
	if got := Parse("plain &amp; text"); len(got) != 1 || got[0].Runs[0].Text != "plain & text" {
		t.Fatalf("plain text = %#v", got)
	}
	if got := Parse("<p>unclosed <i>tag"); len(got) != 1 || got[0].Runs[0].Text != "unclosed " ||
		got[0].Runs[1].Text != "tag" || !got[0].Runs[1].Italic {
		t.Fatalf("malformed input = %#v", got)
	}
}

func TestText(t *testing.T) {
	src := `<p>First <i>paragraph</i>.</p><pre><code>x := 1
y := 2</code></pre><p>Last.</p>`
	want := "First paragraph.\nx := 1\ny := 2\nLast."
	if got := Text(src); got != want {
		t.Fatalf("Text = %q, want %q", got, want)
	}
}

func TestParseLinksBareURLs(t *testing.T) {
	got := Parse(`<p>See https://example.com/a. Also (https://example.com/b), ` +
		`https://en.wikipedia.org/wiki/Foo_(bar)! and http://example.com/c?x=1&amp;y=2#frag</p>`)
	want := []Block{{Runs: []Run{
		{Text: "See "},
		{Text: "https://example.com/a", Link: "https://example.com/a"},
		{Text: ". Also ("},
		{Text: "https://example.com/b", Link: "https://example.com/b"},
		{Text: "), "},
		{Text: "https://en.wikipedia.org/wiki/Foo_(bar)", Link: "https://en.wikipedia.org/wiki/Foo_(bar)"},
		{Text: "! and "},
		{Text: "http://example.com/c?x=1&y=2#frag", Link: "http://example.com/c?x=1&y=2#frag"},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse:\n got %#v\nwant %#v", got, want)
	}
}

func TestParseLinksURLsTypedInStoryText(t *testing.T) {
	// The API returns this text with its slashes as &#x2F; and no <a>
	// around the URLs, as their author typed them.
	got := Parse(`Already flagged:<p>https:&#x2F;&#x2F;news.ycombinator.com&#x2F;item?id=51079241` +
		`<p>https:&#x2F;&#x2F;news.ycombinator.com&#x2F;item?id=51080089` +
		`<p>(was briefly on the frontpage for 15 minutes)`)
	if len(got) != 4 {
		t.Fatalf("blocks = %#v", got)
	}
	for i, id := range []string{"51079241", "51080089"} {
		want := []Run{{Text: "https://news.ycombinator.com/item?id=" + id, Link: "https://news.ycombinator.com/item?id=" + id}}
		if !reflect.DeepEqual(got[i+1].Runs, want) {
			t.Errorf("block %d runs = %#v, want %#v", i+1, got[i+1].Runs, want)
		}
	}
	if plain := Text(`See https:&#x2F;&#x2F;example.com&#x2F;x now`); plain != "See https://example.com/x now" {
		t.Errorf("Text changed the words: %q", plain)
	}
}

func TestParseLeavesLinksAndCodeAlone(t *testing.T) {
	got := Parse(`<p><a href="https://example.com/x">https://other.example/y</a></p>` +
		`<p><code>https://example.com/code</code></p>` +
		`<p>http:// and xhttps://example.com/x are not links</p>`)
	if len(got) != 3 {
		t.Fatalf("blocks = %#v", got)
	}
	if runs := got[0].Runs; len(runs) != 1 || runs[0].Link != "https://example.com/x" || runs[0].Text != "https://other.example/y" {
		t.Errorf("link inside <a> = %#v", runs)
	}
	if runs := got[1].Runs; len(runs) != 1 || !runs[0].Code || runs[0].Link != "" {
		t.Errorf("inline code = %#v", runs)
	}
	for _, run := range got[2].Runs {
		if run.Link != "" {
			t.Errorf("non-URL was linked: %#v", run)
		}
	}
}
