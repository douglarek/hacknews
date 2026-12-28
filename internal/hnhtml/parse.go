// Package hnhtml turns the small, safe subset of HTML that the Hacker News
// API returns for comments and self posts into blocks that a native UI can
// draw without a web view.
package hnhtml

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// Kind is how a block is laid out.
type Kind uint8

const (
	// Paragraph is normal text, wrapping across as many lines as it needs.
	Paragraph Kind = iota
	// Code is preformatted text; whitespace and line breaks are significant.
	Code
	// Quote is a paragraph inside a blockquote.
	Quote
)

// Run is a stretch of text with one style.
type Run struct {
	Text   string
	Bold   bool
	Italic bool
	Code   bool
	Link   string
}

// Block is one paragraph, code block or quoted paragraph.
type Block struct {
	Kind Kind
	Runs []Run
	Code string
}

// Parse converts the HTML found in Item.Text into blocks. Unknown tags keep
// their text, script and style elements are dropped, and links with schemes
// other than http, https and mailto are unlinked.
func Parse(src string) []Block {
	src = strings.TrimSpace(src)
	if src == "" {
		return nil
	}
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return []Block{{Runs: []Run{{Text: src}}}}
	}
	p := &parser{}
	p.walk(doc)
	p.flush()
	return p.blocks
}

// Text returns the plain text of src, with paragraphs and code blocks on
// lines of their own.
func Text(src string) string {
	var b strings.Builder
	for i, block := range Parse(src) {
		if i > 0 {
			b.WriteByte('\n')
		}
		if block.Kind == Code {
			b.WriteString(block.Code)
			continue
		}
		for _, run := range block.Runs {
			b.WriteString(run.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

type parser struct {
	blocks []Block
	runs   []Run
	kind   Kind

	italic int
	bold   int
	code   int
	link   string

	lists []listKind
}

type listKind struct {
	ordered bool
	next    int
}

func (p *parser) walk(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		p.text(n.Data)
	case html.DocumentNode:
		p.walkChildren(n)
	case html.ElementNode:
		p.element(n)
	}
}

func (p *parser) walkChildren(n *html.Node) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		p.walk(child)
	}
}

func (p *parser) element(n *html.Node) {
	switch n.Data {
	case "script", "style", "noscript":
		return
	case "p":
		p.flush()
		p.walkChildren(n)
		p.flush()
	case "br":
		p.runs = append(p.runs, Run{Text: "\n"})
	case "pre":
		p.flush()
		if code := codeText(n); strings.TrimSpace(code) != "" {
			p.blocks = append(p.blocks, Block{Kind: Code, Code: strings.Trim(code, "\n")})
		}
	case "blockquote":
		p.flush()
		outer := p.kind
		p.kind = Quote
		p.walkChildren(n)
		p.flush()
		p.kind = outer
	case "div", "section", "article":
		p.flush()
		p.walkChildren(n)
		p.flush()
	case "ul", "ol":
		p.flush()
		p.lists = append(p.lists, listKind{ordered: n.Data == "ol", next: 1})
		p.walkChildren(n)
		p.lists = p.lists[:len(p.lists)-1]
		p.flush()
	case "li":
		p.flush()
		p.startListItem()
		p.walkChildren(n)
		p.flush()
	case "a":
		outer := p.link
		p.link = resolveLink(attr(n, "href"))
		p.walkChildren(n)
		p.link = outer
	case "i", "em":
		p.italic++
		p.walkChildren(n)
		p.italic--
	case "b", "strong":
		p.bold++
		p.walkChildren(n)
		p.bold--
	case "code":
		p.code++
		p.walkChildren(n)
		p.code--
	default:
		p.walkChildren(n)
	}
}

func (p *parser) startListItem() {
	prefix := "• "
	if n := len(p.lists); n > 0 {
		list := &p.lists[n-1]
		if list.ordered {
			prefix = strconv.Itoa(list.next) + ". "
			list.next++
		}
	}
	p.runs = append(p.runs, Run{Text: prefix})
}

func (p *parser) text(data string) {
	if p.code > 0 {
		data = strings.ReplaceAll(data, "\r\n", "\n")
	}
	data = collapseSpace(data)
	if data == "" {
		return
	}
	p.runs = append(p.runs, Run{
		Text:   data,
		Bold:   p.bold > 0,
		Italic: p.italic > 0,
		Code:   p.code > 0,
		Link:   p.link,
	})
}

func (p *parser) flush() {
	runs := normalize(p.runs)
	p.runs = nil
	if len(runs) == 0 {
		return
	}
	p.blocks = append(p.blocks, Block{Kind: p.kind, Runs: linkify(runs)})
}

// linkify splits plain runs at the URLs typed in them. HN usually wraps a
// URL in an <a> element, but not when it was typed as text in a story or a
// comment; those URLs are still meant to be followed. Links already in the
// HTML and inline code are left as they are.
func linkify(runs []Run) []Run {
	out := make([]Run, 0, len(runs))
	for _, run := range runs {
		if run.Link != "" || run.Code {
			out = append(out, run)
			continue
		}
		text := run.Text
		for {
			start, end := nextBareURL(text)
			if start < 0 {
				break
			}
			if start > 0 {
				plain := run
				plain.Text = text[:start]
				out = append(out, plain)
			}
			link := run
			link.Text = text[start:end]
			link.Link = resolveLink(link.Text)
			out = append(out, link)
			text = text[end:]
		}
		if text != "" {
			plain := run
			plain.Text = text
			out = append(out, plain)
		}
	}
	return out
}

// nextBareURL finds the first http or https URL in s, and returns its byte
// range. A URL ends at whitespace, a quote, an angle bracket or a backtick,
// and trailing sentence punctuation and unbalanced brackets do not belong
// to it.
func nextBareURL(s string) (start, end int) {
	for i := 0; i < len(s); i++ {
		if s[i] != 'h' && s[i] != 'H' {
			continue
		}
		if i > 0 {
			if r, _ := utf8.DecodeLastRuneInString(s[:i]); unicode.IsLetter(r) || unicode.IsDigit(r) {
				continue
			}
		}
		rest := s[i:]
		prefix := 0
		switch {
		case hasPrefixFold(rest, "https://"):
			prefix = len("https://")
		case hasPrefixFold(rest, "http://"):
			prefix = len("http://")
		default:
			continue
		}
		j := prefix
		for j < len(rest) && !endsURL(rest[j]) {
			j++
		}
		raw := trimURLPunct(rest[:j])
		if len(raw) <= prefix {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			continue
		}
		return i, i + len(raw)
	}
	return -1, -1
}

func endsURL(c byte) bool {
	return c <= ' ' || c == '<' || c == '>' || c == '"' || c == '`'
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// trimURLPunct drops the punctuation a sentence puts around a URL: full
// stops and commas at the end, and closing brackets that were opened
// before the URL rather than inside it.
func trimURLPunct(s string) string {
	for len(s) > 0 {
		last := s[len(s)-1]
		switch last {
		case '.', ',', ';', ':', '!', '?', '\'', '"':
			s = s[:len(s)-1]
		case ')', ']', '}':
			var open byte
			switch last {
			case ')':
				open = '('
			case ']':
				open = '['
			case '}':
				open = '{'
			}
			if strings.Count(s, string(open)) >= strings.Count(s, string(last)) {
				return s
			}
			s = s[:len(s)-1]
		default:
			return s
		}
	}
	return s
}

// normalize trims paragraph edges and merges adjacent runs with the same
// style so the UI shapes as few runs as possible.
func normalize(runs []Run) []Run {
	out := make([]Run, 0, len(runs))
	started := false
	for _, run := range runs {
		if !started {
			run.Text = strings.TrimLeftFunc(run.Text, func(r rune) bool {
				return unicode.IsSpace(r) && r != '\n'
			})
		}
		if run.Text == "" {
			continue
		}
		started = true
		if n := len(out); n > 0 && out[n-1].Bold == run.Bold && out[n-1].Italic == run.Italic &&
			out[n-1].Code == run.Code && out[n-1].Link == run.Link {
			out[n-1].Text += run.Text
			continue
		}
		out = append(out, run)
	}
	// Trim the end of the paragraph, which may be inside the last run.
	for len(out) > 0 {
		last := &out[len(out)-1]
		trimmed := strings.TrimRightFunc(last.Text, unicode.IsSpace)
		if trimmed == "" {
			out = out[:len(out)-1]
			continue
		}
		last.Text = trimmed
		break
	}
	return out
}

// collapseSpace turns each run of Unicode whitespace into one space,
// keeping one at either edge so words on the far sides of inline tags do
// not run together.
func collapseSpace(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

// codeText collects a <pre> element's text, turning <br> into newlines and
// dropping elements that are not text.
func codeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(strings.ReplaceAll(n.Data, "\r\n", "\n"))
		case html.ElementNode:
			if n.Data == "br" {
				b.WriteByte('\n')
				return
			}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
	}
	walk(n)
	return b.String()
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

const hnBase = "https://news.ycombinator.com/"

// resolveLink accepts http, https and mailto links. Relative links resolve
// against news.ycombinator.com, where HN's own links live.
func resolveLink(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if !u.IsAbs() {
		base, _ := url.Parse(hnBase)
		u = base.ResolveReference(u)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		return u.String()
	default:
		return ""
	}
}
