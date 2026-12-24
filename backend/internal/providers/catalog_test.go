package providers

import "testing"

func TestCatalog(t *testing.T) {
	entries := Catalog()
	// 165 = catálogo original (164) + antigravity-acp (ACP oficial do agy).
	if len(entries) != 165 {
		t.Fatalf("snapshot count: %d", len(entries))
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if seen[entry.ID] || entry.ID == "" {
			t.Fatalf("duplicate/empty ID: %s", entry.ID)
		}
		seen[entry.ID] = true
		if entry.DisplayName != entry.ID {
			t.Fatalf("source response mismatch: %s", entry.ID)
		}
		if entry.Aliases == nil || entry.ServiceKinds == nil || entry.AuthModes == nil {
			t.Fatalf("null array: %s", entry.ID)
		}
	}
	for _, id := range []string{"openai", "codex", "ollama-local", "anthropic"} {
		if !seen[id] {
			t.Fatalf("missing %s", id)
		}
	}
	entries[0].ID = "changed"
	if Catalog()[0].ID == "changed" {
		t.Fatal("snapshot mutated")
	}
}
func TestNormalize(t *testing.T) {
	for input, want := range map[string]string{" OpenAI ": "openai", "Ollama Local": "ollama-local", " unknown-id ": "unknown-id", "Codex": "codex"} {
		if got := NormalizeID(input); got != want {
			t.Fatalf("%q: %s want %s", input, got, want)
		}
	}
	for _, entry := range Catalog() {
		for _, alias := range entry.Aliases {
			if AliasMap()[alias] == "" {
				t.Fatalf("alias missing: %s", alias)
			}
		}
	}
}

// Categoria = authType: category é derivado de authModes e as decisões de auth
// leem AuthModes. Codex/claude são OAuth puro (não aceitam API key); glm/kimi
// são dual (aceitam ambos); antigravity-acp é ACP; no-auth não aceita nada.
func TestCategoryDerivesFromAuthModes(t *testing.T) {
	byID := map[string]Entry{}
	for _, e := range Catalog() {
		byID[e.ID] = e
	}
	for id, e := range byID {
		modes := map[string]bool{}
		for _, m := range e.AuthModes {
			modes[m] = true
		}
		var derived string
		switch {
		case len(modes) == 1 && modes["acp"]:
			derived = "acp"
		case len(modes) == 1 && modes["none"]:
			derived = "noauth"
		case len(modes) == 1 && modes["oauth"]:
			derived = "oauth"
		default:
			derived = "apikey"
		}
		if e.Category != derived {
			t.Errorf("%s: category %q != derivado %q (authModes %v)", id, e.Category, derived, e.AuthModes)
		}
		if e.AcceptsAPIKey() != modes["apikey"] {
			t.Errorf("%s: AcceptsAPIKey=%v mas authModes=%v", id, e.AcceptsAPIKey(), e.AuthModes)
		}
		if e.AcceptsOAuth() != (modes["oauth"] || modes["acp"]) {
			t.Errorf("%s: AcceptsOAuth=%v mas authModes=%v", id, e.AcceptsOAuth(), e.AuthModes)
		}
	}
	for _, id := range []string{"codex", "claude", "grok-cli"} {
		if byID[id].AcceptsAPIKey() || !byID[id].AcceptsOAuth() {
			t.Errorf("%s deveria ser OAuth puro: %+v", id, byID[id].AuthModes)
		}
	}
	for _, id := range []string{"glm", "kimi", "xai"} {
		if !byID[id].AcceptsAPIKey() || !byID[id].AcceptsOAuth() {
			t.Errorf("%s deveria ser dual: %+v", id, byID[id].AuthModes)
		}
	}
	if byID["antigravity-acp"].Category != "acp" || !byID["antigravity-acp"].AcceptsOAuth() || byID["antigravity-acp"].AcceptsAPIKey() {
		t.Errorf("antigravity-acp: %+v", byID["antigravity-acp"].AuthModes)
	}
	for _, id := range []string{"opencode", "edge-tts", "searxng"} {
		if byID[id].AcceptsAPIKey() || byID[id].AcceptsOAuth() {
			t.Errorf("%s (no-auth) não deveria aceitar nada: %+v", id, byID[id].AuthModes)
		}
	}
}
