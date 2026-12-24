package handlers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
)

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
}

// acpSession acumula o que chega durante um turn, indexado por sessionId.
type acpSession struct {
	mu        sync.Mutex
	chunks    []string
	usage     map[string]any
	tools     []map[string]any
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

// startACP inicia um `agy acp` e faz o initialize. O processo fica vivo até
// Close ou cancelamento do ctx.
func startACP(ctx context.Context) (*acpProcess, error) {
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
		session.tools = append(session.tools, map[string]any{
			"title": firstNonEmptyString(update.Title, update.Kind, "tool"),
			"kind":  update.Kind, "status": firstNonEmptyString(update.Status, "started"),
		})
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
	return info, nil
}

// setModel troca o modelo da sessão (modelId do catálogo do ACP).
func (p *acpProcess) setModel(ctx context.Context, sessionID, modelID string) error {
	modelCtx, cancel := context.WithTimeout(ctx, acpSetModelTimeout)
	defer cancel()
	_, err := p.request(modelCtx, "session/set_model", map[string]any{"sessionId": sessionID, "modelId": modelID})
	return err
}

// acpTurnCallbacks recebe os eventos do turn conforme chegam (streaming real).
type acpTurnCallbacks struct {
	// OnChunk é chamado a cada agent_message_chunk do agy.
	OnChunk func(text string)
	// OnDenied é chamado a cada pedido de permissão negado.
	OnDenied func(title string)
}

// prompt executa um turn: registra a sessão, envia o texto e aguarda o
// resultado, enquanto as notificações preenchem o acpSession.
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
		"prompt":    []any{map[string]any{"type": "text", "text": text}},
	})
	if err != nil {
		return session, nil, err
	}
	return session, raw, nil
}

// closeSession fecha a sessão no agy (best-effort).
func (p *acpProcess) closeSession(ctx context.Context, sessionID string) {
	closeCtx, cancel := context.WithTimeout(ctx, acpCloseTimeout)
	defer cancel()
	_, _ = p.request(closeCtx, "session/close", map[string]any{"sessionId": sessionID})
}
