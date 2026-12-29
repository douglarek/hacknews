package translate

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"

	xhtml "golang.org/x/net/html"
)

const (
	googleTranslateURL = "https://translate-pa.googleapis.com/v1/translateHtml"
	// The public key embedded in Google's web translation front end. It is
	// not a user's Cloud Translation key and grants no quota of its own.
	googleTranslateAPIKey = "AIzaSyATBXajvzQLTDHEQbcpq0Ihe0vWDHmO520"
	// translateHtml takes one segment per request; a few in flight keep a
	// multi-paragraph comment from waiting on one round trip per paragraph.
	googleWorkers = 3
)

// googleProvider speaks the HTML endpoint behind Google's translation front
// end. It escapes input and protects line breaks with <br> tags, then turns
// the translated HTML back into plain text.
type googleProvider struct {
	http   *http.Client
	url    string
	apiKey string
}

func (p *googleProvider) Name() string { return ProviderGoogle }

func (p *googleProvider) Translate(ctx context.Context, segments []string, target string) ([]string, string, error) {
	if len(segments) == 0 {
		return nil, "", nil
	}
	translations := make([]string, len(segments))
	sources := make([]string, len(segments))
	errs := make([]error, len(segments))

	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(googleWorkers, len(segments)) {
		wg.Go(func() {
			for i := range jobs {
				translations[i], sources[i], errs[i] = p.translateOne(ctx, segments[i], target)
			}
		})
	}
	for i := range segments {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, "", err
	}
	source := ""
	for _, detected := range sources {
		if detected != "" {
			source = detected
			break
		}
	}
	return translations, source, nil
}

func (p *googleProvider) translateOne(ctx context.Context, segment, target string) (string, string, error) {
	// translateHtml reads its input as HTML: escaping keeps literal markup,
	// and <br> keeps newlines that HTML would otherwise collapse.
	text := html.EscapeString(strings.ReplaceAll(strings.ReplaceAll(segment, "\r\n", "\n"), "\r", "\n"))
	text = strings.ReplaceAll(text, "\n", "<br>")
	body, err := json.Marshal([]any{
		[]any{
			[]string{text},
			"auto",
			googleTarget(target),
		},
		"wt_lib",
	})
	if err != nil {
		return "", "", fmt.Errorf("encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(body))
	if err != nil {
		return "", "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json+protobuf")
	req.Header.Set("X-Goog-API-Key", p.apiKey)
	req.Header.Set("User-Agent", userAgent)
	resp, err := p.http.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", httpStatusError(resp)
	}
	data, err := readResponse(resp.Body)
	if err != nil {
		return "", "", err
	}
	var payload []any
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", "", fmt.Errorf("decode response: %w", err)
	}
	if len(payload) == 0 {
		return "", "", errors.New("response has no translations")
	}
	first, ok := payload[0].([]any)
	if !ok || len(first) == 0 {
		return "", "", errors.New("response has no translated text")
	}
	text, ok = first[0].(string)
	if !ok {
		return "", "", errors.New("response translation is not text")
	}
	source := ""
	if len(payload) > 1 {
		if detected, ok := payload[1].([]any); ok && len(detected) > 0 {
			source, _ = detected[0].(string)
		}
	}
	return htmlText(text), strings.TrimSpace(source), nil
}

// htmlText turns the HTML-encoded translation back into plain text. Entities
// are decoded, <br> becomes a newline, and any tag the translator adds or
// keeps is dropped while its text remains.
func htmlText(fragment string) string {
	doc, err := xhtml.Parse(strings.NewReader(fragment))
	if err != nil {
		return html.UnescapeString(fragment)
	}
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		switch n.Type {
		case xhtml.TextNode:
			b.WriteString(n.Data)
			return
		case xhtml.ElementNode:
			switch n.Data {
			case "br":
				b.WriteByte('\n')
				return
			case "script", "style":
				return
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return b.String()
}
