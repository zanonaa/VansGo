package handlers

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Login do antigravity-acp: o `agy acp --login` é quem fala com o Google. Ele
// imprime a URL de autorização no stdout e fica aguardando o código colado no
// stdin (sem TTY — validado no container). O VansGo faz a ponte: a dashboard
// mostra o link, o usuário autoriza no browser e cola o código, e o servidor
// escreve no stdin do agy. O agy troca o código e grava a credencial em
// <gemini-dir>/antigravity-cli/; nada de token passa pelo banco do VansGo.
//
// Um login por host: o processo vive em memória, com prazo, e some quando
// termina ou expira. Reabrir a dashboard depois do prazo = começar de novo.

const (
	// Prazo do login pendente: o Google mantém o code_challenge por alguns
	// minutos; 10 min cobre o usuário abrir o browser e colar o código.
	acpLoginTTL = 10 * time.Minute
	// Tempo máximo aguardando a URL sair no stdout depois do spawn.
	acpLoginURLTimeout = 30 * time.Second
	// Tempo máximo aguardando o agy concluir depois do código colado.
	acpLoginExchangeTimeout = 60 * time.Second
)

type acpLoginSession struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	url      string
	email    string
	errText  string
	done     chan struct{}
	deadline time.Time
	// waitingURL é fechado quando a URL já foi capturada (ou falhou).
	waitingURL chan struct{}
}

var (
	acpLoginsMu sync.Mutex
	acpLogins   = map[string]*acpLoginSession{}
)

// acpLoginCleanup varre logins expirados/terminados. Barato; roda a cada call.
func acpLoginCleanup() {
	now := time.Now()
	for id, session := range acpLogins {
		if now.After(session.deadline) {
			session.kill("login expired")
			delete(acpLogins, id)
		}
	}
}

func (s *acpLoginSession) kill(reason string) {
	select {
	case <-s.done:
		return
	default:
	}
	s.mu.Lock()
	s.errText = reason
	s.mu.Unlock()
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	close(s.done)
}

func (s *acpLoginSession) finish(errText string) {
	s.mu.Lock()
	s.errText = errText
	s.mu.Unlock()
	select {
	case <-s.done:
	default:
		close(s.done)
	}
}

// acpLoginArgs é a linha de comando do agy de login (mesmo gemini-dir do chat).
func acpLoginArgs() []string {
	args := []string{"acp", "--login", "--disable-telemetry"}
	if dir := agyGeminiDir(); dir != "" {
		args = append(args, "--gemini-dir", dir)
	}
	return args
}

// startAcpLogin faz spawn do agy --login e captura a URL do stdout. O processo
// fica vivo aguardando o código no stdin.
func startAcpLogin(ctx context.Context) (*acpLoginSession, error) {
	cmd := exec.Command(agyPath(), acpLoginArgs()...)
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
	session := &acpLoginSession{
		cmd: cmd, stdin: stdin,
		done:       make(chan struct{}),
		waitingURL: make(chan struct{}),
		deadline:   time.Now().Add(acpLoginTTL),
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("agy acp --login: %w", err)
	}
	urlSeen := make(chan string, 1)
	var stderrMu sync.Mutex
	var stderrBuf strings.Builder
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				stderrMu.Lock()
				stderrBuf.WriteString(string(buf[:n]))
				stderrMu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	// Lê o stdout linha a linha: a URL aparece depois do cabeçalho; o restante
	// do output (mensagens de erro/sucesso) vai pra errText.
	go func() {
		reader := bufio.NewReaderSize(stdout, 16*1024)
		var tail []string
		urlCaptured := false
		for {
			line, err := reader.ReadString('\n')
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				if !urlCaptured && strings.HasPrefix(trimmed, "https://") {
					urlCaptured = true
					urlSeen <- trimmed
				} else if !strings.HasPrefix(trimmed, "Open this link") && !strings.HasPrefix(trimmed, "Then paste") {
					tail = append(tail, trimmed)
					if len(tail) > 8 {
						tail = tail[1:]
					}
				}
			}
			if err != nil {
				break
			}
		}
		// Processo saiu: classifica pelo fim do output (stdout + stderr).
		stderrMu.Lock()
		stderrText := strings.TrimSpace(stderrBuf.String())
		stderrMu.Unlock()
		text := strings.Join(tail, "\n")
		if stderrText != "" {
			text = strings.TrimSpace(text + "\n" + stderrText)
		}
		session.finish(text)
		if !urlCaptured {
			select {
			case <-session.waitingURL:
			default:
				close(session.waitingURL)
			}
		}
	}()
	select {
	case url := <-urlSeen:
		session.mu.Lock()
		session.url = url
		session.mu.Unlock()
		close(session.waitingURL)
	case <-time.After(acpLoginURLTimeout):
		session.kill("agy acp --login did not print an authorization URL")
		return nil, errors.New("agy acp --login did not print an authorization URL")
	case <-ctx.Done():
		session.kill("cancelled")
		return nil, ctx.Err()
	}
	return session, nil
}

// AntigravityACPLoginStart inicia o login: devolve {loginId, url}. Se já há
// credencial válida no host, devolve {loggedIn:true} sem iniciar nada.
func (h *OAuthEngine) AntigravityACPLoginStart(w http.ResponseWriter, r *http.Request) {
	if !agpBinaryPresent() {
		nodeReply(w, 400, map[string]string{"error": "agy binary not found on this host"})
		return
	}
	acpLoginsMu.Lock()
	acpLoginCleanup()
	acpLoginsMu.Unlock()
	if _, _, err := agpStatus(r.Context()); err == nil {
		// Já logado: não abre um segundo login por cima.
		nodeReply(w, 200, map[string]any{"loggedIn": true, "email": agpAccountEmail()})
		return
	}
	session, err := startAcpLogin(r.Context())
	if err != nil {
		nodeReply(w, 502, map[string]string{"error": err.Error()})
		return
	}
	id := fmt.Sprintf("agplogin-%d", time.Now().UnixNano())
	acpLoginsMu.Lock()
	acpLogins[id] = session
	acpLoginsMu.Unlock()
	go func() {
		select {
		case <-session.done:
		case <-time.After(acpLoginTTL):
			session.kill("login expired")
		}
		acpLoginsMu.Lock()
		delete(acpLogins, id)
		acpLoginsMu.Unlock()
	}()
	nodeReply(w, 200, map[string]any{"loggedIn": false, "loginId": id, "url": session.url, "expiresIn": int(acpLoginTTL / time.Second)})
}

// AntigravityACPLoginSubmit recebe o código colado pelo usuário, escreve no
// stdin do agy e aguarda a conclusão. Sucesso → registra a conexão.
func (h *OAuthEngine) AntigravityACPLoginSubmit(w http.ResponseWriter, r *http.Request) {
	body, err := poolInput(r)
	if err != nil {
		nodeReply(w, 500, map[string]string{"error": "Invalid request body"})
		return
	}
	loginID, _ := body["loginId"].(string)
	code, _ := body["code"].(string)
	code = strings.TrimSpace(code)
	if loginID == "" || code == "" {
		nodeReply(w, 400, map[string]string{"error": "loginId and code are required"})
		return
	}
	acpLoginsMu.Lock()
	acpLoginCleanup()
	session := acpLogins[loginID]
	acpLoginsMu.Unlock()
	if session == nil {
		nodeReply(w, 404, map[string]string{"error": "Login session not found or expired. Start again."})
		return
	}
	select {
	case <-session.done:
		nodeReply(w, 409, map[string]string{"error": "Login session already finished. Start again."})
		return
	default:
	}
	if _, err := io.WriteString(session.stdin, code+"\n"); err != nil {
		session.kill("failed to send code to agy")
		nodeReply(w, 502, map[string]string{"error": "Failed to send the code to agy"})
		return
	}
	select {
	case <-session.done:
	case <-time.After(acpLoginExchangeTimeout):
		session.kill("agy acp --login timed out")
		nodeReply(w, 504, map[string]string{"error": "Login timed out. Start again."})
		return
	}
	// Sucesso = o agy saiu sem mensagem de erro e o probe de status passa.
	session.mu.Lock()
	errText := strings.TrimSpace(session.errText)
	session.mu.Unlock()
	if strings.Contains(strings.ToLower(errText), "couldn't log in") || strings.Contains(strings.ToLower(errText), "invalid_grant") {
		nodeReply(w, 400, map[string]string{"error": "Google rejected the code: " + errText})
		return
	}
	if strings.Contains(strings.ToLower(errText), "cancelled") {
		nodeReply(w, 400, map[string]string{"error": "Login cancelled: " + errText})
		return
	}
	loggedIn, models, err := agpStatus(r.Context())
	if err != nil || !loggedIn {
		nodeReply(w, 502, map[string]string{"error": "Login did not produce a valid credential: " + firstNonEmptyString(errText, "unknown error")})
		return
	}
	connection, err := h.agpRegisterConnection(r.Context())
	if err != nil {
		nodeReply(w, 500, map[string]string{"error": "Failed to save connection"})
		return
	}
	agpModelsCache = nil
	nodeReply(w, 200, map[string]any{"success": true, "models": len(models), "connection": map[string]any{"id": connection["id"], "provider": connection["provider"], "email": connection["email"], "displayName": connection["displayName"]}})
}

// AntigravityACPLoginCancel encerra um login pendente (modal fechado).
func (h *OAuthEngine) AntigravityACPLoginCancel(w http.ResponseWriter, r *http.Request) {
	body, err := poolInput(r)
	if err != nil {
		nodeReply(w, 500, map[string]string{"error": "Invalid request body"})
		return
	}
	loginID, _ := body["loginId"].(string)
	acpLoginsMu.Lock()
	session := acpLogins[loginID]
	delete(acpLogins, loginID)
	acpLoginsMu.Unlock()
	if session != nil {
		session.kill("cancelled")
	}
	nodeReply(w, 200, map[string]bool{"success": true})
}

// acpLoginStatus informa em que ponto está um login (pra polling, se a UI
// quiser). Não é obrigatório: o submit já é síncrono.
func (h *OAuthEngine) acpLoginStatus(loginID string) map[string]any {
	acpLoginsMu.Lock()
	session := acpLogins[loginID]
	acpLoginsMu.Unlock()
	if session == nil {
		return map[string]any{"state": "missing"}
	}
	select {
	case <-session.done:
		session.mu.Lock()
		errText := session.errText
		session.mu.Unlock()
		return map[string]any{"state": "done", "error": errText}
	default:
		return map[string]any{"state": "waiting_code"}
	}
}
