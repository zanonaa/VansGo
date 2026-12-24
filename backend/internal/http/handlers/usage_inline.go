package handlers

import (
	"fmt"
	"net/http"
	"strings"
)

// Executores de quota que viviam inline no antigo switch do providerUsage.
// Corpos copiados sem mudança de comportamento; só a assinatura mudou para a
// do registro (usageFunc). Erros de transporte que antes respondiam 500 agora
// vão como {"error": ...} no payload de 200 — o tracker mostra como texto.

func codexUsageInline(u *UsageContracts, r *http.Request, _ string, connection map[string]any) map[string]any {
	status, data, err := u.resetJSON(r.Context(), "GET", "https://chatgpt.com/backend-api/wham/usage", map[string]string{"Authorization": "Bearer " + ttsString(connection["accessToken"]), "Accept": "application/json"}, nil)
	if err != nil {
		return map[string]any{"error": "Failed to fetch Codex usage: " + err.Error()}
	}
	if status < 200 || status >= 300 {
		return map[string]any{"message": fmt.Sprintf("Codex connected. Usage API temporarily unavailable (%d).", status)}
	}
	return normalizeCodexUsage(data)
}

func qwenUsageInline(_ *UsageContracts, _ *http.Request, _ string, connection map[string]any) map[string]any {
	metadata, _ := connection["providerSpecificData"].(map[string]any)
	message := "Qwen connected. Usage tracked per request."
	if strings.TrimSpace(ttsString(metadata["resourceUrl"])) == "" {
		message = "Qwen connected. No resource URL available."
	}
	return map[string]any{"message": message}
}

func iflowUsageInline(_ *UsageContracts, _ *http.Request, _ string, _ map[string]any) map[string]any {
	return map[string]any{"message": "iFlow connected. Usage tracked per request."}
}

func deepseekUsageInline(u *UsageContracts, r *http.Request, _ string, connection map[string]any) map[string]any {
	token := usageToken(connection)
	if token == "" {
		return map[string]any{"message": "DeepSeek API key not available. Add a key to view usage."}
	}
	status, data, err := u.resetJSON(r.Context(), "GET", "https://api.deepseek.com/user/balance", map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json"}, nil)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	if status == 401 || status == 403 {
		return map[string]any{"plan": "DeepSeek", "message": "DeepSeek authentication failed. Check the API key."}
	}
	if status < 200 || status >= 300 {
		return map[string]any{"plan": "DeepSeek", "message": fmt.Sprintf("DeepSeek balance API error (%d)", status)}
	}
	return normalizeDeepSeekUsage(data)
}

func antigravityACPUsageInline(u *UsageContracts, r *http.Request, _ string, _ map[string]any) map[string]any {
	quotas, plan, err := acpUsageQuota(r.Context())
	if err != nil {
		message := "Antigravity (ACP) error: " + err.Error()
		if acpAuthRequired(err) {
			message = "Antigravity (ACP) is not signed in on this host. Chat will fail until `agy acp --login` is run."
		}
		return map[string]any{"message": message, "quotas": map[string]any{}}
	}
	if plan == "" {
		plan = "Antigravity"
	}
	if len(quotas) == 0 {
		return map[string]any{"plan": plan, "message": "Antigravity (ACP) connected. Quota information unavailable.", "quotas": map[string]any{}}
	}
	return map[string]any{"plan": plan, "quotas": quotas}
}

func ollamaUsageInline(u *UsageContracts, r *http.Request, _ string, connection map[string]any) map[string]any {
	token := usageToken(connection)
	if token == "" {
		return map[string]any{"message": "Ollama Cloud API key not available."}
	}
	status, data, err := u.resetJSON(r.Context(), "GET", "https://ollama.com/api/usage", map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json"}, nil)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	if status == 401 || status == 403 {
		return map[string]any{"message": "Ollama Cloud API key invalid or expired."}
	}
	if status < 200 || status >= 300 {
		return map[string]any{"message": fmt.Sprintf("Ollama Cloud usage API error (%d).", status)}
	}
	profileStatus, profile, profileErr := u.resetJSON(r.Context(), "POST", "https://ollama.com/api/me", map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json", "Content-Length": "0"}, nil)
	if profileErr != nil || profileStatus < 200 || profileStatus >= 300 {
		profile = nil
	}
	return normalizeOllamaUsage(data, profile)
}

func vercelUsageInline(u *UsageContracts, r *http.Request, _ string, connection map[string]any) map[string]any {
	token := usageToken(connection)
	if token == "" {
		return map[string]any{"message": "Vercel AI Gateway API key not available."}
	}
	status, data, err := u.resetJSON(r.Context(), "GET", "https://ai-gateway.vercel.sh/v1/credits", map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json"}, nil)
	if err != nil {
		return map[string]any{"message": "Vercel AI Gateway error: " + err.Error()}
	}
	if status == 401 || status == 403 {
		return map[string]any{"message": "Vercel AI Gateway API key invalid or expired."}
	}
	if status < 200 || status >= 300 {
		return map[string]any{"message": fmt.Sprintf("Vercel AI Gateway credits API error (%d)", status)}
	}
	return normalizeVercelUsage(data)
}

func githubUsageInline(u *UsageContracts, r *http.Request, _ string, connection map[string]any) map[string]any {
	result, _, err := u.githubUsage(r, ttsString(connection["accessToken"]))
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return result
}
