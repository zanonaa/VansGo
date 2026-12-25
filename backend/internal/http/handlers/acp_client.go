package handlers

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Cliente ACP (Agent Client Protocol) do `agy acp`: JSON-RPC 2.0 sobre stdio,
// uma linha por mensagem. É a sequência que os editores oficiais fazem
// (initialize → session/new → session/set_model → session/prompt →
// session/close), sem nada artesanal no meio: o refresh do token fica com o
// cliente oficial do Google e a política de uso é a dele.
//
// Referência de protocolo: https://antigravity.google/docs/ide/extensions/acp/

const (
	// Timeout de cada etapa. O initialize é barato; o session/new carrega o
	// catálogo e pode demorar mais na primeira chamada (boot do language
	// server embutido no agy).
	acpInitializeTimeout = 30 * time.Second
	acpSessionTimeout    = 60 * time.Second
	acpSetModelTimeout   = 20 * time.Second
	acpCloseTimeout      = 10 * time.Second

	// O agy corta pela cauda qualquer bloco text maior que 64 KiB
	// ("<truncated N bytes>"); o teto dos blocos fica em ~60 KiB pra sobrar
	// folga pro envelope JSON.
	acpBlockMax = 60 * 1024

	// Pool de sessões: tempo de vida e limite de sessões abertas esperando
	// o próximo turno do mesmo histórico.
	acpPoolTTL     = 10 * time.Minute
	acpPoolMaxSize = 8
)

// acpDenyActions é o conjunto de ações de ferramenta que o gateway nega no
// settings.json do agy (doc Permissions, "CLI fine-grained permissions",
// válida também para clientes `agy acp`). `unsandboxed` não entra: a ação só
// existe no build business.
var acpDenyActions = []string{"command(*)", "write_file(*)", "read_url(*)", "execute_url(*)", "download_url(*)", "mcp(*)"}

// acpEnsureDenySettings grava <gemini-dir>/antigravity-cli/settings.json com
// permissions.deny = acpDenyActions. O agy avalia o deny localmente (sem
// emitir session/request_permission) e a precedência oficial é
// Deny > Ask > Allow. Merge conservador: chaves de outras configurações que
// alguém tenha colocado no arquivo são preservadas; a chave "permissions" é
// do gateway. Nunca usamos --dangerously-skip-permissions.
func acpEnsureDenySettings() {
	root := agyGeminiDir()
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return
		}
		root = home + "/.gemini"
	}
	dir := filepath.Join(root, "antigravity-cli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, "settings.json")
	settings := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &settings)
	}
	deny := make([]string, len(acpDenyActions))
	for i, action := range acpDenyActions {
		deny[i] = action
	}
	settings["permissions"] = map[string]any{"deny": deny}
	encoded, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o600); err != nil {
		return
	}
}

// agyPath resolve o binário do agy: env AGY_BIN (testes/override) ou PATH.
func agyPath() string {
	if bin := os.Getenv("AGY_BIN"); bin != "" {
		return bin
	}
	return "agy"
}

// agyGeminiDir é o diretório-pai onde o agy guarda a credencial
// (<dir>/antigravity-cli/antigravity-oauth-token-unified). Resolve pro
// DATA_DIR do VansGo (volume persistido), com AGY_GEMINI_DIR como override
// explícito; vazio = default do agy (~/.gemini), quando não há DATA_DIR.
func agyGeminiDir() string {
	if dir := os.Getenv("AGY_GEMINI_DIR"); dir != "" {
		return dir
	}
	return os.Getenv("DATA_DIR")
}

// agpAccountEmail lê o e-mail da conta do cache do agy (id_token_email), sem
// carregar nem expor o token. Vazio se o arquivo não existir/for inválido.
func agpAccountEmail() string {
	dir := agyGeminiDir()
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return ""
		}
		dir = filepath.Join(home, ".gemini")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "antigravity-cli", "antigravity-oauth-token-unified"))
	if err != nil {
		return ""
	}
	var cache struct {
		Email string `json:"id_token_email"`
	}
	if json.Unmarshal(raw, &cache) != nil {
		return ""
	}
	return cache.Email
}

// acpError é um erro JSON-RPC devolvido pelo agy (ex.: -32000 auth).
type acpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *acpError) Error() string {
	return fmt.Sprintf("ACP error (%d): %s", e.Code, e.Message)
}

// acpAuthRequired reconhece o código que o agy devolve sem credencial em
// cache (doc: "Requests fail with Authentication required" → -32000). O
// gateway mapeia isso pra 503 do lado do cliente, com orientação de login.
func acpAuthRequired(err error) bool {
	var ae *acpError
	return errors.As(err, &ae) && ae.Code == -32000
}

// acpMessage é o envelope JSON-RPC genérico (request, response, notification).
type acpMessage struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *acpError       `json:"error,omitempty"`
}

func (m acpMessage) hasID() bool { return len(m.ID) > 0 && string(m.ID) != "null" }

func (m acpMessage) isResponse() bool { return m.hasID() && m.Method == "" }

// acpProcess é um processo `agy acp` com seu loop de leitura.
type acpProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader

	writeMu  sync.Mutex
	mu       sync.Mutex
	nextID   int
	pending  map[int]chan acpMessage
	sessions map[string]*acpSession

	stderrMu  sync.Mutex
	stderrBuf string
	dead      chan struct{}
	closeOnce sync.Once

	// currentModel e modelCatalog refletem a última sessão criada no
	// processo: sessões em pool reusam o processo, mas não repetem
	// session/new, então o catálogo da conta vem daqui (proteção por mu).
	currentModel string
	modelCatalog []string
}

// acpSession acumula o que chega durante um turn, indexado por sessionId.
type acpSession struct {
	mu        sync.Mutex
	chunks    []string
	usage     map[string]any
	tools     []map[string]any
	toolCalls map[string]map[string]any // toolCallId → último estado (kind/title/rawInput)
	denied    int
	callbacks *acpTurnCallbacks
}

func (s *acpSession) snapshot() (string, map[string]any, []map[string]any, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	usage := s.usage
	tools := append([]map[string]any(nil), s.tools...)
	return strings.Join(s.chunks, ""), usage, tools, s.denied
}

// toolCallsSnapshot devolve os tool calls do turn na ordem em que
// apareceram, com o último estado de cada toolCallId.
func (s *acpSession) toolCallsSnapshot() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]map[string]any, 0, len(s.tools))
	for _, tool := range s.tools {
		id, _ := tool["toolCallId"].(string)
		if len(s.toolCalls) > 0 {
			if latest, ok := s.toolCalls[id]; ok {
				merged := make(map[string]any, len(latest))
				for key, value := range latest {
					merged[key] = value
				}
				out = append(out, merged)
				continue
			}
		}
		out = append(out, tool)
	}
	return out
}

// startACP inicia um `agy acp` e faz o initialize. O processo fica vivo até
// Close ou cancelamento do ctx.
func startACP(ctx context.Context) (*acpProcess, error) {
	// Política de permissões: grava/actualiza o settings.json do agy com o
	// ruleset deny antes do boot — o agy avalia o deny localmente, sem
	// round-trip. O handler denyPermission segue como segunda barreira.
	acpEnsureDenySettings()
	args := []string{"acp", "--disable-telemetry"}
	// O gemini-dir isola a credencial do agy no DATA_DIR (volume persistido
	// do VansGo) em vez do HOME do usuário do container: o su-exec do
	// entrypoint reseta o HOME pro passwd, então ~/.gemini não sobrevive à
	// recriação do container. Dentro do gemini-dir o agy grava em
	// <dir>/antigravity-cli/.
	if dir := agyGeminiDir(); dir != "" {
		args = append(args, "--gemini-dir", dir)
	}
	cmd := exec.CommandContext(ctx, agyPath(), args...)
	// Sem flags de permissão: todo tool call é negado pelo handler de
	// permissão (resposta reject/cancelled), nunca auto-aprovado.
	cmd.Env = os.Environ()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	p := &acpProcess{
		cmd:      cmd,
		stdin:    stdin,
		pending:  make(map[int]chan acpMessage),
		sessions: make(map[string]*acpSession),
		dead:     make(chan struct{}),
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("agy acp: %w", err)
	}
	p.stdout = bufio.NewReaderSize(stdout, 64*1024)
	go p.drainStderr(stderr)
	go p.readLoop()
	initCtx, cancel := context.WithTimeout(ctx, acpInitializeTimeout)
	defer cancel()
	_, err = p.request(initCtx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]any{"name": "vansgo", "version": strings.TrimSpace(appVersion)},
	})
	if err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// drainStderr guarda o fim do stderr (logs do agy) pra diagnóstico.
func (p *acpProcess) drainStderr(reader io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			p.stderrMu.Lock()
			p.stderrBuf = (p.stderrBuf + string(buf[:n]))
			if len(p.stderrBuf) > 4096 {
				p.stderrBuf = p.stderrBuf[len(p.stderrBuf)-4096:]
			}
			p.stderrMu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (p *acpProcess) stderrTail() string {
	p.stderrMu.Lock()
	defer p.stderrMu.Unlock()
	return p.stderrBuf
}

// readLoop distribui respostas aos pending e notificações/requests às sessões.
func (p *acpProcess) readLoop() {
	for {
		line, err := p.stdout.ReadString('\n')
		if len(line) > 0 {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				var msg acpMessage
				if json.Unmarshal([]byte(trimmed), &msg) == nil {
					p.dispatch(msg)
				}
			}
		}
		if err != nil {
			p.failAll(fmt.Errorf("agy acp exited: %w%s", err, p.stderrSuffix()))
			return
		}
	}
}

func (p *acpProcess) stderrSuffix() string {
	if tail := strings.TrimSpace(p.stderrTail()); tail != "" {
		return "\nstderr: " + tail
	}
	return ""
}

// dispatch roteia uma mensagem: resposta (tem id, sem method), notificação
// (session/update) ou request do servidor (session/request_permission).
func (p *acpProcess) dispatch(msg acpMessage) {
	if msg.isResponse() {
		var id int
		if json.Unmarshal(msg.ID, &id) != nil {
			return
		}
		p.mu.Lock()
		ch := p.pending[id]
		delete(p.pending, id)
		p.mu.Unlock()
		if ch == nil {
			return
		}
		ch <- msg
		return
	}
	var params struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
	}
	if len(msg.Params) > 0 {
		_ = json.Unmarshal(msg.Params, &params)
	}
	if msg.Method == "session/update" {
		p.handleUpdate(params.SessionID, params.Update)
		return
	}
	if msg.Method == "session/request_permission" {
		p.denyPermission(msg)
		return
	}
	// Qualquer outro request do servidor recebe method not found (mesmo
	// comportamento da ponte de referência).
	if msg.hasID() {
		p.respond(msg.ID, nil, &acpError{Code: -32601, Message: "Client does not implement method '" + msg.Method + "'"})
	}
}

// handleUpdate entrega chunks/usage/tools na sessão dona do turn.
func (p *acpProcess) handleUpdate(sessionID string, raw json.RawMessage) {
	p.mu.Lock()
	session := p.sessions[sessionID]
	p.mu.Unlock()
	if session == nil || len(raw) == 0 {
		return
	}
	var update struct {
		SessionUpdate string `json:"sessionUpdate"`
		Content       *struct {
			Text string `json:"text"`
		} `json:"content"`
		Title  string `json:"title"`
		Kind   string `json:"kind"`
		Status string `json:"status"`
		// Tool call: o id e o input bruto são necessários pra tradução
		// one-way (session/cancel + tool_calls OpenAI).
		ToolCallID string         `json:"toolCallId"`
		RawInput   map[string]any `json:"rawInput"`
	}
	if json.Unmarshal(raw, &update) != nil {
		return
	}
	session.mu.Lock()
	switch update.SessionUpdate {
	case "agent_message_chunk":
		if update.Content != nil && update.Content.Text != "" {
			session.chunks = append(session.chunks, update.Content.Text)
		}
	case "usage_update":
		var usage map[string]any
		if json.Unmarshal(raw, &usage) == nil {
			session.usage = usage
		}
	case "tool_call", "tool_call_update":
		entry := map[string]any{
			"title": firstNonEmptyString(update.Title, update.Kind, "tool"),
			"kind":  update.Kind, "status": firstNonEmptyString(update.Status, "started"),
		}
		if update.ToolCallID != "" {
			entry["toolCallId"] = update.ToolCallID
		}
		if len(update.RawInput) > 0 {
			entry["rawInput"] = update.RawInput
		}
		session.tools = append(session.tools, entry)
		if update.ToolCallID != "" {
			if session.toolCalls == nil {
				session.toolCalls = map[string]map[string]any{}
			}
			latest, ok := session.toolCalls[update.ToolCallID]
			if !ok {
				latest = map[string]any{}
				session.toolCalls[update.ToolCallID] = latest
			}
			for key, value := range entry {
				latest[key] = value
			}
		}
	}
	callbacks := session.callbacks
	text := ""
	if update.SessionUpdate == "agent_message_chunk" && update.Content != nil {
		text = update.Content.Text
	}
	session.mu.Unlock()
	// O callback roda fora do lock: ele escreve no ResponseWriter e pode
	// demorar; não pode travar o loop de leitura do agy.
	if callbacks != nil && callbacks.OnChunk != nil && text != "" {
		callbacks.OnChunk(text)
	}
}

// denyPermission responde todo pedido de permissão com a opção de rejeição
// oferecida pelo agy (ou cancelled quando não há). O gateway nunca executa
// ferramentas em nome do cliente: um request de chat é só texto.
func (p *acpProcess) denyPermission(msg acpMessage) {
	var params struct {
		SessionID string `json:"sessionId"`
		ToolCall  struct {
			Title string `json:"title"`
			Kind  string `json:"kind"`
		} `json:"toolCall"`
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(msg.Params, &params)
	title := firstNonEmptyString(params.ToolCall.Title, params.ToolCall.Kind, "permission request")
	p.mu.Lock()
	session := p.sessions[params.SessionID]
	p.mu.Unlock()
	if session != nil {
		session.mu.Lock()
		session.denied++
		session.mu.Unlock()
		if session.callbacks != nil && session.callbacks.OnDenied != nil {
			session.callbacks.OnDenied(title)
		}
	}
	var rejectID string
	for _, option := range params.Options {
		if option.Kind == "reject_once" || option.Kind == "reject_always" {
			rejectID = option.OptionID
			break
		}
	}
	if rejectID != "" {
		p.respond(msg.ID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": rejectID}}, nil)
		return
	}
	p.respond(msg.ID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil)
}

// respond devolve a resposta de um request iniciado pelo servidor.
func (p *acpProcess) respond(id json.RawMessage, result any, err *acpError) {
	payload := map[string]any{"jsonrpc": "2.0", "id": id}
	if err != nil {
		payload["error"] = err
	} else {
		payload["result"] = result
	}
	_ = p.write(payload)
}

// write serializa a escrita no stdin (uma linha por mensagem).
func (p *acpProcess) write(payload any) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, err = p.stdin.Write(append(encoded, '\n'))
	return err
}

// request envia e aguarda a resposta (ou erro) com timeout.
func (p *acpProcess) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	p.mu.Lock()
	p.nextID++
	id := p.nextID
	ch := make(chan acpMessage, 1)
	p.pending[id] = ch
	p.mu.Unlock()
	if err := p.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
		return nil, fmt.Errorf("agy acp: %w%s", err, p.stderrSuffix())
	}
	select {
	case msg := <-ch:
		if msg.Error != nil {
			return nil, msg.Error
		}
		return msg.Result, nil
	case <-ctx.Done():
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
		return nil, ctx.Err()
	case <-p.dead:
		return nil, fmt.Errorf("agy acp: processo encerrado%s", p.stderrSuffix())
	}
}

// failAll rejeita todos os pending quando o processo morre.
func (p *acpProcess) failAll(err error) {
	p.closeOnce.Do(func() { close(p.dead) })
	p.mu.Lock()
	pending := p.pending
	p.pending = make(map[int]chan acpMessage)
	p.mu.Unlock()
	for _, ch := range pending {
		ch <- acpMessage{Error: &acpError{Code: -32097, Message: err.Error()}}
	}
}

// isDead reporta se o processo já encerrou (EOF no stdout, falha no boot).
func (p *acpProcess) isDead() bool {
	select {
	case <-p.dead:
		return true
	default:
		return false
	}
}

// Close encerra o processo (SIGKILL no pid; o readLoop detecta o EOF e
// fecha o canal dead, rejeitando os pending).
func (p *acpProcess) Close() {
	p.closeOnce.Do(func() { close(p.dead) })
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		go func() { _ = p.cmd.Wait() }()
	}
	_ = p.stdin.Close()
}

// acpSessionInfo é o resultado de session/new enxuto.
type acpSessionInfo struct {
	SessionID    string
	ModelIDs     []string
	CurrentModel string
	// Models preserva id + displayName pra listagens da dashboard.
	Models []acpModelEntry
	// Plan é o tier da conta (_meta.antigravity.tier.name), ex. "Google AI Pro".
	Plan string
}

type acpModelEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Current bool   `json:"current"`
}

// newSession abre uma sessão ACP num cwd scratch (vazio), sem MCP servers.
func (p *acpProcess) newSession(ctx context.Context, cwd string) (*acpSessionInfo, error) {
	sessionCtx, cancel := context.WithTimeout(ctx, acpSessionTimeout)
	defer cancel()
	raw, err := p.request(sessionCtx, "session/new", map[string]any{"cwd": cwd, "mcpServers": []any{}})
	if err != nil {
		return nil, err
	}
	var result struct {
		SessionID string `json:"sessionId"`
		Models    struct {
			// O agy real emite {modelId, name}; displayName é aceito por
			// compatibilidade com variações do servidor.
			AvailableModels []struct {
				ModelID     string `json:"modelId"`
				Name        string `json:"name"`
				DisplayName string `json:"displayName"`
			} `json:"availableModels"`
			CurrentModelID string `json:"currentModelId"`
		} `json:"models"`
		Meta struct {
			Antigravity struct {
				Tier struct {
					Name string `json:"name"`
				} `json:"tier"`
			} `json:"antigravity"`
		} `json:"_meta"`
	}
	if json.Unmarshal(raw, &result) != nil || result.SessionID == "" {
		return nil, fmt.Errorf("agy acp: resposta de session/new inválida")
	}
	info := &acpSessionInfo{SessionID: result.SessionID, CurrentModel: result.Models.CurrentModelID, Plan: result.Meta.Antigravity.Tier.Name}
	for _, m := range result.Models.AvailableModels {
		info.ModelIDs = append(info.ModelIDs, m.ModelID)
		info.Models = append(info.Models, acpModelEntry{ID: m.ModelID, Name: firstNonEmptyString(m.Name, m.DisplayName), Current: m.ModelID == info.CurrentModel})
	}
	p.mu.Lock()
	p.currentModel = info.CurrentModel
	p.modelCatalog = info.ModelIDs
	p.mu.Unlock()
	return info, nil
}

// setModel troca o modelo da sessão (modelId do catálogo do ACP).
func (p *acpProcess) setModel(ctx context.Context, sessionID, modelID string) error {
	modelCtx, cancel := context.WithTimeout(ctx, acpSetModelTimeout)
	defer cancel()
	_, err := p.request(modelCtx, "session/set_model", map[string]any{"sessionId": sessionID, "modelId": modelID})
	if err == nil {
		p.mu.Lock()
		p.currentModel = modelID
		p.mu.Unlock()
	}
	return err
}

// pooledCurrentModel devolve o modelo corrente da última sessão do processo
// (sessões em pool não repetem session/new; o cliente normalmente manda o
// mesmo model, e o setModel condicional usa isso pra não reenviar).
func (p *acpProcess) pooledCurrentModel() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.currentModel
}

// pooledCatalog devolve o catálogo de modelos cacheado no processo.
func (p *acpProcess) pooledCatalog() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.modelCatalog
}

// acpTurnCallbacks recebe os eventos do turn conforme chegam (streaming real).
type acpTurnCallbacks struct {
	// OnChunk é chamado a cada agent_message_chunk do agy.
	OnChunk func(text string)
	// OnDenied é chamado a cada pedido de permissão negado.
	OnDenied func(title string)
}

// prompt executa um turn: registra a sessão, envia o texto fatiado em
// ContentBlocks (cada bloco < acpBlockMax) e aguarda o resultado, enquanto as
// notificações preenchem o acpSession.
func (p *acpProcess) prompt(ctx context.Context, sessionID, text string, callbacks *acpTurnCallbacks) (*acpSession, json.RawMessage, error) {
	session := &acpSession{callbacks: callbacks}
	p.mu.Lock()
	p.sessions[sessionID] = session
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.sessions, sessionID)
		p.mu.Unlock()
	}()
	raw, err := p.request(ctx, "session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    acpBlocksFor(text),
	})
	if err != nil {
		return session, nil, err
	}
	return session, raw, nil
}

// cancelTurn aborta o turn em curso (session/cancel). O agy encerra o
// processamento e responde o session/prompt pendente com stopReason
// "cancelled"; é o mecanismo da tradução one-way de tool call: o gateway
// devolve a call pro cliente OpenAI executar, e o turno do agy não continua.
func (p *acpProcess) cancelTurn(sessionID string) {
	_ = p.write(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": sessionID}})
}

// closeSession fecha a sessão no agy (best-effort).
func (p *acpProcess) closeSession(ctx context.Context, sessionID string) {
	closeCtx, cancel := context.WithTimeout(ctx, acpCloseTimeout)
	defer cancel()
	_, _ = p.request(closeCtx, "session/close", map[string]any{"sessionId": sessionID})
}

// acpBlocksFor fatia o texto do turn em ContentBlocks de no máximo acpBlockMax
// bytes. O ACP aceita um array de blocos por prompt e o agy trunca qualquer
// bloco individual acima de 64 KiB — fatiar preserva o conteúdo integral.
func acpBlocksFor(text string) []any {
	if text == "" {
		return nil
	}
	if len(text) <= acpBlockMax {
		return []any{map[string]any{"type": "text", "text": text}}
	}
	var blocks []any
	for _, part := range acpSplitBytes(text, acpBlockMax) {
		blocks = append(blocks, map[string]any{"type": "text", "text": part})
	}
	return blocks
}

// acpSplitBytes quebra s em pedaços de até limit bytes sem cortar rune no
// meio (recua sobre bytes de continuação UTF-8).
func acpSplitBytes(s string, limit int) []string {
	if limit <= 0 {
		return []string{s}
	}
	var parts []string
	for len(s) > limit {
		cut := limit
		for cut > 0 && s[cut]&0xC0 == 0x80 {
			cut--
		}
		if cut == 0 {
			cut = limit
		}
		parts = append(parts, s[:cut])
		s = s[cut:]
	}
	if len(s) > 0 {
		parts = append(parts, s)
	}
	return parts
}

// Pool de sessões ACP. A sessão do agy guarda o histórico do lado dele
// (sincronizado com a nuvem na inferência): reusar sessionId e enviar só o
// delta elimina o reenvio do histórico inteiro a cada turno — é o que
// resolve o truncamento na raiz para conversas longas. A chave é a âncora do
// thread: hash da primeira mensagem user, estável conforme o histórico
// cresce; um prompt isolado não interfere.
//
// O processo ACP também vive no pool (não é 1 processo por request): boot do
// agy carrega language server e catálogo, e o overhead por request somia.
//
// knownLen marca o tamanho do array de messages que o agy já conhece. O put
// grava len(messages)+1: os clientes do gateway são append-only (o array do
// request N+1 é o do N com a resposta do assistant — e o eventual tool
// result — adicionados no fim), então messages[:knownLen-1] no request
// seguinte é exatamente o array recebido aqui. prefixHash (hash desse array
// inteiro) é a verificação: se divergir — cliente que reescreve o histórico,
// truncamento local do host — a sessão é descartada e o turn segue com o
// corpo completo, sem corromper o thread.

type acpPoolEntry struct {
	process    *acpProcess
	sessionID  string
	knownLen   int
	prefixHash string
	deadline   time.Time
}

type acpSessionPool struct {
	mu      sync.Mutex
	entries map[string]*acpPoolEntry
}

var acpPool = &acpSessionPool{entries: map[string]*acpPoolEntry{}}

// acpPoolKey é a âncora do thread: hash SHA-256 da primeira mensagem user.
// Ela nunca muda conforme a conversa cresce, então o mesmo thread sempre cai
// na mesma sessão do pool.
func acpPoolKey(body map[string]any) string {
	messages, _ := body["messages"].([]any)
	for _, item := range messages {
		message, _ := item.(map[string]any)
		if ttsString(message["role"]) == "user" {
			encoded, _ := json.Marshal(message)
			sum := sha256.Sum256(encoded)
			return hex.EncodeToString(sum[:16])
		}
	}
	return ""
}

// acpPrefixHash é a verificação de integridade do delta: hash do array
// messages[:knownLen-1] — o que, segundo o pool, o agy já conhece. No put,
// knownLen = len(messages)+1 aponta pra resposta do assistant que o cliente
// ainda vai anexar; o hash cobre o array inteiro visto pelo agy.
func acpPrefixHash(messages []any, knownLen int) string {
	if knownLen-1 < 0 || knownLen-1 > len(messages) {
		return ""
	}
	encoded, _ := json.Marshal(messages[:knownLen-1])
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:16])
}

// acpPoolTake devolve uma sessão viva do pool para a chave (TTL respeitado) e
// a remove do pool; quem chama é responsável por devolver via acpPoolPut.
// knownLen diz quantas mensagens do array atual o agy já conhece: o turno
// envia só messages[knownLen-1:] (a última conhecida volta como rótulo, e o
// system é reenviado junto — barato e mantém a instrução ativa em podas).
func acpPoolTake(key string, messages []any) (*acpProcess, string, int, bool) {
	if key == "" {
		return nil, "", 0, false
	}
	acpPool.mu.Lock()
	defer acpPool.mu.Unlock()
	entry, ok := acpPool.entries[key]
	if !ok {
		return nil, "", 0, false
	}
	delete(acpPool.entries, key)
	if time.Now().After(entry.deadline) || entry.process.isDead() {
		entry.process.closeSession(context.Background(), entry.sessionID)
		entry.process.Close()
		acpPoolEvictLocked() // o fechamento abriu espaço; nada a mais
		return nil, "", 0, false
	}
	if entry.knownLen-1 < 0 || entry.knownLen-1 > len(messages) || acpPrefixHash(messages, entry.knownLen) != entry.prefixHash {
		entry.process.closeSession(context.Background(), entry.sessionID)
		entry.process.Close()
		return nil, "", 0, false // histórico divergiu: sessão não serve mais
	}
	return entry.process, entry.sessionID, entry.knownLen, true
}

// acpPoolPut devolve a sessão ao pool com TTL renovado, podando o mais
// velho quando o pool está cheio ou acima do orçamento de processos. O
// agy já viu len(messages) mensagens; knownLen = len(messages)+1 aponta pra
// próxima resposta do assistant, que o cliente vai acrescentar ao array.
func acpPoolPut(key string, process *acpProcess, sessionID string, messages []any) {
	if key == "" || process.isDead() {
		process.Close()
		return
	}
	knownLen := len(messages) + 1
	acpPool.mu.Lock()
	defer acpPool.mu.Unlock()
	if old, ok := acpPool.entries[key]; ok {
		old.process.closeSession(context.Background(), old.sessionID)
		old.process.Close()
	}
	acpPool.entries[key] = &acpPoolEntry{
		process:    process,
		sessionID:  sessionID,
		knownLen:   knownLen,
		prefixHash: acpPrefixHash(messages, knownLen),
		deadline:   time.Now().Add(acpPoolTTL),
	}
	acpPoolEvictLocked()
}

// acpPoolDrop descarta a sessão da chave (turn que falhou no meio).
func acpPoolDrop(key string) {
	acpPool.mu.Lock()
	entry, ok := acpPool.entries[key]
	delete(acpPool.entries, key)
	acpPool.mu.Unlock()
	if ok {
		entry.process.closeSession(context.Background(), entry.sessionID)
		entry.process.Close()
	}
}

// acpPoolDrain fecha todas as sessões e processos do pool (testes e shutdown).
func acpPoolDrain() {
	acpPool.mu.Lock()
	entries := acpPool.entries
	acpPool.entries = map[string]*acpPoolEntry{}
	acpPool.mu.Unlock()
	for _, entry := range entries {
		entry.process.closeSession(context.Background(), entry.sessionID)
		entry.process.Close()
	}
}

// acpPoolEvictLocked poda: sessões expiradas primeiro; se ainda houver mais
// de acpPoolMaxSize, os mais velhos (deadline menor) fecham.
func acpPoolEvictLocked() {
	now := time.Now()
	for key, entry := range acpPool.entries {
		if now.After(entry.deadline) || entry.process.isDead() {
			entry.process.closeSession(context.Background(), entry.sessionID)
			entry.process.Close()
			delete(acpPool.entries, key)
		}
	}
	if len(acpPool.entries) <= acpPoolMaxSize {
		return
	}
	type kv struct {
		key      string
		deadline time.Time
		entry    *acpPoolEntry
	}
	ordered := make([]kv, 0, len(acpPool.entries))
	for key, entry := range acpPool.entries {
		ordered = append(ordered, kv{key, entry.deadline, entry})
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].deadline.Before(ordered[j].deadline) })
	for _, item := range ordered[:len(ordered)-acpPoolMaxSize] {
		item.entry.process.closeSession(context.Background(), item.entry.sessionID)
		item.entry.process.Close()
		delete(acpPool.entries, item.key)
	}
}
