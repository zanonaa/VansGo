package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// canonicalRows le o payload canônico e indexa por key (o contrato do frontend).
func canonicalRows(t *testing.T, body []byte) (map[string]map[string]any, []any) {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	list, ok := result["quotas"].([]any)
	if !ok {
		t.Fatalf("quotas deve ser array no formato canônico, veio %T", result["quotas"])
	}
	byKey := map[string]map[string]any{}
	for _, item := range list {
		row := item.(map[string]any)
		byKey[row["key"].(string)] = row
	}
	return byKey, list
}

// Invariantes do formato: quotas é array; um nome por conceito (resetAt,
// remaining 0–100, unlimited); crédito é kind "credit" com moeda; mapa e
// array de entrada produzem a mesma saída; dialetos (resetTime, fraction,
// remainingPercentage, expiresAt) são traduzidos.
func TestCanonicalUsageFormat(t *testing.T) {
	raw := map[string]any{"plan": "X", "quotas": map[string]any{
		"gemini_weekly": map[string]any{"used": 70, "total": 1000, "remainingPercentage": 93.0, "resetAt": "2026-12-24T23:33:00.000Z", "displayName": "Gemini (Weekly)"},
		"legacy_reset":  map[string]any{"remainingFraction": 0.5, "resetTime": "2026-12-25T00:00:00Z", "name": "Legacy"},
		"expiring":      map[string]any{"used": 1, "total": 4, "expiresAt": "2026-12-26T00:00:00Z", "recurring": false},
		"unlimited_tab": map[string]any{"remainingFraction": 1.0},
		"balance_usd":   map[string]any{"isCreditBalance": true, "currency": "USD", "used": 1.25, "total": 3.75},
	}}
	w := httptest.NewRecorder()
	writeUsage(w, raw)
	byKey, list := canonicalRows(t, w.Body.Bytes())
	if len(list) != 5 || byKey["gemini_weekly"]["name"] != "Gemini (Weekly)" {
		t.Fatalf("rows: %v", list)
	}
	if byKey["gemini_weekly"]["remaining"] != 93.0 || byKey["gemini_weekly"]["kind"] != "window" {
		t.Fatalf("gemini_weekly: %v", byKey["gemini_weekly"])
	}
	if byKey["legacy_reset"]["remaining"] != 50.0 || byKey["legacy_reset"]["resetAt"] != "2026-12-25T00:00:00Z" || byKey["legacy_reset"]["name"] != "Legacy" {
		t.Fatalf("legacy_reset (dialeto): %v", byKey["legacy_reset"])
	}
	if byKey["expiring"]["recurring"] != false || byKey["expiring"]["remaining"] != 75.0 {
		t.Fatalf("expiring: %v", byKey["expiring"])
	}
	if byKey["unlimited_tab"]["unlimited"] != true || byKey["unlimited_tab"]["remaining"] != 100.0 {
		t.Fatalf("unlimited: %v", byKey["unlimited_tab"])
	}
	if byKey["balance_usd"]["kind"] != "credit" || byKey["balance_usd"]["currency"] != "USD" || byKey["balance_usd"]["remaining"] != 66.67 && byKey["balance_usd"]["remaining"].(float64) < 66 {
		t.Fatalf("balance_usd: %v", byKey["balance_usd"])
	}
	for _, row := range list {
		m := row.(map[string]any)
		if _, ok := m["resetTime"]; ok {
			t.Fatal("formato canônico não pode ter resetTime")
		}
		if _, ok := m["remainingPercentage"]; ok {
			t.Fatal("formato canônico não pode ter remainingPercentage")
		}
	}
}

// Array de entrada (alguns executores) vira o mesmo formato que mapa.
func TestCanonicalUsageAcceptsArrayInput(t *testing.T) {
	w := httptest.NewRecorder()
	writeUsage(w, map[string]any{"quotas": []any{map[string]any{"modelKey": "k", "name": "K", "used": 1, "total": 4}}})
	byKey, _ := canonicalRows(t, w.Body.Bytes())
	if byKey["k"]["remaining"] != 75.0 || byKey["k"]["name"] != "K" {
		t.Fatalf("array input: %v", byKey)
	}
}

// Mensagens (não logado, API indisponível) passam intactas; quotas vazio.
func TestCanonicalUsagePreservesMessages(t *testing.T) {
	w := httptest.NewRecorder()
	writeUsage(w, map[string]any{"message": "not signed in"})
	byKey, list := canonicalRows(t, w.Body.Bytes())
	if len(byKey) != 0 || list == nil {
		t.Fatalf("quotas deveria ser [] : %v", list)
	}
	var result map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &result)
	if result["message"] != "not signed in" {
		t.Fatal(result)
	}
}

// Especificação dos dialetos que os executores ainda produzem — traduzidos
// aqui, no backend. Antes cada um tinha um case no frontend; os casos vinham
// de bugs reais (#3431 codex spark, #4362 codebuddy bonus, #4244 zed…).
func TestCanonicalUsageTranslatesExecutorDialects(t *testing.T) {
	// codex (#3431): mapa com used/total/remaining absolutos e resetAt.
	w := httptest.NewRecorder()
	writeUsage(w, map[string]any{"plan": "team", "quotas": map[string]any{
		"spark_session": map[string]any{"used": 12, "total": 100, "remaining": 88, "resetAt": "2026-08-22T05:00:00.000Z"},
		"spark_weekly":  map[string]any{"used": 25, "total": 100, "remaining": 75, "resetAt": "2026-08-28T05:00:00.000Z"},
	}})
	byKey, _ := canonicalRows(t, w.Body.Bytes())
	if byKey["spark_session"]["remaining"] != 88.0 || byKey["spark_weekly"]["remaining"] != 75.0 {
		t.Fatalf("codex spark: %v %v", byKey["spark_session"], byKey["spark_weekly"])
	}

	// codebuddy (#4362): recurring:false em bonus pack, true em refill.
	w = httptest.NewRecorder()
	writeUsage(w, map[string]any{"quotas": map[string]any{
		"Monthly":      map[string]any{"used": 6.54, "total": 500, "resetAt": "2026-07-31T00:00:00Z", "recurring": true},
		"Bonus Pack 1": map[string]any{"used": 12, "total": 100, "resetAt": "2026-07-15T00:00:00Z", "recurring": false},
	}})
	byKey, _ = canonicalRows(t, w.Body.Bytes())
	if byKey["Monthly"]["recurring"] != true || byKey["Bonus Pack 1"]["recurring"] != false {
		t.Fatalf("codebuddy recurring: %v %v", byKey["Monthly"], byKey["Bonus Pack 1"])
	}

	// antigravity HTTP: família_<janela> com remainingFraction e resetTime,
	// gemini_4_argon (Ultra) é só mais uma família.
	w = httptest.NewRecorder()
	writeUsage(w, map[string]any{"quotas": map[string]any{
		"gemini_4_argon_session": map[string]any{"remainingFraction": 0.995, "resetTime": "2026-12-02T11:41:41.000Z", "displayName": "Gemini 4 Argon (5h)"},
		"gemini_4_argon_weekly":  map[string]any{"remainingFraction": 0.991, "resetTime": "2026-12-09T11:41:41.000Z", "displayName": "Gemini 4 Argon (Weekly)"},
	}})
	byKey, _ = canonicalRows(t, w.Body.Bytes())
	if byKey["gemini_4_argon_session"]["name"] != "Gemini 4 Argon (5h)" || byKey["gemini_4_argon_session"]["remaining"] != 99.5 {
		t.Fatalf("argon: %v", byKey["gemini_4_argon_session"])
	}
	if byKey["gemini_4_argon_weekly"]["resetAt"] != "2026-12-09T11:41:41.000Z" {
		t.Fatalf("resetTime não virou resetAt: %v", byKey["gemini_4_argon_weekly"])
	}
	// fração cheia SEM reset = ilimitado (dialeto do antigravity).
	w = httptest.NewRecorder()
	writeUsage(w, map[string]any{"quotas": map[string]any{"tab_completion": map[string]any{"remainingFraction": 1.0}}})
	byKey, _ = canonicalRows(t, w.Body.Bytes())
	if byKey["tab_completion"]["unlimited"] != true {
		t.Fatalf("fração 1 sem reset deveria ser unlimited: %v", byKey["tab_completion"])
	}
}
