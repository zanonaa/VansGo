package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SendAntigravityACP é o executor do provider antigravity via ACP oficial do
// CLI (`agy acp`), em vez do HTTP direto ao Cloud Code Assist. Cada request
// do gateway vira um turn ACP: sessão nova num diretório vazio, modelo
// selecionado, um prompt, e a resposta volta no formato do cliente (OpenAI,
// Claude ou Responses) com streaming. O refresh do token e a política de uso
// ficam com o cliente oficial do Google — nada de OAuth artesanal no meio.
//
// Diferenças em relação ao executor HTTP (translator_antigravity.go):
//   - O agy é um agente: cada turn carrega o system prompt dele (~11k
//     tokens), então o usage reflete isso. É o custo de usar o caminho oficial.
//   - Ferramentas nunca rodam: todo pedido de permissão é negado. Um request
//     de chat é só texto.
//   - -32000 (sem credencial em cache) vira 503 com orientação de login.
func (t *TranslatorSend) SendAntigravityACP(w http.ResponseWriter, r *http.Request, provider, model string, body map[string]any, source string, stream bool) {
	fail := func(status int, message string) {
		nodeReply(w, status, map[string]any{"success": false, "error": message})
	}
	connections, err := t.Connections.List(r.Context(), provider, nil)
	if err != nil {
		fail(500, err.Error())
		return
	}
	connection := comboConnectionFor(r.Context(), provider, connections)
	if connection == nil {
		fail(400, "No active connection for provider: "+provider)
		return
	}
	usageSelected(r.Context(), connection)

	if source != "openai" {
		body, err = translateSource(body, source)
		if err != nil {
			fail(400, err.Error())
			return
		}
	}
	prompt := acpPromptText(body)
	if strings.TrimSpace(prompt) == "" {
		fail(400, "ACP: no prompt content")
		return
	}

	workspace, err := acpWorkspace()
	if err != nil {
		fail(500, err.Error())
		return
	}
	process, err := startACP(r.Context())
	if err != nil {
		fail(502, "Antigravity ACP: "+err.Error())
		return
	}
	defer process.Close()

	session, err := process.newSession(r.Context(), workspace)
	if err != nil {
		fail(acpStatusFor(err), "Antigravity ACP: "+err.Error())
		return
	}
	defer process.closeSession(context.WithoutCancel(r.Context()), session.SessionID)
	// Modelos "auto/<família>" (auto/sonnet, auto/neon…) são resolvidos contra
	// o catálogo real da conta: o melhor nível disponível na ordem
	// high → medium → low (xhigh só se for o único da família). Assim o
	// cliente pede a família e o gateway acompanha o que a conta tem — sem
	// 400 quando um nível não existe no plano.
	if strings.HasPrefix(model, "auto/") {
		resolved, ok := acpResolveAuto(session.ModelIDs, strings.TrimPrefix(model, "auto/"))
		if !ok {
			fail(400, fmt.Sprintf("ACP: no model of family %q is available on this Antigravity account", strings.TrimPrefix(model, "auto/")))
			return
		}
		model = resolved
	}
	if len(session.ModelIDs) > 0 && !containsString(session.ModelIDs, model) {
		fail(400, fmt.Sprintf("ACP: unknown model %q for Antigravity", model))
		return
	}
	if model != "" && model != session.CurrentModel {
		if err := process.setModel(r.Context(), session.SessionID, model); err != nil {
			fail(acpStatusFor(err), "Antigravity ACP: "+err.Error())
			return
		}
	}

	var sink http.ResponseWriter = w
	var conversion *streamConversion
	if stream {
		if source != "openai" {
			conversion = &streamConversion{destination: w, source: source, target: "openai", model: model, textBlock: -1, thinkingBlock: -1, serverTool: -1}
			sink = conversion
		} else {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
		}
	}
	id := fmt.Sprintf("chatcmpl-acp-%d", time.Now().UnixNano())
	// Em modo stream os chunks vão saindo conforme o agy emite (TTFT real);
	// em JSON o texto é acumulado e devolvido num único chat.completion.
	first := true
	var streamErr error
	write := func(payload string) {
		if streamErr != nil {
			return
		}
		if _, err := io.WriteString(sink, payload); err != nil {
			streamErr = err
		}
	}
	emit := func(delta map[string]any, finish any) {
		if !stream {
			return
		}
		if first {
			delta["role"] = "assistant"
			first = false
		}
		encoded, _ := json.Marshal(ollamaChunk(id, model, delta, finish, nil))
		write("data: " + string(encoded) + "\n\n")
		if conversion == nil {
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}
	}
	callbacks := &acpTurnCallbacks{OnChunk: func(text string) {
		emit(map[string]any{"content": text}, nil)
	}}

	turnCtx, cancelTurn := context.WithTimeout(r.Context(), acpTurnTimeout())
	defer cancelTurn()
	result, raw, err := process.prompt(turnCtx, session.SessionID, prompt, callbacks)
	if err != nil {
		if stream && conversion != nil {
			// Sem headers emitidos ainda: ainda dá pra responder erro JSON.
			conversion = nil
		}
		fail(acpStatusFor(err), "Antigravity ACP: "+err.Error())
		return
	}
	text, _, _, denied := result.snapshot()
	if denied > 0 {
		slog.Warn("antigravity ACP: permissões negadas no turn", "count", denied, "model", model)
	}
	var promptResult struct {
		StopReason string         `json:"stopReason"`
		Usage      map[string]any `json:"usage"`
	}
	_ = json.Unmarshal(raw, &promptResult)
	usage := acpUsage(promptResult.Usage)
	if u, ok := r.Context().Value(usageContextKey{}).(*requestUsage); ok && u != nil {
		u.contentChars += len([]rune(text))
		u.succeeded = true
		// No caminho ACP não há usageTransport/observe (sem HTTP), então
		// tokens pode ainda ser nil aqui; aloca como applyEstimatedUsage faz.
		if len(usage) > 0 && u.tokens == nil {
			u.tokens = map[string]any{}
		}
		for key, value := range usage {
			u.tokens[key] = value
		}
	}

	if stream {
		// Chunk final: finish_reason + usage (sem conteúdo duplicado).
		emit(map[string]any{}, acpFinish(promptResult.StopReason))
		if usage != nil {
			encoded, _ := json.Marshal(ollamaChunk(id, model, map[string]any{}, nil, usage))
			write("data: " + string(encoded) + "\n\n")
		}
		write("data: [DONE]\n\n")
		if conversion != nil {
			conversion.finish()
		}
		return
	}
	message := map[string]any{"role": "assistant", "content": text}
	completion := map[string]any{
		"id":      id,
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": acpFinish(promptResult.StopReason)}},
		"usage":   usage,
	}
	if source != "openai" {
		converted, err := convertChatResponse(completion, "openai", source, model)
		if err != nil {
			fail(502, err.Error())
			return
		}
		completion = converted
	}
	nodeReply(w, 200, completion)
}

// acpTurnTimeout é o teto de um turn ACP. O gateway não tem WriteTimeout
// global (streams de IA são longos), mas um turn de agente pode rodar
// indefinidamente; 10 min cobre respostas longas sem deixar request eterno.
// Overridável via AGY_ACP_TURN_TIMEOUT (duração Go, ex.: 20m).
func acpTurnTimeout() time.Duration {
	if value, err := time.ParseDuration(os.Getenv("AGY_ACP_TURN_TIMEOUT")); err == nil && value > 0 {
		return value
	}
	return 10 * time.Minute
}

// acpAutoPreference é a ordem de nível testada ao resolver "auto/<família>".
// high primeiro (melhor qualidade amplamente disponível), depois medium/low;
// xhigh entra só quando a família não tem nenhum dos anteriores.
var acpAutoPreference = []string{"high", "medium", "low", "xhigh", "xhigh-low"}

// acpResolveAuto devolve o modelId do melhor nível disponível da família.
// Família é o sufixo depois do último "-" antes do nível (ex.:
// claude-sonnet-5-5-high → "sonnet"; gemini-4-neon-low → "neon").
func acpResolveAuto(available []string, family string) (string, bool) {
	family = strings.ToLower(strings.TrimSpace(family))
	for _, level := range acpAutoPreference {
		suffix := "-" + level
		for _, id := range available {
			if !strings.HasSuffix(id, suffix) {
				continue
			}
			base := strings.TrimSuffix(id, suffix)
			if strings.Contains(base, "-"+family) || strings.HasSuffix(base, family) {
				return id, true
			}
		}
	}
	return "", false
}

// acpStatusFor mapeia erros do ACP pra HTTP: -32000 (sem login) é 503 porque
// o gateway está íntegro mas o upstream não está autenticado; -32602 (modelId
// inválido) é 400; o resto é 502.
func acpStatusFor(err error) int {
	switch {
	case acpAuthRequired(err):
		return http.StatusServiceUnavailable
	case strings.Contains(err.Error(), "-32602"):
		return http.StatusBadRequest
	default:
		return http.StatusBadGateway
	}
}

// acpFinish converte stopReason do ACP em finish_reason OpenAI.
func acpFinish(stopReason string) any {
	switch stopReason {
	case "end_turn":
		return "stop"
	case "cancelled":
		return "length"
	case "max_tokens":
		return "length"
	case "":
		return nil
	case "refusal":
		return "content_filter"
	default:
		return "stop"
	}
}

// acpUsage converte o usage do ACP (inputTokens/outputTokens camelCase) no
// formato OpenAI. thoughtTokens entram em reasoning_tokens e completam o
// completion_tokens quando o agy não os inclui.
func acpUsage(raw map[string]any) map[string]any {
	if raw == nil {
		return nil
	}
	input := pxpipeNum(raw["inputTokens"])
	output := pxpipeNum(raw["outputTokens"])
	thought := pxpipeNum(raw["thoughtTokens"])
	cached := pxpipeNum(raw["cachedReadTokens"])
	if output == 0 && thought > 0 {
		output = thought
	}
	return map[string]any{
		"prompt_tokens":             input,
		"completion_tokens":         output,
		"total_tokens":              input + output,
		"reasoning_tokens":          thought,
		"prompt_tokens_details":     map[string]any{"cached_tokens": cached},
		"completion_tokens_details": map[string]any{"reasoning_tokens": thought},
	}
}

// acpPromptText monta o texto único do turn a partir das mensagens do cliente.
// O ACP aceita um bloco de texto por prompt; as roles viram rótulos para o
// agente saber quem disse o quê (system primeiro, depois a conversa).
func acpPromptText(body map[string]any) string {
	messages, _ := body["messages"].([]any)
	var builder strings.Builder
	for _, item := range messages {
		message, _ := item.(map[string]any)
		role := ttsString(message["role"])
		content := acpContentText(message["content"])
		if strings.TrimSpace(content) == "" {
			continue
		}
		if role == "system" || role == "developer" {
			builder.WriteString("[System instructions]\n")
			builder.WriteString(content)
			builder.WriteString("\n\n")
			continue
		}
		builder.WriteString("## ")
		builder.WriteString(acpRoleLabel(role))
		builder.WriteString(":\n")
		builder.WriteString(content)
		builder.WriteString("\n\n")
	}
	return strings.TrimRight(builder.String(), "\n")
}

func acpRoleLabel(role string) string {
	switch role {
	case "user":
		return "User"
	case "assistant":
		return "Assistant"
	default:
		return strings.Title(role)
	}
}

// acpContentText achata content (string ou partes OpenAI) em texto; imagens
// são ignoradas porque o turn é só texto.
func acpContentText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		var parts []string
		for _, item := range typed {
			part, _ := item.(map[string]any)
			if text := ttsString(part["text"]); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

// acpWorkspace é o diretório vazio onde cada sessão ACP nasce. O agente pode
// ler/escrever no cwd da sessão; um scratch descartável dentro de DATA_DIR
// evita que ele toque em qualquer arquivo do gateway.
func acpWorkspace() (string, error) {
	root := firstNonEmptyString(os.Getenv("DATA_DIR"), os.TempDir())
	dir := filepath.Join(root, "agy-workspace")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}
