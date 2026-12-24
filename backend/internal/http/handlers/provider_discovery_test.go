package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestProviderDiscoveryCustomAndUpstreamError(t *testing.T) {
	store := &gcpStore{item: map[string]any{"id": "connection", "provider": "openai-compatible-test", "apiKey": "secret", "providerSpecificData": map[string]any{"baseUrl": "https://example.invalid/v1/"}}}
	calls := 0
	handler := &ProviderDiscovery{Connections: store, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://example.invalid/v1/models" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatal("wrong discovery request")
		}
		if calls > 1 {
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(`denied`))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"model"}]}`))}, nil
	})}}
	w := httptest.NewRecorder()
	handler.Get(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"model"`) {
		t.Fatal(w.Body.String())
	}
	w = httptest.NewRecorder()
	handler.Get(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 403 || !strings.Contains(w.Body.String(), "Failed to fetch models: 403") {
		t.Fatal(w.Body.String())
	}
	store.item = nil
	w = httptest.NewRecorder()
	handler.Get(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}

// TestProviderDiscoveryAntigravity cobre o caso dedicado do handler: o
// catálogo dinâmico do fetchAvailableModels (mesmo módulo do gateway) e o
// erro do fetch virando 502 explícito pro dashboard.
func TestProviderDiscoveryAntigravity(t *testing.T) {
	agModelsCache = map[string]agModelsEntry{}
	failFetch := true
	store := &gcpStore{item: map[string]any{"id": "connection", "provider": "antigravity", "accessToken": "oauth-token", "email": "discovery-user@example.com"}}
	handler := &ProviderDiscovery{Connections: store, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != agModelsURL || r.Method != http.MethodPost {
			t.Fatalf("discovery request: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer oauth-token" || r.Header.Get("User-Agent") != agUserAgent {
			t.Fatalf("discovery headers: %v", r.Header)
		}
		if failFetch {
			return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader(`boom`))}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{
			"models": {"gemini-3.8-flash-tiered": {"displayName": "Gemini 3.8 Flash", "maxTokens": 1048576, "maxOutputTokens": 65536}, "gemini-2.5-flash": {"displayName": "Gemini 2.5 Flash"}},
			"tieredModelIds": {"flash": ["gemini-3.8-flash-tiered"]},
			"agentModelSorts": [{"groups": [{"modelIds": ["gemini-2.5-flash"]}]}]
		}`))}, nil
	})}}
	// Falha do fetch vira 502 explícito (antes: 400 "does not support models listing").
	w := httptest.NewRecorder()
	handler.Get(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 502 || !strings.Contains(w.Body.String(), "Failed to fetch models") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	failFetch = false
	w = httptest.NewRecorder()
	handler.Get(w, httptest.NewRequest("GET", "/", nil))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `"id":"gemini-2.5-flash"`) || !strings.Contains(body, `"id":"gemini-3.8-flash-tiered-high"`) || !strings.Contains(body, "Gemini 3.8 Flash (High)") {
		t.Fatalf("%d %s", w.Code, body)
	}
	// Ids crus (sem prefixo ag/) pra casar com o fluxo de import do dashboard.
	if strings.Contains(body, `"ag/`) {
		t.Fatal(body)
	}
}

func TestProviderDiscoveryCodex(t *testing.T) {
	store := &gcpStore{item: map[string]any{"id": "connection", "provider": "codex", "accessToken": "tok"}}
	handler := &ProviderDiscovery{Connections: store, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://chatgpt.com/backend-api/codex/models?client_version=0.159.0" {
			t.Fatal("wrong codex discovery URL: " + r.URL.String())
		}
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("originator") != "codex_cli_rs" || r.Header.Get("User-Agent") != "codex_cli_rs/0.159.0" {
			t.Fatal("missing codex identity headers")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"models":[{"slug":"gpt-6.1-sol","display_name":"GPT 6.1 Sol"}]}`))}, nil
	})}}
	w := httptest.NewRecorder()
	handler.Get(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"gpt-6.1-sol"`) || !strings.Contains(w.Body.String(), "GPT 6.1 Sol") {
		t.Fatal(w.Body.String())
	}
}

// Os casos que viviam num switch por nome agora são dado de discovery.json:
// cada provedor descreve sua listagem (url, headers, ?key=, resourcePath) e o
// handler é um caminho só. Um provider novo entra editando o JSON, não o Go.
func TestProviderDiscoveryIsDataDriven(t *testing.T) {
	cases := []struct {
		provider string
		conn     map[string]any
		wantURL  string
		wantHdr  map[string]string
	}{
		{"claude", map[string]any{"id": "c", "provider": "claude", "apiKey": "sk-ant"}, "https://api.anthropic.com/v1/models", map[string]string{"x-api-key": "sk-ant", "Anthropic-Version": "2023-06-01"}},
		{"gemini", map[string]any{"id": "g", "provider": "gemini", "apiKey": "AIza"}, "https://generativelanguage.googleapis.com/v1beta/models?key=AIza", nil},
		{"codex", map[string]any{"id": "x", "provider": "codex", "accessToken": "tok"}, "https://chatgpt.com/backend-api/codex/models?client_version=0.159.0", map[string]string{"User-Agent": "codex_cli_rs/0.159.0", "originator": "codex_cli_rs"}},
		{"qwen", map[string]any{"id": "q", "provider": "qwen", "apiKey": "k", "providerSpecificData": map[string]any{"resourceUrl": "https://dash.qwen.example/v1"}}, "https://dash.qwen.example/v1/models", nil},
	}
	for _, c := range cases {
		var gotURL string
		var gotHdr http.Header
		store := &gcpStore{item: c.conn}
		handler := &ProviderDiscovery{Connections: store, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
			gotURL, gotHdr = r.URL.String(), r.Header
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"m","display_name":"M"}]}`))}, nil
		})}}
		w := httptest.NewRecorder()
		handler.Get(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", c.provider, w.Code, w.Body.String())
		}
		if gotURL != c.wantURL {
			t.Errorf("%s url: %q want %q", c.provider, gotURL, c.wantURL)
		}
		for k, v := range c.wantHdr {
			if gotHdr.Get(k) != v {
				t.Errorf("%s header %s: %q want %q", c.provider, k, gotHdr.Get(k), v)
			}
		}
	}
	// codex: formato slug/display_name vira id/name sem caso por nome.
	if !strings.Contains(func() string {
		store := &gcpStore{item: map[string]any{"id": "x", "provider": "codex", "accessToken": "t"}}
		handler := &ProviderDiscovery{Connections: store, Client: &http.Client{Transport: kiroImportTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`[{"slug":"gpt-5","display_name":"GPT 5"}]`))}, nil
		})}}
		w := httptest.NewRecorder()
		handler.Get(w, httptest.NewRequest("GET", "/", nil))
		return w.Body.String()
	}(), `"id":"gpt-5","name":"GPT 5"`) {
		t.Fatal("codex slug/display_name nao normalizado")
	}
	// Sem nome de provider escrito no handler fora do registry de executores.
	src, _ := os.ReadFile("provider_discovery.go")
	for _, name := range []string{`case "gemini"`, `case "codex"`, `case "qwen"`, `case "claude"`, `provider == "gemini"`} {
		if strings.Contains(string(src), name) {
			t.Errorf("handler ainda tem caso por nome: %s", name)
		}
	}
}
