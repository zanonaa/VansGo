package handlers

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestACPResponsesToolCallConverted(t *testing.T) {
	t.Setenv("FAKE_ACP_TOOLS", "1")
	send, _ := acpHarness(t, "ok")
	body := `{"model":"agp/gemini-helium-low","stream":false,"input":"procure x","tools":[{"type":"function","name":"lookup","parameters":{"type":"object","properties":{"q":{"type":"string"}}}}]}`
	w, request := acpRequest(body)
	request.URL.Path = "/api/v1/responses"
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai-responses", false)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	output, _ := response["output"].([]any)
	found := false
	for _, raw := range output {
		item, _ := raw.(map[string]any)
		if item["type"] == "function_call" && item["name"] == "lookup" {
			found = true
		}
	}
	if !found || response["object"] != "response" {
		t.Fatalf("Responses tool call inválido: %s", w.Body.String())
	}
}

func TestACPResponsesSourceConverted(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	body := `{"model":"agp/gemini-helium-low","stream":false,"input":"Diga olá"}`
	w, request := acpRequest(body)
	request.URL.Path = "/api/v1/responses"
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai-responses", false)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	output, _ := response["output"].([]any)
	if response["object"] != "response" || len(output) == 0 {
		t.Fatalf("Responses output inválido: %s", w.Body.String())
	}
	message, _ := output[0].(map[string]any)
	content, _ := message["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("Responses content vazio: %s", w.Body.String())
	}
	block, _ := content[0].(map[string]any)
	if !strings.Contains(ttsString(block["text"]), "Olá, mundo!") {
		t.Fatalf("Responses content inválido: %s", w.Body.String())
	}
}

func TestNormalizeACPToolsResponsesShape(t *testing.T) {
	tools := normalizeACPTools([]any{map[string]any{"type": "function", "name": "lookup", "parameters": map[string]any{"type": "object"}}})
	if len(tools) != 1 {
		t.Fatalf("tools: %#v", tools)
	}
	tool := tools[0].(map[string]any)
	function := tool["function"].(map[string]any)
	if function["name"] != "lookup" || function["parameters"] == nil {
		t.Fatalf("tool: %#v", tool)
	}
}
