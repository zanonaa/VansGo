package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zanonaa/VansGo/backend/internal/database"
)

// acpHarness prepara o ambiente: binário fake (AGY_BIN → script shell que
// roda o fake_agy.py), DATA_DIR temporário e um DB com conexão ativa do
// provider antigravity-acp. Devolve o TranslatorSend e o path do log do fake.
func acpHarness(t *testing.T, mode string) (*TranslatorSend, string) {
	t.Helper()
	dir := t.TempDir()
	logFile := filepath.Join(dir, "acp.log")
	script := filepath.Join(dir, "agy")
	source, err := filepath.Abs(filepath.Join("testdata", "fake_agy.py"))
	if err != nil {
		t.Fatal(err)
	}
	// O AGY_BIN é executado com "acp" como argumento: um wrapper shell que
	// ignora o arg e roda o fake com as envs do modo.
	wrapper := "#!/bin/sh\nexec python3 \"" + source + "\" \"$@\"\n"
	if err := os.WriteFile(script, []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGY_BIN", script)
	t.Setenv("FAKE_ACP_MODE", mode)
	t.Setenv("FAKE_ACP_LOG", logFile)
	t.Setenv("DATA_DIR", dir)
	agpModelsCache = nil
	acpPoolDrain()
	t.Cleanup(acpPoolDrain)

	db, err := database.Open(context.Background(), t.TempDir(), "NORMAL")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// Mesmo schema mínimo do gatewayModelsFixture (o database.Open de teste não
	// cria as tabelas de conexão).
	if _, err = db.Exec(`CREATE TABLE settings(id INTEGER PRIMARY KEY,data TEXT); INSERT INTO settings VALUES(1,'{"requireApiKey":true}'); CREATE TABLE providerConnections(id TEXT PRIMARY KEY,provider TEXT,authType TEXT,name TEXT,email TEXT,priority REAL,isActive INTEGER,data TEXT,createdAt TEXT,updatedAt TEXT); CREATE TABLE combos(id TEXT PRIMARY KEY,name TEXT,kind TEXT,models TEXT,context_length REAL,createdAt TEXT,updatedAt TEXT); CREATE TABLE kv(scope TEXT,key TEXT,value TEXT, PRIMARY KEY(scope,key));`); err != nil {
		t.Fatal(err)
	}
	if _, err = (database.Connections{DB: db}).Create(context.Background(), map[string]any{
		"provider": "antigravity-acp", "authType": "oauth", "name": "Antigravity CLI", "testStatus": "active",
	}); err != nil {
		t.Fatal(err)
	}
	return &TranslatorSend{Connections: database.Connections{DB: db}}, logFile
}

func acpReadLog(t *testing.T, path string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var entries []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) == nil {
			entries = append(entries, entry)
		}
	}
	return entries
}

func acpRequest(body string) (*httptest.ResponseRecorder, *http.Request) {
	request := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	return httptest.NewRecorder(), request
}

// Um request JSON (stream:false) vira um turn ACP completo e volta como
// chat.completion com o texto dos chunks e o usage real do agy.
func TestACPNonStreamTurn(t *testing.T) {
	send, logPath := acpHarness(t, "ok")
	body := `{"model":"agp/gemini-helium-low","messages":[{"role":"system","content":"Seja breve."},{"role":"user","content":"Diga olá"}],"stream":false}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai", false)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var completion struct {
		Object  string `json:"object"`
		Choices []struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     float64 `json:"prompt_tokens"`
			CompletionTokens float64 `json:"completion_tokens"`
			ReasoningTokens  float64 `json:"reasoning_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &completion); err != nil {
		t.Fatal(err)
	}
	if completion.Object != "chat.completion" || len(completion.Choices) != 1 {
		t.Fatalf("completion: %s", w.Body.String())
	}
	if completion.Choices[0].Message.Content != "Olá, mundo!" || completion.Choices[0].FinishReason != "stop" {
		t.Fatalf("content/finish: %s", w.Body.String())
	}
	// Usage do ACP (inputTokens 11509 / outputTokens 26 / thoughtTokens 24).
	if completion.Usage.PromptTokens != 11509 || completion.Usage.CompletionTokens != 26 || completion.Usage.ReasoningTokens != 24 {
		t.Fatalf("usage: %+v", completion.Usage)
	}
	// Sequência de protocolo e o prompt montado a partir das roles.
	var methods []string
	var promptText string
	for _, entry := range acpReadLog(t, logPath) {
		if method := ttsString(entry["method"]); method != "" {
			methods = append(methods, method)
		}
		if ttsString(entry["method"]) == "session/prompt" {
			params, _ := entry["params"].(map[string]any)
			promptBlocks, _ := params["prompt"].([]any)
			if len(promptBlocks) == 1 {
				block, _ := promptBlocks[0].(map[string]any)
				promptText = ttsString(block["text"])
			}
		}
	}
	want := []string{"initialize", "session/new", "session/prompt"}
	if strings.Join(methods, ",") != strings.Join(want, ",") {
		t.Fatalf("protocolo: %v", methods)
	}
	if !strings.Contains(promptText, "[System instructions]\nSeja breve.") || !strings.Contains(promptText, "## User:\nDiga olá") {
		t.Fatalf("prompt: %q", promptText)
	}
}

// Quando o modelo pedido difere do atual da sessão, o executor chama
// session/set_model antes do prompt.
func TestACPSetModelWhenDifferent(t *testing.T) {
	send, logPath := acpHarness(t, "ok")
	body := `{"model":"agp/claude-sonnet-5-5-high","messages":[{"role":"user","content":"oi"}]}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "claude-sonnet-5-5-high", acpBody(t, body), "openai", false)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	for _, entry := range acpReadLog(t, logPath) {
		if ttsString(entry["method"]) == "session/set_model" {
			params, _ := entry["params"].(map[string]any)
			if params["modelId"] != "claude-sonnet-5-5-high" || params["sessionId"] != "fake-session-1" {
				t.Fatalf("set_model params: %#v", params)
			}
			return
		}
	}
	t.Fatal("session/set_model não foi chamado")
}

// Com stream:true os chunks saem como chat.completion.chunk e terminam com
// [DONE]; o texto completo é a concatenação dos deltas.
func TestACPStreamTurn(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	body := `{"model":"agp/gemini-helium-low","messages":[{"role":"user","content":"Diga olá"}],"stream":true}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai", true)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d ct %q", w.Code, w.Header().Get("Content-Type"))
	}
	var text strings.Builder
	chunks := 0
	for _, line := range strings.Split(w.Body.String(), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var chunk struct {
			Object  string `json:"object"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &chunk) != nil {
			t.Fatalf("chunk inválido: %s", line)
		}
		if chunk.Object != "chat.completion.chunk" {
			t.Fatalf("object: %s", line)
		}
		for _, choice := range chunk.Choices {
			text.WriteString(choice.Delta.Content)
		}
		chunks++
	}
	if chunks == 0 || text.String() != "Olá, mundo!" {
		t.Fatalf("chunks=%d text=%q body=%s", chunks, text.String(), w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "data: [DONE]") {
		t.Fatal("sem [DONE]")
	}
}

// -32000 do agy vira 503 com orientação de login, antes de qualquer header
// de stream ser emitido.
func TestACPAuthRequiredMapsTo503(t *testing.T) {
	send, _ := acpHarness(t, "auth")
	body := `{"model":"agp/gemini-helium-low","messages":[{"role":"user","content":"oi"}],"stream":true}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai", true)
	if w.Code != 503 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "-32000") || !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("body/ct: %s / %s", w.Body.String(), w.Header().Get("Content-Type"))
	}
}

// ModelId fora do catálogo do agy vira 400 (-32602 do protocolo).
func TestACPUnknownModelMapsTo400(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	body := `{"model":"agp/unknown-model","messages":[{"role":"user","content":"oi"}]}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "unknown-model", acpBody(t, body), "openai", false)
	if w.Code != 400 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}

// Pedido de permissão durante o turn é sempre negado (reject_once quando o
// agy oferece), e o turn segue até o fim com o texto.
func TestACPPermissionAlwaysDenied(t *testing.T) {
	send, logPath := acpHarness(t, "permission")
	body := `{"model":"agp/gemini-helium-low","messages":[{"role":"user","content":"rode isso"}]}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Olá, mundo!") {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var denied bool
	for _, entry := range acpReadLog(t, logPath) {
		if raw, ok := entry["client_response"].(map[string]any); ok {
			result, _ := raw["result"].(map[string]any)
			outcome, _ := result["outcome"].(map[string]any)
			if outcome["outcome"] == "selected" && outcome["optionId"] == "reject" {
				denied = true
			}
		}
	}
	if !denied {
		t.Fatalf("permissão não foi negada com reject: %v", acpReadLog(t, logPath))
	}
}

// Cliente Claude (source=claude) recebe a resposta convertida no formato
// Anthropic mesmo indo por um caminho não-HTTP.
func TestACPClaudeSourceConverted(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	// Corpo no formato Anthropic /v1/messages.
	body := `{"model":"agp/gemini-helium-low","max_tokens":64,"messages":[{"role":"user","content":"Diga olá"}]}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "claude", false)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"type":"message"`) || !strings.Contains(w.Body.String(), "Olá, mundo!") {
		t.Fatalf("claude body: %s", w.Body.String())
	}
}

// Regressão: no gateway real o requestUsage entra no contexto com tokens
// nil (sem usageTransport, já que o ACP não é HTTP). Gravar usage ali não
// pode panicar (antes: "assignment to entry in nil map").
func TestACPUsageIntoRequestContextWithNilTokens(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	body := `{"model":"agp/gemini-helium-low","messages":[{"role":"user","content":"oi"}]}`
	w, request := acpRequest(body)
	usage := &requestUsage{provider: "antigravity-acp", model: "gemini-helium-low"}
	request = request.WithContext(context.WithValue(request.Context(), usageContextKey{}, usage))
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Olá, mundo!") {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if !usage.succeeded || pxpipeNum(usage.tokens["prompt_tokens"]) != 11509 || pxpipeNum(usage.tokens["completion_tokens"]) != 26 {
		t.Fatalf("usage no contexto: succeeded=%v tokens=%#v", usage.succeeded, usage.tokens)
	}
}

// acpUsage: outputTokens vazio cai em thoughtTokens; cache entra em
// prompt_tokens_details.
func TestACPUsageMapping(t *testing.T) {
	usage := acpUsage(map[string]any{"inputTokens": float64(10), "outputTokens": float64(0), "thoughtTokens": float64(7), "cachedReadTokens": float64(4)})
	if pxpipeNum(usage["completion_tokens"]) != 7 || pxpipeNum(usage["prompt_tokens"]) != 10 || pxpipeNum(usage["total_tokens"]) != 17 {
		t.Fatalf("usage: %#v", usage)
	}
	if acpUsage(nil) != nil {
		t.Fatal("usage nil")
	}
	if acpFinish("cancelled") != "length" || acpFinish("") != nil || acpFinish("refusal") != "content_filter" || acpFinish("end_turn") != "stop" {
		t.Fatal("finish mapping")
	}
}

func acpBody(t *testing.T, raw string) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

// acpResolveAuto: melhor nível disponível na ordem high → medium → low.
func TestACPResolveAutoPicksBestLevel(t *testing.T) {
	available := []string{
		"gemini-4-neon-high", "gemini-4-neon-medium", "gemini-4-neon-low",
		"claude-opus-5-5-medium", "claude-opus-5-5-low",
		"claude-sonnet-5-5-high", "claude-sonnet-5-5-low",
		"gemini-helium-xhigh",
	}
	cases := map[string]string{
		"sonnet":  "claude-sonnet-5-5-high", // tem high
		"opus":    "claude-opus-5-5-medium", // sem high → medium
		"neon":    "gemini-4-neon-high",
		"helium":  "gemini-helium-xhigh", // só xhigh
		"carbon":  "",                    // família ausente
		"unknown": "",
	}
	for family, want := range cases {
		got, ok := acpResolveAuto(available, family)
		if want == "" {
			if ok {
				t.Fatalf("%s: deveria falhar, veio %q", family, got)
			}
			continue
		}
		if !ok || got != want {
			t.Fatalf("%s: veio %q (ok=%v), queria %q", family, got, ok, want)
		}
	}
}

// Pelo executor: agp/auto/claude-… chega como model "auto/sonnet" e a resposta
// sai com o modelId real resolvido (claude-sonnet-5-5-high no catálogo fake).
func TestACPAutoModelResolvesThroughExecutor(t *testing.T) {
	send, logPath := acpHarness(t, "ok")
	body := `{"model":"agp/auto/sonnet","messages":[{"role":"user","content":"oi"}]}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "auto/sonnet", acpBody(t, body), "openai", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"model":"claude-sonnet-5-5-high"`) {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	// set_model foi chamado com o id resolvido, não com "auto/sonnet".
	for _, entry := range acpReadLog(t, logPath) {
		if ttsString(entry["method"]) == "session/set_model" {
			params, _ := entry["params"].(map[string]any)
			if params["modelId"] != "claude-sonnet-5-5-high" {
				t.Fatalf("set_model: %#v", params)
			}
			return
		}
	}
	t.Fatal("set_model não chamado")
}

// Família que a conta não tem → 400 claro.
func TestACPAutoModelFamilyMissing(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	body := `{"model":"agp/auto/carbon","messages":[{"role":"user","content":"oi"}]}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "auto/carbon", acpBody(t, body), "openai", false)
	// Corpo é JSON: as aspas da mensagem vêm escapadas (\"carbon\").
	if w.Code != 400 || !strings.Contains(w.Body.String(), `family \"carbon\"`) {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}

// ContentBlocks do ACP nunca passam do limite configurado e o texto completo
// (inclusive UTF-8) é preservado sem marcador de truncamento.
func TestACPBlocksForSplitsWithoutTruncation(t *testing.T) {
	text := strings.Repeat("á", acpBlockMax/2+10)
	blocks := acpBlocksFor(text)
	if len(blocks) < 2 {
		t.Fatalf("esperava múltiplos blocos, veio %d", len(blocks))
	}
	var joined strings.Builder
	for _, block := range blocks {
		entry, _ := block.(map[string]any)
		part := ttsString(entry["text"])
		if len([]byte(part)) > acpBlockMax {
			t.Fatalf("bloco excede limite: %d", len([]byte(part)))
		}
		joined.WriteString(part)
	}
	if joined.String() != text || strings.Contains(joined.String(), "<truncated") {
		t.Fatalf("texto não preservado: bytes=%d esperado=%d", joined.Len(), len(text))
	}
}

func TestACPToolCallSplit(t *testing.T) {
	input := "Antes\n```tool_call\n{\"name\":\"lookup\",\"arguments\":{\"q\":\"x\"}}\n```\n```tool_call\n{inválido}\n```\nDepois\n```tool_call extra\n{\"name\":\"save\",\"arguments\":\"raw words\"}\n```"
	clean, calls := acpToolCallSplit(input)
	if len(calls) != 2 || !strings.Contains(clean, "Antes") || !strings.Contains(clean, "Depois") || strings.Contains(clean, "lookup") {
		t.Fatalf("clean=%q calls=%#v", clean, calls)
	}
	first := calls[0].(map[string]any)["function"].(map[string]any)
	if first["name"] != "lookup" || first["arguments"] != `{"q":"x"}` {
		t.Fatalf("primeira call: %#v", first)
	}
	second := calls[1].(map[string]any)["function"].(map[string]any)
	if second["name"] != "save" || second["arguments"] != `"raw words"` {
		t.Fatalf("segunda call: %#v", second)
	}
}

func TestACPToolCallTurnCancelsAndReturnsOpenAITools(t *testing.T) {
	send, logPath := acpHarness(t, "ok")
	t.Setenv("FAKE_ACP_TOOLS", "1")
	body := `{"model":"agp/gemini-helium-low","messages":[{"role":"user","content":"procure x"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}],"stream":false}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"finish_reason":"tool_calls"`) || !strings.Contains(w.Body.String(), `"name":"lookup"`) {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "Consulta recebida") || strings.Contains(w.Body.String(), "```tool_call") {
		t.Fatalf("texto/bloco vazou na resposta: %s", w.Body.String())
	}
	// O processo segue vivo no pool e o cancel é fire-and-forget: o thread do
	// fake pode não ter flushado o log quando o handler retorna. Espera curta.
	cancelled := false
	deadline := time.Now().Add(2 * time.Second)
	for !cancelled && time.Now().Before(deadline) {
		for _, entry := range acpReadLog(t, logPath) {
			if ttsString(entry["method"]) == "session/cancel" {
				cancelled = true
				break
			}
		}
		if !cancelled {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !cancelled {
		t.Fatal("session/cancel não foi enviado")
	}
}

// Pool: a sessão sobrevive ao tool call. Turn 1 (com tools) devolve
// tool_calls; turn 2 traz assistant.tool_calls + tool result e DEVE reusar a
// mesma sessão (1 session/new, 2 prompts), com delta só do result.
func TestACPPoolKeepsSessionAcrossToolCall(t *testing.T) {
	send, logPath := acpHarness(t, "ok")
	t.Setenv("FAKE_ACP_TOOLS", "1")
	base := `{"model":"agp/gemini-helium-low","stream":false,"messages":[` +
		`{"role":"system","content":"Seja breve."},{"role":"user","content":"procure x"}],` +
		`"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`
	w, request := acpRequest(base)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, base), "openai", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"finish_reason":"tool_calls"`) {
		t.Fatalf("turn 1: status %d body %s", w.Code, w.Body.String())
	}
	var completion struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					ID string `json:"id"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &completion); err != nil || len(completion.Choices) != 1 || len(completion.Choices[0].Message.ToolCalls) != 1 {
		t.Fatalf("turn 1 sem tool_calls: %s", w.Body.String())
	}
	id := completion.Choices[0].Message.ToolCalls[0].ID
	follow := `{"model":"agp/gemini-helium-low","stream":false,"messages":[` +
		`{"role":"system","content":"Seja breve."},{"role":"user","content":"procure x"},` +
		`{"role":"assistant","content":null,"tool_calls":[{"id":"` + id + `","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}}]},` +
		`{"role":"tool","tool_call_id":"` + id + `","content":"Resultado da busca"}]}`
	w2, request2 := acpRequest(follow)
	send.SendAntigravityACP(w2, request2, "antigravity-acp", "gemini-helium-low", acpBody(t, follow), "openai", false)
	if w2.Code != 200 {
		t.Fatalf("turn 2: status %d body %s", w2.Code, w2.Body.String())
	}
	var sessions, prompts int
	var secondPrompt string
	for _, entry := range acpReadLog(t, logPath) {
		switch ttsString(entry["method"]) {
		case "session/new":
			sessions++
		case "session/prompt":
			prompts++
			params, _ := entry["params"].(map[string]any)
			blocks, _ := params["prompt"].([]any)
			if len(blocks) > 0 {
				block, _ := blocks[0].(map[string]any)
				secondPrompt = ttsString(block["text"])
			}
		}
	}
	if sessions != 1 || prompts != 2 {
		t.Fatalf("sessions=%d prompts=%d (esperava 1: sessão sobrevive ao tool call)", sessions, prompts)
	}
	if strings.Contains(secondPrompt, "procure x") {
		t.Fatalf("2º prompt não é delta: %q", secondPrompt)
	}
	if !strings.Contains(secondPrompt, "Resultado da busca") {
		t.Fatalf("2º prompt sem o tool result: %q", secondPrompt)
	}
}

func TestACPDenySettingsBootstrap(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", dir)
	acpEnsureDenySettings()
	path := filepath.Join(dir, "antigravity-cli", "settings.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	permissions, _ := settings["permissions"].(map[string]any)
	deny, _ := permissions["deny"].([]any)
	if len(deny) != len(acpDenyActions) {
		t.Fatalf("deny=%#v, esperava %d ações", deny, len(acpDenyActions))
	}
}

// Pool: mesmo âncora (primeira mensagem user) → segunda request reusa a
// sessão (sem session/new) e o prompt é só o delta (não repete o histórico).
func TestACPPoolReusesSessionAndSendsDelta(t *testing.T) {
	send, logPath := acpHarness(t, "ok")
	base := `{"model":"agp/gemini-helium-low","stream":false,"messages":[` +
		`{"role":"system","content":"Seja breve."},{"role":"user","content":"Diga olá"}]}`
	w, request := acpRequest(base)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, base), "openai", false)
	if w.Code != 200 {
		t.Fatalf("turn 1: status %d", w.Code)
	}
	follow := `{"model":"agp/gemini-helium-low","stream":false,"messages":[` +
		`{"role":"system","content":"Seja breve."},{"role":"user","content":"Diga olá"},` +
		`{"role":"assistant","content":"Olá, mundo!"},{"role":"user","content":"E tchau?"}]}`
	w2, request2 := acpRequest(follow)
	send.SendAntigravityACP(w2, request2, "antigravity-acp", "gemini-helium-low", acpBody(t, follow), "openai", false)
	if w2.Code != 200 {
		t.Fatalf("turn 2: status %d body %s", w2.Code, w2.Body.String())
	}
	var sessions, prompts int
	var secondPrompt string
	for _, entry := range acpReadLog(t, logPath) {
		switch ttsString(entry["method"]) {
		case "session/new":
			sessions++
		case "session/prompt":
			prompts++
			params, _ := entry["params"].(map[string]any)
			blocks, _ := params["prompt"].([]any)
			if len(blocks) > 0 {
				block, _ := blocks[0].(map[string]any)
				secondPrompt = ttsString(block["text"])
			}
		}
	}
	if sessions != 1 || prompts != 2 {
		t.Fatalf("sessions=%d prompts=%d (esperava 1/2)", sessions, prompts)
	}
	if strings.Contains(secondPrompt, "Diga olá") {
		t.Fatalf("2º prompt não é delta: %q", secondPrompt)
	}
	if !strings.Contains(secondPrompt, "E tchau?") {
		t.Fatalf("2º prompt sem a mensagem nova: %q", secondPrompt)
	}
}

// Histórico divergente sob a mesma âncora → pool vira miss (sessão nova), sem
// reusar contexto de outro thread.
func TestACPPoolPrefixDivergenceStartsFresh(t *testing.T) {
	send, logPath := acpHarness(t, "ok")
	first := `{"model":"agp/gemini-helium-low","stream":false,"messages":[{"role":"user","content":"Diga olá"}]}`
	w, request := acpRequest(first)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, first), "openai", false)
	if w.Code != 200 {
		t.Fatalf("turn 1: status %d", w.Code)
	}
	other := `{"model":"agp/gemini-helium-low","stream":false,"messages":[` +
		`{"role":"system","content":"Persona diferente"},` +
		`{"role":"user","content":"Diga olá"},{"role":"assistant","content":"Outra coisa"},` +
		`{"role":"user","content":"Contexto divergiu"}]}`
	w2, request2 := acpRequest(other)
	send.SendAntigravityACP(w2, request2, "antigravity-acp", "gemini-helium-low", acpBody(t, other), "openai", false)
	if w2.Code != 200 {
		t.Fatalf("turn 2: status %d", w2.Code)
	}
	sessions := 0
	for _, entry := range acpReadLog(t, logPath) {
		if ttsString(entry["method"]) == "session/new" {
			sessions++
		}
	}
	if sessions != 2 {
		t.Fatalf("sessions=%d (esperava 2: divergência vira sessão nova)", sessions)
	}
}

// O processo agy do pool não pode morrer junto com o request que o criou
// (regressão do exec.CommandContext com ctx do request): depois do turn 1,
// o processo precisa continuar vivo pra o take do turn 2 dar hit.
func TestACPPoolProcessSurvivesRequestEnd(t *testing.T) {
	send, logPath := acpHarness(t, "ok")
	body := `{"model":"agp/gemini-helium-low","stream":false,"messages":[{"role":"user","content":"Diga olá"}]}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai", false)
	if w.Code != 200 {
		t.Fatalf("turn 1: status %d", w.Code)
	}
	// O request já terminou (SendAntigravityACP retornou, contexto cancelado).
	// Se o bug voltar, o take devolve miss por isDead() e o 2º turno cria
	// session/new (sessions=2 em vez de 1).
	follow := `{"model":"agp/gemini-helium-low","stream":false,"messages":[` +
		`{"role":"user","content":"Diga olá"},{"role":"assistant","content":"Olá, mundo!"},` +
		`{"role":"user","content":"E tchau?"}]}`
	w2, request2 := acpRequest(follow)
	send.SendAntigravityACP(w2, request2, "antigravity-acp", "gemini-helium-low", acpBody(t, follow), "openai", false)
	if w2.Code != 200 {
		t.Fatalf("turn 2: status %d", w2.Code)
	}
	sessions := 0
	for _, entry := range acpReadLog(t, logPath) {
		if ttsString(entry["method"]) == "session/new" {
			sessions++
		}
	}
	if sessions != 1 {
		t.Fatalf("sessions=%d (processo do pool morreu com o request?)", sessions)
	}
}

// Em stream+tools, fence que NÃO é tool call (bloco de código comum) tem o
// conteúdo retido entregue no fim do turno — não pode sumir do stream.
func TestACPStreamToolsFlushesNonToolFence(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	t.Setenv("FAKE_ACP_FENCE", "1")
	body := `{"model":"agp/gemini-helium-low","stream":true,"messages":[{"role":"user","content":"mostre um exemplo json"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`
	w, request := acpRequest(body)
	send.SendAntigravityACP(w, request, "antigravity-acp", "gemini-helium-low", acpBody(t, body), "openai", true)
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	var text strings.Builder
	finish := ""
	for _, line := range strings.Split(w.Body.String(), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []any  `json:"tool_calls"`
				} `json:"delta"`
				FinishReason any `json:"finish_reason"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &chunk) != nil {
			t.Fatalf("chunk inválido: %s", line)
		}
		for _, choice := range chunk.Choices {
			text.WriteString(choice.Delta.Content)
			if len(choice.Delta.ToolCalls) > 0 {
				t.Fatal("bloco comum virou tool_call")
			}
			if s, ok := choice.FinishReason.(string); ok {
				finish = s
			}
		}
	}
	if !strings.Contains(text.String(), "```json") || !strings.Contains(text.String(), `"exemplo"`) {
		t.Fatalf("conteúdo do fence perdido no stream: %q", text.String())
	}
	if finish != "stop" {
		t.Fatalf("finish=%q", finish)
	}
}
