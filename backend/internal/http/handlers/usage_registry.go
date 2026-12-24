package handlers

import (
	"net/http"
)

// Registro de quota: cada provider que implementou a função (ou segue um
// padrão de mercado tipo "GET /credits com Bearer") entra aqui UMA vez.
// O tracker pergunta "esse provider tem quota?" ao registro — não a uma
// lista de nomes. Antes havia três lugares que precisavam concordar
// (usageProviderOrder, usageAPIKeyProviders e o switch do providerUsage),
// e um provider novo com quota implementada não aparecia até alguém
// lembrar dos três (caso do antigravity-acp, #62).

// usageFunc é a assinatura única de todas as buscas de quota. Devolve o
// payload do painel; erros vão como {"message": ...} no próprio payload
// (o tracker mostra como texto — nenhuma rota de quota falha com 5xx).
type usageFunc func(u *UsageContracts, r *http.Request, provider string, connection map[string]any) map[string]any

// usageRegistry: provider → função. Preenchido no init abaixo a partir dos
// executores que já existiam (cada um no seu arquivo de origem).
var usageRegistry = map[string]usageFunc{}

// hasUsage responde se o provider tem quota implementada. É a ÚNICA fonte
// para o tracker (backend) e para o frontend (via /api/providers/client).
func hasUsage(provider string) bool {
	_, ok := usageRegistry[provider]
	return ok
}

// usageProviders devolve os providers com quota, em ordem alfabética, para o
// frontend montar o filtro do tracker sem lista própria.
func usageProviders() []string {
	out := make([]string, 0, len(usageRegistry))
	for p := range usageRegistry {
		out = append(out, p)
	}
	// sort.Strings sem import extra no call site
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func registerUsage(provider string, fn usageFunc) {
	if _, dup := usageRegistry[provider]; dup {
		panic("usage: registro duplicado para " + provider)
	}
	usageRegistry[provider] = fn
}

func init() {
	// Executores que já existiam com outra assinatura — adaptadores finos.
	registerUsage("claude", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.claudeUsage(r, ttsString(c["accessToken"]))
	})
	registerUsage("grok-cli", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.grokUsage(r, c)
	})
	registerUsage("zed", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.zedUsage(r, c)
	})
	for _, p := range []string{"codebuddy-cn", "codebuddy-intl"} {
		registerUsage(p, func(u *UsageContracts, r *http.Request, provider string, c map[string]any) map[string]any {
			return u.codeBuddyUsage(r, provider, c)
		})
	}
	registerUsage("kiro", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.kiroUsage(r, ttsString(c["accessToken"]), c)
	})
	registerUsage("freebuff", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.freebuffUsage(r, ttsString(firstNonEmpty(c["accessToken"], c["apiKey"])))
	})
	for _, p := range []string{"glm", "glm-cn"} {
		registerUsage(p, func(u *UsageContracts, r *http.Request, provider string, c map[string]any) map[string]any {
			return u.glmUsage(r, provider, usageToken(c))
		})
	}
	for _, p := range []string{"minimax", "minimax-cn"} {
		registerUsage(p, func(u *UsageContracts, r *http.Request, provider string, c map[string]any) map[string]any {
			return u.miniMaxUsage(r, provider, usageToken(c))
		})
	}
	registerUsage("kimi", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.kimiUsage(r, c)
	})
	registerUsage("gemini-cli", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.geminiUsage(r, ttsString(c["accessToken"]), c)
	})
	registerUsage("antigravity", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.antigravityUsage(r, ttsString(c["accessToken"]), c)
	})
	for _, p := range []string{"opencode-zen", "opencode-go"} {
		registerUsage(p, func(u *UsageContracts, r *http.Request, provider string, c map[string]any) map[string]any {
			return u.openCodeUsage(r, provider, usageToken(c))
		})
	}
	registerUsage("qoder", func(u *UsageContracts, r *http.Request, _ string, c map[string]any) map[string]any {
		return u.qoderUsage(r, ttsString(c["accessToken"]))
	})
	// Os que eram inline no switch, agora nomeados (usage_inline.go).
	registerUsage("codex", codexUsageInline)
	registerUsage("qwen", qwenUsageInline)
	registerUsage("iflow", iflowUsageInline)
	registerUsage("deepseek", deepseekUsageInline)
	registerUsage("antigravity-acp", antigravityACPUsageInline)
	registerUsage("ollama", ollamaUsageInline)
	registerUsage("vercel-ai-gateway", vercelUsageInline)
	registerUsage("github", githubUsageInline)
}

func usageToken(connection map[string]any) string {
	return ttsString(firstNonEmpty(connection["apiKey"], connection["accessToken"]))
}

// providerUsage: uma linha — olha o registro. Provider sem quota implementada
// recebe a mensagem que o tracker já sabe mostrar ("conectado, usage por
// request").
func (u *UsageContracts) providerUsage(w http.ResponseWriter, r *http.Request, connection map[string]any) {
	provider := ttsString(connection["provider"])
	fn, ok := usageRegistry[provider]
	if !ok {
		writeUsage(w, map[string]any{"message": "Usage API not implemented for " + provider})
		return
	}
	// Única saída: todo executor passa pelo formato canônico antes de chegar
	// ao frontend (usage_canonical.go).
	writeUsage(w, fn(u, r, provider, connection))
}
