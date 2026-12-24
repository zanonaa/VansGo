package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	// Só o catálogo do agy (id + nome). auto/* são roteamento do gateway e
	// NÃO são modelos do provedor: não entram no que o import oferece.
	if payload.Provider != "antigravity-acp" || len(payload.Models) != 2 {
		t.Fatalf("payload: %+v", payload)
	}
	if payload.Models[0].ID != "gemini-helium-low" || payload.Models[0].Name != "Gemini Helium (Low)" {
		t.Fatalf("catalogo do agy: %+v", payload.Models)
	}
	for _, m := range payload.Models {
		if strings.HasPrefix(m.ID, "auto/") {
			t.Fatalf("auto/* nao deveria estar na lista de import: %+v", payload.Models)
		}
	}
}

// parseACPUsage com o texto real do `agy` (markdown do /usage): famílias e
// janelas viram quotas["<family>_<window>"] no shape do painel; reset do agy
// ("2026-12-24 20:33 -03") vira data.
func TestACPParseUsageFromRealAgyText(t *testing.T) {
	text := "### Session\n- Context: 0 / 1048576 tokens (0%)\n- Total tokens: 0\n\n### Quota\n" +
		"- **Gemini Models**\n  - Weekly Limit Remaining: 93% (resets 2026-12-24 20:33 -03)\n" +
		"  - Five Hour Limit Remaining: 98% (resets 2026-12-24 18:52 -03)\n" +
		"- **Claude and GPT models**\n  - Weekly Limit Remaining: 99% (resets 2026-12-31 14:31 -03)\n" +
		"  - Five Hour Limit Remaining: 99% (resets 2026-12-24 19:31 -03)\n"
	now := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	quotas := parseACPUsage(text, now)
	for _, key := range []string{"gemini_weekly", "gemini_session", "claude_gpt_weekly", "claude_gpt_session"} {
		if quotas[key] == nil {
			t.Fatalf("faltou %s em %#v", key, quotas)
		}
	}
	geminiWeekly := quotas["gemini_weekly"].(map[string]any)
	if pxpipeNum(geminiWeekly["remainingPercentage"]) != 93 || pxpipeNum(geminiWeekly["used"]) != 70 || geminiWeekly["displayName"] != "Gemini (Weekly)" {
		t.Fatalf("gemini_weekly: %#v", geminiWeekly)
	}
	if geminiWeekly["resetAt"] == nil {
		t.Fatalf("resetAt ausente: %#v", geminiWeekly)
	}
	// Texto que mudou no agy não quebra: só não lista.
	if len(parseACPUsage("something else entirely", now)) != 0 {
		t.Fatal("texto desconhecido deveria ser vazio")
	}
}

// Rota de quota do painel: um turno /usage no agy devolve plan + quotas no
// formato que o ProviderLimits já renderiza por família.
func TestACPUsageEndpointServesFamilyQuotas(t *testing.T) {
	send, _ := acpHarness(t, "ok")
	connections := database.Connections{DB: send.Connections.(database.Connections).DB}
	// Caminho real do tracker: Get resolve a conexão e despacha pelo registro.
	contracts := &UsageContracts{Connections: connections}
	if !hasUsage("antigravity-acp") {
		t.Fatal("antigravity-acp deveria estar no registro de quota")
	}
	w := httptest.NewRecorder()
	active := true
	conns, _ := connections.List(context.Background(), "antigravity-acp", &active)
	route := chi.NewRouteContext()
	route.URLParams.Add("connectionId", ttsString(conns[0]["id"]))
	req := httptest.NewRequest("GET", "/api/usage/x", nil)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, route))
	contracts.Get(w, req)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	// Formato canônico: array com key/name/kind/used/total/remaining/resetAt.
	byKey, list := canonicalRows(t, w.Body.Bytes())
	if len(list) != 4 {
		t.Fatalf("4 janelas esperadas: %v", list)
	}
	var result map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &result)
	if result["plan"] != "Google AI Pro" {
		t.Fatalf("plan: %v", result["plan"])
	}
	for _, key := range []string{"gemini_weekly", "gemini_session", "claude_gpt_weekly", "claude_gpt_session"} {
		row := byKey[key]
		if row == nil || row["kind"] != "window" || row["resetAt"] == nil {
			t.Fatalf("%s: %v", key, row)
		}
	}
	if byKey["gemini_weekly"]["remaining"] != 93.0 || byKey["gemini_weekly"]["name"] != "Gemini (Weekly)" {
		t.Fatalf("gemini_weekly: %v", byKey["gemini_weekly"])
	}
}
