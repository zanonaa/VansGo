package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderClientSanitizesAndPaginates(t *testing.T) {
	store := &availabilityStub{items: []map[string]any{
		{"id": "a", "provider": "kiro", "authType": "api_key", "name": strings.Repeat("a", 40), "accessToken": "SECRET", "priority": float64(2), "isActive": false, "providerSpecificData": map[string]any{"region": "us-east-1", "clientSecret": "SECRET"}},
		{"id": "b", "provider": "claude", "authType": "oauth", "priority": float64(1)},
		{"id": "c", "provider": "unknown", "authType": "oauth"},
	}}
	h := &ProviderClient{Connections: store}
	w := httptest.NewRecorder()
	h.Get(w, httptest.NewRequest("GET", "/?provider=kiro&page=100&pageSize=1&accountStatus=inactive", nil))
	if w.Code != 200 || strings.Contains(w.Body.String(), "SECRET") {
		t.Fatalf("status or secret leak: %d", w.Code)
	}
	var result struct {
		Connections []map[string]any `json:"connections"`
		Pagination  map[string]int   `json:"pagination"`
		Totals      map[string]int   `json:"totals"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	// Toda conexão oauth entra no tracker (inclusive de provider desconhecido:
	// a tela mostra "usage não implementado" em vez de esconder a conta).
	if len(result.Connections) != 1 || result.Connections[0]["name"] != "aaaaaaaa***" || result.Pagination["page"] != 1 || result.Totals["eligibleConnections"] != 3 {
		t.Fatalf("unexpected response: %v", result)
	}
}

// trackerEligible decide pelo authType da CONEXÃO, não pela categoria do
// provider: glm/kimi são category "oauth" mas usados como API key.
func TestTrackerEligibleByConnectionAuthType(t *testing.T) {
	cases := []struct {
		connection map[string]any
		want       bool
		why        string
	}{
		{map[string]any{"provider": "glm", "authType": "apikey"}, true, "glm é dual-auth; conexão API key tem quota"},
		{map[string]any{"provider": "kimi", "authType": "api_key"}, true, "kimi idem (grafia api_key)"},
		{map[string]any{"provider": "openai", "authType": "apikey"}, false, "API key de provider sem executor de quota não entra"},
		{map[string]any{"provider": "codex", "authType": "oauth"}, true, "OAuth puro"},
		{map[string]any{"provider": "unknown-provider", "authType": "oauth"}, true, "OAuth de provider novo entra sem mudar lista"},
		{map[string]any{"provider": "antigravity-acp", "authType": "oauth"}, true, "ACP registra como oauth"},
		{map[string]any{"provider": "antigravity-acp", "authType": "acp"}, true, "e também como acp"},
		{map[string]any{"provider": "glm", "authType": "cookie"}, false, "web cookie não tem tracker"},
		{map[string]any{"provider": "glm"}, false, "sem authType"},
	}
	for _, c := range cases {
		if got := trackerEligible(c.connection); got != c.want {
			t.Errorf("%v: got %v want %v (%s)", c.connection, got, c.want, c.why)
		}
	}
}

// providerUsageIndex nunca devolve -1: provider fora da lista vai depois dos
// conhecidos (ordem alfabética), e não some da tela.
func TestProviderUsageIndexNeverNegative(t *testing.T) {
	if providerUsageIndex("antigravity") != 0 || providerUsageIndex("antigravity-acp") != 1 {
		t.Fatal("ordem preferencial")
	}
	if providerUsageIndex("never-seen") != len(usageProviderOrder) {
		t.Fatalf("desconhecido: %d", providerUsageIndex("never-seen"))
	}
}
