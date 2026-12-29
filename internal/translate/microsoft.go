package translate

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	microsoftTranslateURL = "https://edge.microsoft.com/translate/translatetext"
	// Keep responses bounded so a surprise HTML page cannot exhaust memory.
	maxResponseBytes = 4 << 20
)

// microsoftProvider speaks the unauthenticated Edge endpoint. It accepts a
// JSON string array and preserves the input order.
type microsoftProvider struct {
	http *http.Client
	url  string
}

func (p *microsoftProvider) Name() string { return ProviderMicrosoft }

func (p *microsoftProvider) Translate(ctx context.Context, segments []string, target string) ([]string, string, error) {
	if len(segments) == 0 {
		return nil, "", nil
	}
	// The front end escapes text before sending it and decodes the response;
	// this keeps markup, quotes and ampersands literal through translation.
	escaped := make([]string, len(segments))
	for i, segment := range segments {
		escaped[i] = html.EscapeString(segment)
	}
	body, err := json.Marshal(escaped)
	if err != nil {
		return nil, "", fmt.Errorf("encode request: %w", err)
	}
	endpoint, err := url.Parse(p.url)
	if err != nil {
		return nil, "", fmt.Errorf("parse endpoint: %w", err)
	}
	query := endpoint.Query()
	query.Set("from", "")
	query.Set("to", target)
	query.Set("isEnterpriseClient", "false")
	endpoint.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", httpStatusError(resp)
	}
	data, err := readResponse(resp.Body)
	if err != nil {
		return nil, "", err
	}
	var payload []struct {
		DetectedLanguage *struct {
			Language string `json:"language"`
		} `json:"detectedLanguage"`
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, "", fmt.Errorf("decode response: %w", err)
	}
	if len(payload) != len(segments) {
		return nil, "", fmt.Errorf("got %d results for %d segments", len(payload), len(segments))
	}
	translations := make([]string, len(segments))
	source := ""
	for i, item := range payload {
		if len(item.Translations) == 0 {
			return nil, "", fmt.Errorf("missing translation for segment %d", i)
		}
		translations[i] = html.UnescapeString(item.Translations[0].Text)
		if source == "" && item.DetectedLanguage != nil {
			source = strings.TrimSpace(item.DetectedLanguage.Language)
		}
	}
	return translations, source, nil
}

const userAgent = "Hacknews"

func readResponse(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("response exceeds %d bytes", maxResponseBytes)
	}
	return data, nil
}

func httpStatusError(resp *http.Response) error {
	detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	detail = bytes.TrimSpace(detail)
	if len(detail) == 0 {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	return fmt.Errorf("HTTP %s: %s", resp.Status, detail)
}
