package providers

import (
	_ "embed"
	"encoding/json"
)

//go:embed discovery.json
var discoveryJSON []byte

type DiscoveryConfig struct {
	URL        string `json:"url"`
	Public     bool   `json:"public"`
	AuthHeader string `json:"authHeader"`
	AuthPrefix string `json:"authPrefix"`
	// Headers fixos que o provedor exige na listagem (ex.: Anthropic-Version,
	// a identidade do CLI do codex). Sem isso esses casos viviam num switch.
	Headers map[string]string `json:"headers,omitempty"`
	// KeyInQuery: o provedor aceita a chave como ?key= em vez de header (gemini).
	KeyInQuery bool `json:"keyInQuery,omitempty"`
	// ResourcePath: o provedor monta a URL a partir de um resource da conexão
	// (qwen: metadata.resourceUrl). "models" e "v1/models" são os sufixos.
	ResourcePath bool `json:"resourcePath,omitempty"`
}

func Discovery(id string) *DiscoveryConfig {
	var entries map[string]DiscoveryConfig
	if err := json.Unmarshal(discoveryJSON, &entries); err != nil {
		panic(err)
	}
	config, ok := entries[id]
	if !ok {
		return nil
	}
	return &config
}
