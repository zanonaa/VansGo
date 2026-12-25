package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/zanonaa/VansGo/backend/internal/providers"
)

type ProviderDiscovery struct {
	Connections usageConnectionStore
	Client      *http.Client
}

// discoveryFunc: listagem de modelos de um provedor cujo protocolo não é
// "GET url com Bearer" (o que é dado em discovery.json). Mesmo padrão do
// registro de quota: o provider registra a função; o handler pergunta.
type discoveryFunc func(d *ProviderDiscovery, r *http.Request, connection map[string]any) ([]any, error)

var discoveryRegistry = map[string]discoveryFunc{}

func init() {
	discoveryRegistry["antigravity"] = func(d *ProviderDiscovery, r *http.Request, connection map[string]any) ([]any, error) {
		// Catálogo 100% dinâmico: o mesmo fetchAvailableModels que alimenta o
		// /v1/models do gateway (POST no host daily; genérico GET não serve).
		entry, err := agAvailableModels(r.Context(), connection, d.Client)
		if err != nil {
			return nil, err
		}
		models := make([]any, 0, len(entry.models))
		for _, item := range entry.models {
			models = append(models, map[string]any{
				"id":   strings.TrimPrefix(ttsString(item["id"]), "ag/"),
				"name": item["name"],
			})
		}
		return models, nil
	}
	discoveryRegistry["antigravity-acp"] = func(_ *ProviderDiscovery, r *http.Request, _ map[string]any) ([]any, error) {
		// Catálogo do próprio agy (session/new), mesmo cache do /v1/models.
		named, err := agpNamedModels(r.Context())
		if err != nil {
			return nil, err
		}
		models := make([]any, 0, len(named))
		for _, item := range named {
			models = append(models, item)
		}
		return models, nil
	}
}

// normalizeModelList garante UM formato pro frontend: cada item é
// {id, name}, com name caindo pro id quando o provedor não envia (nvidia,
// tokenharbor, glm…). Antes o payload cru do provedor seguia direto e o
// picker quebrava em `name.localeCompare` — e cada provider de listagem
// "GET /models com Bearer" precisaava de um case próprio pra isso.
func normalizeModelList(models any) []any {
	list, ok := models.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			if id, ok := item.(string); ok && id != "" {
				out = append(out, map[string]any{"id": id, "name": id})
			}
			continue
		}
		id := firstNonEmpty(entry["id"], entry["slug"], entry["model"], entry["name"])
		if id == nil || ttsString(id) == "" {
			continue
		}
		name := firstNonEmpty(entry["name"], entry["display_name"], entry["displayName"], entry["title"], id)
		out = append(out, map[string]any{"id": ttsString(id), "name": ttsString(name)})
	}
	return out
}

func (d *ProviderDiscovery) Get(w http.ResponseWriter, r *http.Request) {
	fail := func() { nodeReply(w, 500, map[string]any{"error": "Failed to fetch models"}) }
	connection, err := d.Connections.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		fail()
		return
	}
	if connection == nil {
		nodeReply(w, 404, map[string]any{"error": "Connection not found"})
		return
	}
	provider := ttsString(connection["provider"])
	metadata, _ := connection["providerSpecificData"].(map[string]any)

	// 1) Provedor com protocolo próprio registrado (agy, antigravity HTTP).
	if fn, ok := discoveryRegistry[provider]; ok {
		models, err := fn(d, r, connection)
		if err != nil {
			status := http.StatusBadGateway
			if acpAuthRequired(err) {
				status = http.StatusUnauthorized
			}
			nodeReply(w, status, map[string]any{"error": "Failed to fetch models: " + err.Error()})
			return
		}
		nodeReply(w, 200, map[string]any{"provider": provider, "connectionId": connection["id"], "models": normalizeModelList(models)})
		return
	}

	// 2) Padrão de mercado: GET url com token no header (ou ?key=), tudo
	// descrito em discovery.json — sem caso por nome aqui.
	var config *providers.DiscoveryConfig
	headers := map[string]string{"Content-Type": "application/json"}
	target := ""
	public := false
	authHeader, authPrefix := "Authorization", "Bearer "
	if strings.HasPrefix(provider, "openai-compatible-") {
		base := ttsString(metadata["baseUrl"])
		if base == "" {
			nodeReply(w, 400, map[string]any{"error": "No base URL configured for OpenAI compatible provider"})
			return
		}
		target = strings.TrimSuffix(base, "/") + "/models"
	} else if strings.HasPrefix(provider, "anthropic-compatible-") {
		base := ttsString(metadata["baseUrl"])
		if base == "" {
			nodeReply(w, 400, map[string]any{"error": "No base URL configured for Anthropic compatible provider"})
			return
		}
		base = strings.TrimSuffix(strings.TrimSuffix(base, "/"), "/messages")
		target = base + "/models"
		headers["x-api-key"] = ttsString(connection["apiKey"])
		headers["anthropic-version"] = "2023-06-01"
	} else if config = providers.Discovery(provider); config != nil {
		target, public = config.URL, config.Public
		authHeader, authPrefix = config.AuthHeader, config.AuthPrefix
		for key, value := range config.Headers {
			headers[key] = value
		}
		if config.ResourcePath {
			if resource := strings.TrimSpace(ttsString(metadata["resourceUrl"])); resource != "" {
				if strings.HasPrefix(resource, "http://") || strings.HasPrefix(resource, "https://") {
					target = strings.TrimSuffix(resource, "/") + "/models"
				} else {
					target = "https://" + strings.TrimSuffix(resource, "/") + "/v1/models"
				}
			}
		}
	}
	if target == "" {
		nodeReply(w, 400, map[string]any{"error": "Provider " + provider + " does not support models listing"})
		return
	}
	token := ttsString(firstNonEmpty(metadata["copilotToken"], connection["accessToken"], connection["apiKey"]))
	if !public && token == "" {
		nodeReply(w, 401, map[string]any{"error": "No valid token found"})
		return
	}
	if config != nil && config.KeyInQuery {
		target += "?key=" + url.QueryEscape(token)
	} else if token != "" && !public {
		headers[authHeader] = authPrefix + token
	}
	request, err := http.NewRequestWithContext(r.Context(), "GET", target, nil)
	if err != nil {
		fail()
		return
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		fail()
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		nodeReply(w, response.StatusCode, map[string]any{"error": fmt.Sprintf("Failed to fetch models: %d", response.StatusCode)})
		return
	}
	var payload any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		fail()
		return
	}
	models := any([]any{})
	switch data := payload.(type) {
	case []any:
		models = data
	case map[string]any:
		for _, field := range []string{"data", "models", "results"} {
			if value := data[field]; value != nil {
				models = value
				break
			}
		}
	}
	nodeReply(w, 200, map[string]any{"provider": provider, "connectionId": connection["id"], "models": normalizeModelList(models)})
}
