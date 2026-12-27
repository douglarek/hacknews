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
