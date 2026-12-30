package app

import (
	"html"
	"strings"
)

// commentPreviewHTML renders the reader's raw edit text closely enough to
// show while Hacker News' read API catches up. The site's own rendered
// HTML replaces this preview once the read API returns it.
func commentPreviewHTML(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	var b strings.Builder
	for i := 0; i < len(lines); {
		if strings.TrimSpace(lines[i]) == "" {
			i++
			continue
		}
		if isIndentedCode(lines[i]) {
			var code []string
			for i < len(lines) && isIndentedCode(lines[i]) {
				code = append(code, trimCodeIndent(lines[i]))
				i++
			}
			b.WriteString("<pre><code>")
			b.WriteString(html.EscapeString(strings.Join(code, "\n")))
			b.WriteString("</code></pre>")
			continue
		}
		b.WriteString("<p>")
		first := true
		for i < len(lines) && strings.TrimSpace(lines[i]) != "" && !isIndentedCode(lines[i]) {
			if !first {
				b.WriteString("<br>")
			}
			first = false
			b.WriteString(html.EscapeString(lines[i]))
			i++
		}
		b.WriteString("</p>")
	}
	return b.String()
}

func isIndentedCode(line string) bool {
	return strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
}

func trimCodeIndent(line string) string {
	if strings.HasPrefix(line, "\t") {
		return line[1:]
	}
	return line[4:]
}
