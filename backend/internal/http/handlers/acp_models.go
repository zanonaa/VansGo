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
	for _, id := range session.ModelIDs {
		entry.models = append(entry.models, map[string]any{
			"id":       agpModelPrefix + id,
			"object":   "model",
			"owned_by": "agp",
		})
	}
	agpModelsCache = entry
	return entry, nil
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
