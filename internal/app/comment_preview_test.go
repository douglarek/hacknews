package app

import (
	"testing"

	"github.com/douglarek/hacknews/internal/hnhtml"
)

func TestCommentPreviewHTML(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "paragraphs and line breaks",
			raw:  "first line\nsecond line\n\nthird paragraph",
			want: "<p>first line\nsecond line</p><p>third paragraph</p>",
		},
		{
			name: "italics and literal asterisks",
			raw:  `an *italic* word and \*literal\* plus **`,
			want: "<p>an <i>italic</i> word and *literal* plus *</p>",
		},
		{
			name: "escapes html",
			raw:  "<b>not markup</b> & more",
			want: "<p>&lt;b&gt;not markup&lt;/b&gt; &amp; more</p>",
		},
		{
			name: "indented code",
			raw:  "  x < y\n  z\n\nafter",
			want: "<pre><code>x &lt; y\nz</code></pre><p>after</p>",
		},
		{
			name: "tab-indented code and crlf",
			raw:  "before\r\n\r\n\tone\r\n\ttwo",
			want: "<p>before</p><pre><code>one\ntwo</code></pre>",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := commentPreviewHTML(tc.raw); got != tc.want {
				t.Errorf("commentPreviewHTML() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCommentPreviewTextAndEditCheck(t *testing.T) {
	preview := commentPreviewHTML("First line\nsecond line\n\nnext")
	if got := hnhtml.Text(preview); got != "First line second line\nnext" {
		t.Errorf("preview text = %q", got)
	}
	if !editTextReady("<p>Edited <i>comment.</i></p>", "<p>Original comment.</p>", "Edited comment.") {
		t.Error("the API's rendered edit was not recognized")
	}
	if editTextReady("<p>Original comment.</p>", "<p>Original comment.</p>", "Edited comment.") {
		t.Error("the old API text was mistaken for the edit")
	}
}
