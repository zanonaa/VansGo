package handlers

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/zanonaa/VansGo/backend/internal/database"
)

// Catálogo dinâmico do antigravity-acp: os modelos vêm do próprio `agy acp`
// (session/new devolve models.availableModels), com o mesmo TTL do listing
// HTTP do antigravity. Sem snapshot embutido: modelo novo que a conta ganhar
// aparece no /v1/models sem deploy. O agy precisa de credencial em cache —
// sem login o session/new falha com -32000 e os models só não aparecem
// nessa passagem (o chat devolve 503 com orientação de login).
const (
	agpModelsTTL     = 5 * time.Minute
	agpModelsTimeout = 45 * time.Second
	agpModelPrefix   = "agp/"
)

var (
	agpModelsMu    sync.Mutex
	agpModelsCache *agpModelsEntry
)

type agpModelsEntry struct {
	at     time.Time
	models []map[string]any
	// named preserva {id, name, current} pra /api/providers/{id}/models.
	named []map[string]any
}

// agpActiveConnection devolve a conexão ativa do provider antigravity-acp.
func agpActiveConnection(r *http.Request, g *Gateway) map[string]any {
	active := true
	connections, err := (database.Connections{DB: g.DB}).List(r.Context(), "antigravity-acp", &active)
	if err != nil {
		return nil
	}
	return comboConnectionFor(r.Context(), "antigravity-acp", connections)
}

// agpAutoModels são os ids "auto/<família>" publicados no catálogo: o gateway
// resolve pro melhor nível disponível na conta (high → medium → low).
var agpAutoModels = []acpModelEntry{
	{ID: "auto/sonnet", Name: "Claude Sonnet (auto)"},
	{ID: "auto/opus", Name: "Claude Opus (auto)"},
	{ID: "auto/neon", Name: "Gemini Neon (auto)"},
	{ID: "auto/hydrogen", Name: "Gemini Hydrogen (auto)"},
	{ID: "auto/carbon", Name: "Gemini Carbon (auto)"},
	{ID: "auto/helium", Name: "Gemini Helium (auto)"},
}

// agpAvailableModels abre um agy acp, lê o catálogo do session/new e fecha.
// O resultado fica em cache por agpModelsTTL; erro nunca derruba o endpoint.
func agpAvailableModels(ctx context.Context) (*agpModelsEntry, error) {
	agpModelsMu.Lock()
	defer agpModelsMu.Unlock()
	if agpModelsCache != nil && time.Since(agpModelsCache.at) < agpModelsTTL {
		return agpModelsCache, nil
	}
	workspace, err := acpWorkspace()
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithTimeout(ctx, agpModelsTimeout)
	defer cancel()
	process, err := startACP(runCtx)
	if err != nil {
		return nil, err
	}
	defer process.Close()
	session, err := process.newSession(runCtx, workspace)
	if err != nil {
		return nil, err
	}
	process.closeSession(runCtx, session.SessionID)
	entry := &agpModelsEntry{at: time.Now()}
	// /v1/models do gateway: catálogo do agy + os ids auto/<família>, que são
	// ROTEAMENTO do gateway (família → melhor nível da conta), não modelos do
	// provedor. Por isso não entram em "named": o "Import models" só oferece
	// o que o agy realmente entregou no session/new.
	for _, model := range agpAutoModels {
		entry.models = append(entry.models, map[string]any{
			"id":       agpModelPrefix + model.ID,
			"object":   "model",
			"owned_by": "agp",
		})
	}
	for _, model := range session.Models {
		id := agpModelPrefix + model.ID
		entry.models = append(entry.models, map[string]any{
			"id":       id,
			"object":   "model",
			"owned_by": "agp",
		})
		entry.named = append(entry.named, map[string]any{
			"id":      model.ID,
			"name":    firstNonEmptyString(model.Name, model.ID),
			"current": model.Current,
		})
	}
	agpModelsCache = entry
	return entry, nil
}

// agpNamedModels devolve o catálogo com nomes (pra /api/providers/{id}/models
// e o "Import models" da dashboard). Erro quando o agy não está logado.
func agpNamedModels(ctx context.Context) ([]map[string]any, error) {
	entry, err := agpAvailableModels(ctx)
	if err != nil {
		return nil, err
	}
	return entry.named, nil
}

// agpUpstreamModel resolve o id público (agp/<modelId>) no modelId do ACP.
// O catálogo do agy já usa ids planos (gemini-helium-low etc.), então o
// sufixo após o prefixo é o próprio modelId.
func agpUpstreamModel(model string) string {
	return trimProviderPrefix(model, "agp")
}

// trimProviderPrefix remove "<prefix>/" do início do id, se presente.
func trimProviderPrefix(model, prefix string) string {
	if len(model) > len(prefix)+1 && model[:len(prefix)+1] == prefix+"/" {
		return model[len(prefix)+1:]
	}
	return model
}

// agpBinaryPresent indica se há um agy executável no PATH (ou AGY_BIN). É
// usado pela dashboard pra sinalizar que o provider pode ser usado neste host.
func agpBinaryPresent() bool {
	bin := agyPath()
	if bin == "agy" {
		_, err := exec.LookPath(bin)
		return err == nil
	}
	_, err := os.Stat(bin)
	return err == nil
}
