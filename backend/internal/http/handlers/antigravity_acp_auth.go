package handlers

import (
	"context"
	"net/http"
	"time"
)

// Login do antigravity-acp: diferente dos outros providers OAuth da dashboard,
// o login não passa pelo browser — é o `agy acp --login` (ou um `agy` interativo)
// feito uma vez no host onde o VansGo roda. O cliente oficial do Google guarda
// a credencial em ~/.gemini/antigravity-cli e faz o refresh sozinho. A função
// da dashboard aqui é só (1) dizer se há credencial válida e (2) registrar a
// conexão pra que o provider apareça como ativo e o /v1/models o liste.

const (
	// Tempo máximo do probe de status (boot do agy + session/new).
	acpStatusTimeout = 60 * time.Second
	// Nome da entrada de conexão: uma por host (o token é do host, não do DB).
	acpConnectionName = "Antigravity CLI"
)

// agpStatus faz o probe: inicia um agy acp e tenta session/new. Esse é o
// único teste fiel de "logado", porque é exatamente o que o chat faz.
func agpStatus(ctx context.Context) (loggedIn bool, models []string, err error) {
	workspace, err := acpWorkspace()
	if err != nil {
		return false, nil, err
	}
	runCtx, cancel := context.WithTimeout(ctx, acpStatusTimeout)
	defer cancel()
	process, err := startACP(runCtx)
	if err != nil {
		return false, nil, err
	}
	defer process.Close()
	session, err := process.newSession(runCtx, workspace)
	if err != nil {
		return false, nil, err
	}
	process.closeSession(runCtx, session.SessionID)
	return true, session.ModelIDs, nil
}

// AntigravityACPStatus responde se o host tem credencial do agy e quais
// modelos a conta enxerga. Não registra nada: é o "verificar" da dashboard.
func (h *OAuthEngine) AntigravityACPStatus(w http.ResponseWriter, r *http.Request) {
	if !agpBinaryPresent() {
		nodeReply(w, 200, map[string]any{"loggedIn": false, "binary": false, "error": "agy binary not found on this host"})
		return
	}
	loggedIn, models, err := agpStatus(r.Context())
	if err != nil || !loggedIn {
		message := "not signed in"
		if err != nil {
			message = err.Error()
		}
		nodeReply(w, 200, map[string]any{"loggedIn": false, "binary": true, "error": message})
		return
	}
	nodeReply(w, 200, map[string]any{"loggedIn": true, "binary": true, "email": agpAccountEmail(), "models": models})
}

// agpRegisterConnection registra (ou atualiza) a conexão do provider neste
// host. É um login por host: se já há uma conexão do antigravity-acp, ela é
// reaproveitada com o e-mail/status atuais — sem duplicata a cada reconnect.
func (h *OAuthEngine) agpRegisterConnection(ctx context.Context) (map[string]any, error) {
	data := map[string]any{
		"provider":   "antigravity-acp",
		"authType":   "oauth",
		"name":       acpConnectionName,
		"email":      agpAccountEmail(),
		"testStatus": "active",
	}
	if h.ListConnections != nil {
		active := true
		existing, err := h.ListConnections(ctx, "antigravity-acp", &active)
		if err == nil {
			for _, connection := range existing {
				if ttsString(connection["authType"]) != "oauth" {
					continue
				}
				if h.UpdateConnection != nil {
					if updated, err := h.UpdateConnection(ctx, ttsString(connection["id"]), map[string]any{
						"email": data["email"], "testStatus": "active", "isActive": true,
					}); err == nil {
						return updated, nil
					}
				}
				return connection, nil
			}
		}
	}
	return h.CreateConnection(ctx, data)
}

// AntigravityACPConnect valida a credencial e registra a conexão oauth do
// provider neste host. Sem credencial → 409 com a orientação de login.
func (h *OAuthEngine) AntigravityACPConnect(w http.ResponseWriter, r *http.Request) {
	if !agpBinaryPresent() {
		nodeReply(w, 400, map[string]string{"error": "agy binary not found on this host"})
		return
	}
	if _, _, err := agpStatus(r.Context()); err != nil {
		nodeReply(w, 409, map[string]string{"error": "Antigravity CLI is not signed in on this host. Run `agy acp --login` (works over SSH) and try again."})
		return
	}
	connection, err := h.agpRegisterConnection(r.Context())
	if err != nil {
		nodeReply(w, 500, map[string]string{"error": "Failed to save connection"})
		return
	}
	agpModelsCache = nil
	nodeReply(w, 200, map[string]any{"success": true, "connection": map[string]any{"id": connection["id"], "provider": connection["provider"], "email": connection["email"], "displayName": connection["displayName"]}})
}
