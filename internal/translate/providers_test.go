package translate

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestMicrosoftProviderRequestAndResponse(t *testing.T) {
	var gotBody []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type = %q", r.Header.Get("Content-Type"))
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing user agent")
		}
		query := r.URL.Query()
		if !query.Has("from") || query.Get("from") != "" {
			t.Errorf("from = %q (present %v), want empty", query.Get("from"), query.Has("from"))
		}
		if query.Get("to") != "zh-Hans" {
			t.Errorf("to = %q, want zh-Hans", query.Get("to"))
		}
		if query.Get("isEnterpriseClient") != "false" {
			t.Errorf("isEnterpriseClient = %q", query.Get("isEnterpriseClient"))
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if err := json.Unmarshal(data, &gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = io.WriteString(w, `[{"detectedLanguage":{"language":"en"},"translations":[{"text":"你好 &amp; 世界"}]},{"translations":[{"text":"第二段"}]}]`)
	}))
	defer server.Close()
	provider := &microsoftProvider{http: server.Client(), url: server.URL}
	translations, source, err := provider.Translate(context.Background(), []string{"Hello & world", "Second"}, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gotBody, []string{"Hello &amp; world", "Second"}) {
		t.Errorf("request body = %q, want HTML-escaped text", gotBody)
	}
	if source != "en" {
		t.Errorf("source = %q, want en", source)
	}
	if want := []string{"你好 & 世界", "第二段"}; !slices.Equal(translations, want) {
		t.Errorf("translations = %q, want %q", translations, want)
	}
}

func TestMicrosoftProviderRejectsBadStatusAndCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/status":
			http.Error(w, "slow down", http.StatusTooManyRequests)
		default:
			_, _ = io.WriteString(w, `[{"translations":[{"text":"one"}]}]`)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/status", "429"},
		{"/short", "1 results for 2 segments"},
	} {
		provider := &microsoftProvider{http: server.Client(), url: server.URL + tc.path}
		if _, _, err := provider.Translate(context.Background(), []string{"One", "Two"}, "zh-Hans"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s error = %v, want %q", tc.path, err, tc.want)
		}
	}
}

type googleRequest struct {
	text   string
	source string
	target string
	client string
}

func decodeGoogleRequest(t *testing.T, data []byte) googleRequest {
	t.Helper()
	var top []any
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	if len(top) != 2 || top[1] != "wt_lib" {
		t.Fatalf("request = %#v, want [[[text], from, to], wt_lib]", top)
	}
	inner, ok := top[0].([]any)
	if !ok || len(inner) != 3 {
		t.Fatalf("request inner = %#v", top[0])
	}
	texts, ok := inner[0].([]any)
	if !ok || len(texts) != 1 {
		t.Fatalf("request texts = %#v, want one segment", inner[0])
	}
	text, _ := texts[0].(string)
	source, _ := inner[1].(string)
	target, _ := inner[2].(string)
	client, _ := top[1].(string)
	return googleRequest{text: text, source: source, target: target, client: client}
}

func TestGoogleProviderRequestAndResponse(t *testing.T) {
	var requests []googleRequest
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/json+protobuf" {
			t.Errorf("content type = %q", r.Header.Get("Content-Type"))
		}
		if r.Header.Get("X-Goog-API-Key") == "" {
			t.Error("missing API key header")
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		req := decodeGoogleRequest(t, data)
		mu.Lock()
		requests = append(requests, req)
		mu.Unlock()
		// Echo the text with a marker so the test can see order and
		// decoding. The HTML response mirrors the endpoint's shape.
		_, _ = io.WriteString(w, `[["`+req.text+` &lt;下一行&gt;<br>第二行"],["en"]]`)
	}))
	defer server.Close()
	provider := &googleProvider{http: server.Client(), url: server.URL, apiKey: "test-key"}
	translations, source, err := provider.Translate(context.Background(), []string{"One & <two>\nthree"}, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if source != "en" {
		t.Errorf("source = %q, want en", source)
	}
	if want := "One & <two>\nthree <下一行>\n第二行"; translations[0] != want {
		t.Errorf("translation = %q, want %q", translations[0], want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	req := requests[0]
	if req.source != "auto" || req.target != "zh-CN" || req.client != "wt_lib" {
		t.Errorf("request = %+v, want source auto, target zh-CN", req)
	}
	if req.text != "One &amp; &lt;two&gt;<br>three" {
		t.Errorf("request text = %q", req.text)
	}
}

func TestGoogleProviderTranslatesEverySegmentInOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		req := decodeGoogleRequest(t, data)
		_, _ = io.WriteString(w, `[["译文(`+req.text+`)"],["fr"]]`)
	}))
	defer server.Close()
	provider := &googleProvider{http: server.Client(), url: server.URL, apiKey: "test-key"}
	segments := []string{"zero", "one", "two", "three", "four"}
	translations, source, err := provider.Translate(context.Background(), segments, "zh-Hans")
	if err != nil {
		t.Fatal(err)
	}
	if source != "fr" {
		t.Errorf("source = %q, want fr", source)
	}
	for i, segment := range segments {
		if want := "译文(" + segment + ")"; translations[i] != want {
			t.Errorf("translation %d = %q, want %q", i, translations[i], want)
		}
	}
}

func TestGoogleProviderErrorsOnBadResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/status" {
			http.Error(w, "nope", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `[[]]`)
	}))
	defer server.Close()
	for _, tc := range []struct {
		path string
	}{
		{"/status"},
		{"/empty"},
	} {
		provider := &googleProvider{http: server.Client(), url: server.URL + tc.path, apiKey: "test-key"}
		if _, _, err := provider.Translate(context.Background(), []string{"Hello"}, "zh-Hans"); err == nil {
			t.Errorf("%s: translation succeeded, want an error", tc.path)
		}
	}
}

func TestGoogleTargetUsesLanguageCodes(t *testing.T) {
	for _, tc := range []struct {
		target string
		want   string
	}{
		{"zh-Hans", "zh-CN"},
		{"zh-Hant", "zh-TW"},
		{"en", "en"},
		{"ja", "ja"},
	} {
		if got := googleTarget(tc.target); got != tc.want {
			t.Errorf("googleTarget(%q) = %q, want %q", tc.target, got, tc.want)
		}
	}
}
