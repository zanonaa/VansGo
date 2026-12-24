package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/zanonaa/VansGo/backend/internal/database"
)

// Login do antigravity-acp com o fake agy em modo "auth": o token só existe
// depois que o --login grava ele. Fluxo completo: start → URL → submit com
// código inválido (400) → nova sessão → código válido → conexão registrada.
func TestACPLoginLinkAndCodeFlow(t *testing.T) {
	send, _ := acpHarness(t, "auth")
	_ = send
	// O fake grava o token no gemini-dir (DATA_DIR do harness), exatamente
	// onde o cliente Go passa a procurar.
	dataDir := os.Getenv("DATA_DIR")
	t.Setenv("FAKE_ACP_TOKEN_FILE", filepath.Join(dataDir, "antigravity-cli", "antigravity-oauth-token-unified"))

	connections := database.Connections{DB: send.Connections.(database.Connections).DB}
	engine := &OAuthEngine{
		CreateConnection: connections.Create,
		ListConnections:  connections.List,
		UpdateConnection: connections.Update,
	}

	// Antes do login: status não logado, connect recusado.
	w := httptest.NewRecorder()
	engine.AntigravityACPStatus(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/status", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"loggedIn":false`) {
		t.Fatalf("status pré-login: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	engine.AntigravityACPConnect(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/connect", nil))
	if w.Code != 409 {
		t.Fatalf("connect pré-login deveria ser 409: %d %s", w.Code, w.Body.String())
	}

	// 1. start → devolve a URL do Google impressa pelo agy.
	w = httptest.NewRecorder()
	engine.AntigravityACPLoginStart(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/login/start", nil))
	if w.Code != 200 {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	var start struct {
		LoggedIn bool   `json:"loggedIn"`
		LoginID  string `json:"loginId"`
		URL      string `json:"url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &start); err != nil {
		t.Fatal(err)
	}
	if start.LoggedIn || start.LoginID == "" || !strings.HasPrefix(start.URL, "https://accounts.google.com/") {
		t.Fatalf("start payload: %+v", start)
	}

	// 2. código inválido → 400 com a mensagem do Google; sessão encerrada.
	w = httptest.NewRecorder()
	engine.AntigravityACPLoginSubmit(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/login/submit",
		strings.NewReader(`{"loginId":"`+start.LoginID+`","code":"wrong"}`)))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_grant") {
		t.Fatalf("código inválido: %d %s", w.Code, w.Body.String())
	}
	// A sessão terminou: reenviar dá 404/409.
	w = httptest.NewRecorder()
	engine.AntigravityACPLoginSubmit(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/login/submit",
		strings.NewReader(`{"loginId":"`+start.LoginID+`","code":"valid-code"}`)))
	if w.Code != 404 && w.Code != 409 {
		t.Fatalf("sessão encerrada deveria ser 404/409: %d %s", w.Code, w.Body.String())
	}

	// 3. nova sessão + código válido → o fake grava o token, o probe passa e a
	// conexão oauth é registrada com o e-mail lido do cache.
	w = httptest.NewRecorder()
	engine.AntigravityACPLoginStart(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/login/start", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &start); err != nil || start.LoginID == "" {
		t.Fatalf("segundo start: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	engine.AntigravityACPLoginSubmit(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/login/submit",
		strings.NewReader(`{"loginId":"`+start.LoginID+`","code":"https://antigravity.google/oauth?code=valid-code&state=x"}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"success":true`) {
		t.Fatalf("código válido: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "fake-user@gmail.com") {
		t.Fatalf("email da conexão: %s", w.Body.String())
	}

	// Depois do login: status logado e o provider aparece como conexão ativa
	// (uma só: o harness já criou uma; o login atualiza em vez de duplicar).
	w = httptest.NewRecorder()
	engine.AntigravityACPStatus(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/status", nil))
	if !strings.Contains(w.Body.String(), `"loggedIn":true`) || !strings.Contains(w.Body.String(), "fake-user@gmail.com") {
		t.Fatalf("status pós-login: %s", w.Body.String())
	}
	active := true
	list, err := connections.List(context.Background(), "antigravity-acp", &active)
	if err != nil || len(list) != 1 || ttsString(list[0]["email"]) != "fake-user@gmail.com" {
		t.Fatalf("conexões ativas (deve ser 1, com o email do login): %v %v", list, err)
	}

	// 4. Com login válido, start responde loggedIn:true (não abre outro).
	w = httptest.NewRecorder()
	engine.AntigravityACPLoginStart(w, httptest.NewRequest("POST", "/api/oauth/antigravity-acp/login/start", nil))
	if !strings.Contains(w.Body.String(), `"loggedIn":true`) {
		t.Fatalf("start com login: %s", w.Body.String())
	}
}

// Catálogo por conexão: /api/providers/{id}/models devolve id + nome do agy.
func TestACPDiscoveryServesNamedCatalog(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	connections := database.Connections{DB: send.Connections.(database.Connections).DB}
	active := true
	list, err := connections.List(context.Background(), "antigravity-acp", &active)
	if err != nil || len(list) != 1 {
		t.Fatalf("conexões: %v %v", list, err)
	}
	discovery := &ProviderDiscovery{Connections: connections}
	w := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/api/providers/x/models", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", ttsString(list[0]["id"]))
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, rctx))
	discovery.Get(w, request)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var payload struct {
		Provider string `json:"provider"`
		Models   []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Provider != "antigravity-acp" || len(payload.Models) != 2 || payload.Models[0].ID != "gemini-helium-low" || payload.Models[0].Name != "Gemini Helium (Low)" {
		t.Fatalf("payload: %+v", payload)
	}
}
