package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// O registro é a fonte única de "quem tem quota": os executores que existiam
// no antigo switch estão todos lá, e provider sem executor recebe a mensagem
// padrão (não 5xx, não lista).
func TestUsageRegistryCoversFormerSwitch(t *testing.T) {
	for _, p := range []string{"claude", "codex", "qwen", "iflow", "deepseek", "antigravity-acp", "ollama",
		"vercel-ai-gateway", "grok-cli", "zed", "codebuddy-cn", "codebuddy-intl", "kiro", "freebuff", "glm",
		"glm-cn", "minimax", "minimax-cn", "kimi", "gemini-cli", "antigravity", "opencode-zen", "opencode-go",
		"github", "qoder"} {
		if !hasUsage(p) {
			t.Errorf("%s deveria estar no registro de quota", p)
		}
	}
	for _, p := range []string{"openai", "nvidia", "openrouter", "tokenharbor", "never-seen"} {
		if hasUsage(p) {
			t.Errorf("%s não deveria ter quota", p)
		}
	}
	// Sem executor → mensagem padrão, 200 (o tracker mostra como texto).
	u := &UsageContracts{}
	w := httptest.NewRecorder()
	u.providerUsage(w, httptest.NewRequest("GET", "/api/usage/x", nil), map[string]any{"provider": "never-seen", "authType": "apikey"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Usage API not implemented for never-seen") {
		t.Fatalf("sem executor: %d %s", w.Code, w.Body.String())
	}
}

// trackerEligible deriva do registro: API key só entra se o provider tem
// quota; oauth/acp entram sempre. Um provider novo que registrar uma função
// passa a ser elegível sem mudar nenhuma lista.
func TestTrackerEligibleFollowsRegistry(t *testing.T) {
	if trackerEligible(map[string]any{"provider": "openai", "authType": "apikey"}) {
		t.Fatal("openai não tem quota: conexão API key não entra no tracker")
	}
	if !trackerEligible(map[string]any{"provider": "deepseek", "authType": "apikey"}) {
		t.Fatal("deepseek tem quota: conexão API key entra")
	}
	// Registra um provider novo e confirma que ele passa a ser elegível.
	registerUsage("test-new-quota", func(_ *UsageContracts, _ *http.Request, _ string, _ map[string]any) map[string]any {
		return map[string]any{"message": "ok"}
	})
	defer delete(usageRegistry, "test-new-quota")
	if !hasUsage("test-new-quota") || !trackerEligible(map[string]any{"provider": "test-new-quota", "authType": "apikey"}) {
		t.Fatal("provider recém-registrado deveria ser elegível")
	}
	// usageProviders é o que o frontend consome; inclui o novo.
	found := false
	for _, p := range usageProviders() {
		if p == "test-new-quota" {
			found = true
		}
	}
	if !found {
		t.Fatal("usageProviders não inclui o provider registrado")
	}
}

// providerUsage despacha pelo registro com a conexão certa (caminho do ACP).
func TestProviderUsageDispatchesThroughRegistry(t *testing.T) {
	_, _ = acpHarness(t, "ok")
	u := &UsageContracts{}
	w := httptest.NewRecorder()
	u.providerUsage(w, httptest.NewRequest("GET", "/api/usage/x", nil), map[string]any{"provider": "antigravity-acp", "authType": "oauth"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"gemini_weekly"`) {
		t.Fatalf("acp via registro: %d %s", w.Code, w.Body.String())
	}
}
