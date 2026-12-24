package handlers

import (
	"net/http"
	"sort"
)

// Formato canônico de quota — o ÚNICO que o frontend recebe.
//
// Antes cada executor de quota entregava o seu: quotas como mapa ou array,
// "restante" como remaining / remainingPercentage / remainingFraction, "reset"
// como resetAt / resetTime / reset_at, saldo pré-pago misturado com janela de
// uso. O frontend tinha um switch de 200 linhas traduzindo provider por
// provider — cada provider novo pedia mais um case (e o antigravity-acp
// apareceu vazio por exatamente isso).
//
// Agora o backend normaliza na saída do registro. O frontend só renderiza.
//
//	{
//	  "plan": "Google AI Pro",
//	  "quotas": [
//	    {
//	      "key":   "gemini_weekly",       // chave crua; agrupamento por família usa isto
//	      "name":  "Gemini (Weekly)",     // displayName || key
//	      "kind":  "window",              // "window" (uso) | "credit" (saldo pré-pago)
//	      "used":  70, "total": 1000,     // base arbitrada; p/ credit é a moeda
//	      "remaining": 93,                // 0–100, SEMPRE; derivado se vier de outro campo
//	      "resetAt": "2026-12-24T23:33:00.000Z", // RFC3339 ou null
//	      "unlimited": false,
//	      "recurring": true,              // false = resetAt é expiração, não renovação
//	      "currency": "USD"               // só em "credit"
//	    }
//	  ]
//	}
//
// invariante: quotas é sempre um array (vazio quando não há), nunca mapa.

// usageKindWindow / usageKindCredit são os dois tipos de linha que existem.
const (
	usageKindWindow = "window"
	usageKindCredit = "credit"
)

// canonicalQuota é a linha do formato canônico.
type canonicalQuota struct {
	Key       string  `json:"key"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	Used      float64 `json:"used"`
	Total     float64 `json:"total"`
	Remaining float64 `json:"remaining"`
	ResetAt   any     `json:"resetAt"`
	Unlimited bool    `json:"unlimited"`
	Recurring bool    `json:"recurring"`
	Currency  string  `json:"currency,omitempty"`
}

// normalizeUsagePayload é a única saída do registro de quota. Aceita o que
// qualquer executor produz e devolve o formato canônico; mensagem de erro
// ("não logado", "API indisponível") é preservada como message.
func normalizeUsagePayload(raw map[string]any) map[string]any {
	if raw == nil {
		raw = map[string]any{}
	}
	out := map[string]any{"quotas": []canonicalQuota{}}
	for _, field := range []string{"plan", "message", "error", "subscriptionInfo", "ineligible", "authExpired"} {
		if value, ok := raw[field]; ok {
			out[field] = value
		}
	}
	rows := []canonicalQuota{}
	switch quotas := raw["quotas"].(type) {
	case map[string]any:
		keys := make([]string, 0, len(quotas))
		for key := range quotas {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if entry, ok := quotas[key].(map[string]any); ok {
				rows = append(rows, canonicalQuotaFrom(key, entry))
			}
		}
	case []any:
		for i, item := range quotas {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			key := ttsString(firstNonEmpty(entry["modelKey"], entry["key"], entry["name"]))
			if key == "" {
				key = "quota_" + itoa(i)
			}
			rows = append(rows, canonicalQuotaFrom(key, entry))
		}
	case []map[string]any:
		for i, entry := range quotas {
			key := ttsString(firstNonEmpty(entry["modelKey"], entry["key"], entry["name"]))
			if key == "" {
				key = "quota_" + itoa(i)
			}
			rows = append(rows, canonicalQuotaFrom(key, entry))
		}
	}
	out["quotas"] = rows
	return out
}

// canonicalQuotaFrom converte UMA entrada (em qualquer dialeto) pro canônico.
// Campos aceitos por conceito (ordem de precedência):
//
//	restante : remaining (se 0–100) > remainingPercentage > remainingFraction (0–1) > used/total
//	reset     : resetAt > resetTime > reset_at > expiresAt
//	saldo     : isCreditBalance / currency presentes → kind "credit"
func canonicalQuotaFrom(key string, entry map[string]any) canonicalQuota {
	used := pxpipeNum(entry["used"])
	total := pxpipeNum(entry["total"])
	// unlimited: explícito, OU fração cheia SEM reset (dialeto do antigravity:
	// janela cheia com reset é "não consumida"; fração 1 sem reset é "sem limite").
	unlimited := entry["unlimited"] == true ||
		(pxpipeNum(entry["remainingFraction"]) >= 1 && entry["resetAt"] == nil && entry["resetTime"] == nil && entry["reset_at"] == nil)
	row := canonicalQuota{
		Key:       key,
		Name:      ttsString(firstNonEmpty(entry["displayName"], entry["name"], key)),
		Kind:      usageKindWindow,
		Used:      used,
		Total:     total,
		Unlimited: unlimited,
		Recurring: entry["recurring"] == nil || entry["recurring"] == true,
	}
	// Reset: um nome só na saída.
	for _, field := range []string{"resetAt", "resetTime", "reset_at", "expiresAt"} {
		if value, exists := entry[field]; exists && value != nil {
			if text := ttsString(value); text != "" {
				row.ResetAt = text
			} else {
				row.ResetAt = usageResetDate(value)
			}
			break
		}
	}
	// Crédito (saldo pré-pago) é outro tipo de linha.
	if entry["isCreditBalance"] == true || ttsString(entry["currency"]) != "" {
		row.Kind = usageKindCredit
		row.Currency = ttsString(firstNonEmpty(entry["currency"], "USD"))
	}
	// Restante 0–100: sempre calculado, nunca copiado às cegas.
	switch {
	case entry["unlimited"] == true:
		row.Remaining = 100
	case pxpipeNum(entry["remaining"]) > 0 && pxpipeNum(entry["remaining"]) <= 100 && pxpipeNum(entry["remainingPercentage"]) == 0:
		row.Remaining = pxpipeNum(entry["remaining"])
	case pxpipeNum(entry["remainingPercentage"]) != 0 || entry["remainingPercentage"] != nil:
		row.Remaining = pxpipeNum(entry["remainingPercentage"])
	case pxpipeNum(entry["remainingFraction"]) != 0 || entry["remainingFraction"] != nil:
		row.Remaining = pxpipeNum(entry["remainingFraction"]) * 100
	case total > 0:
		row.Remaining = (1 - used/total) * 100
	}
	if row.Remaining < 0 {
		row.Remaining = 0
	}
	if row.Remaining > 100 {
		row.Remaining = 100
	}
	return row
}

// writeUsage é a única forma de o registro responder: normaliza e serializa.
func writeUsage(w http.ResponseWriter, payload map[string]any) {
	nodeReply(w, http.StatusOK, normalizeUsagePayload(payload))
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	digits := ""
	for i > 0 {
		digits = string(rune('0'+i%10)) + digits
		i /= 10
	}
	return digits
}
