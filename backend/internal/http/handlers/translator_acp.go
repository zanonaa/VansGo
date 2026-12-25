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
	"regexp"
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
	// O intermediate Responses carrega tools no shape plano da API Responses
	// ({"type":"function","name":...}); o protocolo do ACP fala OpenAI aninhado
	// ({"type":"function","function":{...}}). Normaliza aqui — só no executor
	// ACP, sem tocar no intermediate compartilhado pelos outros providers.
	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		body["tools"] = normalizeACPTools(tools)
	}

	// Pool de sessões: a âncora do thread é o hash da primeira mensagem
	// user, estável conforme o histórico cresce. Com sessão viva, o turno
	// envia só o delta (a partir de knownLen) e reaproveita processo +
	// sessão — sem truncamento e sem o boot do agy a cada request.
	key := acpPoolKey(body)
	messages, _ := body["messages"].([]any)
	knownLen := 1

	var process *acpProcess
	var session *acpSessionInfo
	if pooled, sessionID, pooledLen, ok := acpPoolTake(key, messages); ok {
		process = pooled
		session = &acpSessionInfo{SessionID: sessionID, CurrentModel: process.pooledCurrentModel()}
		knownLen = pooledLen
	} else {
		var err error
		// O processo agy precisa sobreviver ao request: ele vive no pool pra
		// o próximo turno do mesmo thread. Sem WithoutCancel, o cancelamento
		// do request HTTP mataria o agy (exec.CommandContext) e todo take do
		// pool viraria miss. O shutdown fecha tudo via acpPoolDrain.
		process, err = startACP(context.WithoutCancel(r.Context()))
		if err != nil {
			fail(502, "Antigravity ACP: "+err.Error())
			return
		}
		workspace, err := acpWorkspace()
		if err != nil {
			process.Close()
			fail(500, err.Error())
			return
		}
		session, err = process.newSession(r.Context(), workspace)
		if err != nil {
			process.Close()
			fail(acpStatusFor(err), "Antigravity ACP: "+err.Error())
			return
		}
	}
	// Em caso de falha no meio do turno, a sessão não volta pro pool
	// (histórico do agy pode ter mudado); caller de sucesso chama acpPoolPut.
	dropOnExit := true
	defer func() {
		if dropOnExit {
			acpPoolDrop(key)
			process.closeSession(context.WithoutCancel(r.Context()), session.SessionID)
			process.Close()
		}
	}()

	// Modelos "auto/<família>" (auto/sonnet, auto/neon…) são resolvidos contra
	// o catálogo real da conta: o melhor nível disponível na ordem
	// high → medium → low (xhigh só se for o único da família). Assim o
	// cliente pede a família e o gateway acompanha o que a conta tem — sem
	// 400 quando um nível não existe no plano.
	// Sessão nova traz o catálogo no session/new; sessão em pool usa o
	// cacheado no processo (mesmo agy, mesmo conta).
	ids := session.ModelIDs
	if len(ids) == 0 {
		ids = process.pooledCatalog()
	}
	if strings.HasPrefix(model, "auto/") {
		resolved, ok := acpResolveAuto(ids, strings.TrimPrefix(model, "auto/"))
		if !ok {
			fail(400, fmt.Sprintf("ACP: no model of family %q is available on this Antigravity account", strings.TrimPrefix(model, "auto/")))
			return
		}
		model = resolved
	}
	if len(ids) > 0 && !containsString(ids, model) {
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
	// Em modo tools o texto do agente pode terminar num fence ```tool_call```
	// que só fecha no fim do turno; segurar a cauda a partir da última crase
	// impede vazar JSON cru pro stream. Sem tools, tudo flui sem espera.
	toolsMode := false
	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		toolsMode = true
	}
	var streamGuard string
	callbacks := &acpTurnCallbacks{OnChunk: func(text string) {
		if !toolsMode || !stream {
			emit(map[string]any{"content": text}, nil)
			return
		}
		streamGuard += text
		// Fence aberto (```): segura da abertura em diante até o fim do
		// turno — o bloco pode ser um tool_call e o fechamento pode chegar
		// só no último chunk (segurar da "última crase" vazava o corpo).
		// Sem fence no buffer, tudo flui na hora.
		if idx := strings.Index(streamGuard, "```"); idx >= 0 {
			if idx > 0 {
				emit(map[string]any{"content": streamGuard[:idx]}, nil)
				streamGuard = streamGuard[idx:]
			}
			return
		}
		emit(map[string]any{"content": streamGuard}, nil)
		streamGuard = ""
	}}

	turnCtx, cancelTurn := context.WithTimeout(r.Context(), acpTurnTimeout())
	defer cancelTurn()

	// Delta do turno: com sessão em pool, knownLen é o índice da primeira
	// mensagem que o agy ainda não viu. O system é reenviado junto (barato e
	// mantém a instrução ativa em qualquer poda do agy); a resposta do
	// assistant que o cliente anexou fica em knownLen-1 e NÃO é reenviada —
	// o agy conhece a própria resposta (ela vive na sessão). Janela vazia
	// (request de continuação) ou sessão nova recebem o corpo completo.
	var window []any
	if knownLen > 1 {
		for _, item := range messages {
			message, _ := item.(map[string]any)
			if role := ttsString(message["role"]); role == "system" || role == "developer" {
				window = append(window, item)
			}
		}
		start := knownLen
		if start > len(messages) {
			start = len(messages)
		}
		window = append(window, messages[start:]...)
	}
	prompt := acpPromptText(body)
	if len(window) > 0 {
		if delta := acpPromptText(map[string]any{"messages": window}); strings.TrimSpace(delta) != "" {
			prompt = delta
		}
	}

	// function calling: com tools definidas, o agente é instruído a emitir
	// um bloco ```tool_call``` JSON em vez de agir por conta própria; o
	// gateway traduz o bloco em tool_calls OpenAI (one-way).
	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		prompt = acpToolProtocolHeader(tools) + prompt
	}

	if strings.TrimSpace(prompt) == "" {
		fail(400, "ACP: no prompt content")
		return
	}

	result, raw, err := process.prompt(turnCtx, session.SessionID, prompt, callbacks)
	if err != nil {
		if stream && conversion != nil {
			// Sem headers emitidos ainda: ainda dá pra responder erro JSON.
			conversion = nil
		}
		fail(acpStatusFor(err), "Antigravity ACP: "+err.Error())
		return
	}
	// Tradução one-way: o agente pediu ferramenta → devolve tool_calls pro
	// cliente executar; o resultado volta como mensagem tool no request
	// seguinte (loop padrão de agentes). O texto limpo substitui o bruto
	// (o bloco não é conteúdo). Em stream+tools o streamGuard segura o texto
	// a partir da abertura de um fence — o tool call pode fechar só no fim
	// do turno — então ele volta pro texto ANTES do split pra ser detectado.
	text, _, _, denied := result.snapshot()
	if denied > 0 {
		slog.Warn("antigravity ACP: permissões negadas no turn", "count", denied, "model", model)
	}
	// O que já foi streamado de conteúdo (tudo menos o guard retido).
	streamed := text
	if toolsMode && stream && streamGuard != "" {
		// Turno acabou: o retido volta pro texto pra o split decidir se é
		// tool call ou conteúdo normal (ex.: bloco de código de exemplo).
		text += streamGuard
		streamGuard = ""
	}
	clean, toolChoices := acpToolCallSplit(text)
	if len(toolChoices) > 0 {
		// A sessão sobrevive ao tool call: o agy já viu len(messages)
		// mensagens; knownLen = len+1 aponta pra call assistant que o cliente
		// vai anexar — o request seguinte (com o tool result no fim) passa no
		// hash do prefixo e o delta começa exatamente no result.
		acpPoolPut(key, process, session.SessionID, messages)
		dropOnExit = false
		// O agy ainda está no turno; cancela pra ele parar de gerar.
		process.cancelTurn(session.SessionID)
		clean = ""
	}
	var promptResult struct {
		StopReason string         `json:"stopReason"`
		Usage      map[string]any `json:"usage"`
	}
	_ = json.Unmarshal(raw, &promptResult)
	usage := acpUsage(promptResult.Usage)
	if u, ok := r.Context().Value(usageContextKey{}).(*requestUsage); ok && u != nil {
		u.contentChars += len([]rune(clean))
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

	if len(toolChoices) > 0 {
		// Caminho único: chunks openai via emit — direto no w (openai) ou no
		// sink da conversão (claude/responses já traduzem deltas tool_calls).
		finish := "tool_calls"
		if stream {
			for _, call := range toolChoices {
				emit(map[string]any{"tool_calls": []any{call}}, nil)
			}
			emit(map[string]any{}, finish)
			write("data: [DONE]\n\n")
			if conversion != nil {
				conversion.finish()
			}
			return
		}
		completion := map[string]any{
			"id":      id,
			"object":  "chat.completion",
			"created": time.Now().Unix(),
			"model":   model,
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": nil, "tool_calls": toolChoices}, "finish_reason": finish}},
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
		return
	}

	if stream {
		// Em modo tools, o guard retido que NÃO virou tool call é conteúdo:
		// entrega agora (o callback só segura quando vê fence aberto).
		if toolsMode && streamed != "" {
			if rest := strings.TrimPrefix(clean, streamed); rest != "" {
				emit(map[string]any{"content": rest}, nil)
			}
		}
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
	message := map[string]any{"role": "assistant", "content": clean}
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
	// Turno completo: sessão volta pro pool pro próximo delta. O agy já viu
	// len(messages); knownLen = len+1 aponta pra resposta do assistant que o
	// cliente vai acrescentar. No caminho de tool call o handler retorna
	// antes daqui: o turno foi cancelado e o dropOnExit descarta a sessão
	// (o hash do prefixo divergiria — o thread segue noutra sessão).
	acpPoolPut(key, process, session.SessionID, messages)
	dropOnExit = false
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

// acpToolProtocolHeader instrui o agente a agir como decisor de tool call: em
// vez de executar nada (o gateway nega toda permissão), ele responde o turno
// com blocos ```tool_call``` contendo um JSON {"name","arguments"} por
// chamada. O gateway traduz os blocos em tool_calls OpenAI (one-way) e o
// cliente executa; o resultado volta como mensagem user no request seguinte.
func acpToolProtocolHeader(tools []any) string {
	encoded, err := json.Marshal(tools)
	if err != nil || len(tools) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("[Tool protocol]\n")
	builder.WriteString("You are the decision engine behind a function-calling client. You cannot execute anything: every tool run is denied.\n")
	builder.WriteString("To call a tool, end your turn with one fenced block per call, exactly:\n")
	builder.WriteString("```tool_call\n{\"name\": \"<tool name>\", \"arguments\": {<json arguments>}}\n```\n")
	builder.WriteString("Rules: use only the tools listed below; arguments must be valid JSON matching the parameters schema; make all independent calls in the same turn; if no tool fits, answer in plain text.\n")
	builder.WriteString("Available tools (OpenAI format):\n")
	builder.WriteString(string(encoded))
	builder.WriteString("\n\n")
	return builder.String()
}

// acpToolCallSplit separa o texto do agente em (texto limpo, tool calls):
// blocos de código ```tool_call``` com um JSON {"name","arguments"} cada
// (arguments também aceita string JSON). Os blocos casados são removidos do
// texto de retorno; blocos que não parseiam ficam (texto comum do agente).
// As calls viram tool_calls OpenAI (slice de any, contrato do conversor de
// resposta) com id "call_acp-…".
func acpToolCallSplit(text string) (string, []any) {
	matches := acpToolCallBlockRe.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text, nil
	}
	var calls []any
	var cuts [][]int
	seen := 0
	for _, m := range matches {
		payload := strings.TrimSpace(text[m[2]:m[3]])
		if payload == "" {
			continue
		}
		var parsed struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal([]byte(payload), &parsed) != nil || parsed.Name == "" {
			continue
		}
		seen++
		calls = append(calls, map[string]any{
			"id":   fmt.Sprintf("call_acp-%d-%d", time.Now().UnixNano(), seen),
			"type": "function",
			"function": map[string]any{
				"name":      parsed.Name,
				"arguments": acpToolArguments(string(parsed.Arguments)),
			},
		})
		cuts = append(cuts, []int{m[0], m[1]})
	}
	for i := len(cuts) - 1; i >= 0; i-- {
		text = text[:cuts[i][0]] + text[cuts[i][1]:]
	}
	return strings.TrimSpace(text), calls
}

// acpToolArguments normaliza os argumentos do bloco pra string JSON: objeto
// vira JSON compacto, texto livre vira string JSON, vazio vira "{}".
func acpToolArguments(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "{}"
	}
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		encoded, err := json.Marshal(raw)
		if err != nil {
			return "{}"
		}
		return string(encoded)
	}
	if encoded, err := json.Marshal(value); err == nil {
		return string(encoded)
	}
	return raw
}

// acpToolCallBlockRe casa blocos ```tool_call\n{...}``` (fence de 3+ crases,
// tolera info string extra e JSON com chaves aninhadas).
var acpToolCallBlockRe = regexp.MustCompile("(?s)`{3,}\\s*tool_call[^`\\n]*\\n(.*?)`{3,}")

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
