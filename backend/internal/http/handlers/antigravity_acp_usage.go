package handlers

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Quota do antigravity-acp: vem do próprio agy. O slash command `/usage` é um
// comando do ACP que não consome turno de modelo (doc: "without consuming a
// model turn") e responde com as janelas por família (Gemini / Claude & GPT,
// 5h + weekly) — a mesma informação que o provider HTTP direto busca em
// retrieveUserQuotaSummary. Aqui o texto markdown vira o mesmo shape de
// quotas["<family>_<window>"] que o painel já renderiza.
//
// O turno de /usage roda num processo agy descartável (não no caminho do
// chat) com um timeout curto: o painel faz polling e não pode ficar lento.

var (
	// "**Gemini Models**" / "**Claude and GPT models**" → família.
	acpUsageFamilyLine = regexp.MustCompile(`(?i)^\s*-\s*\*\*(.+?)\*\*\s*$`)
	// "- Weekly Limit Remaining: 93% (resets 2026-12-24 20:33 -03)"
	acpUsageWindowLine = regexp.MustCompile(`(?i)^\s*-\s*(Weekly|Five Hour)\s+Limit\s+Remaining:\s*(\d+(?:\.\d+)?)%(?:\s*\(resets\s*([^)]+)\))?`)
	// Offset curto do agy ("-03", "-0330") no fim da string → offset Go
	// ("-03:00"/"-0330") que time.Parse entende.
	acpUsageShortOffset = regexp.MustCompile(`\s([+-]\d{2})(\d{2})?$`)
)

// acpNormalizeReset converte "2026-12-24 20:33 -03" em time.Time. Aceita
// também RFC3339 já válido e, sem offset, interpreta no fuso local (o agy
// roda no mesmo host do VansGo).
func acpNormalizeReset(value string, now time.Time) (time.Time, bool) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05 -07:00", "2006-01-02 15:04 -07:00"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	if match := acpUsageShortOffset.FindStringSubmatch(value); match != nil {
		offset := match[1]
		if match[2] != "" {
			offset += ":" + match[2]
		} else {
			offset += ":00"
		}
		normalized := value[:len(value)-len(match[0])] + " " + offset
		for _, layout := range []string{"2006-01-02 15:04 -07:00", "2006-01-02 15:04:05 -07:00"} {
			if parsed, err := time.Parse(layout, normalized); err == nil {
				return parsed, true
			}
		}
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02 15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, value, now.Location()); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

const acpUsageTurnTimeout = 45 * time.Second

// acpFamilyWindow mapeia o texto do agy pro family_window do painel.
func acpFamilyWindow(familyText, windowText string) (string, string) {
	familyText = strings.ToLower(familyText)
	family := ""
	switch {
	case strings.Contains(familyText, "argon"):
		family = "gemini_4_argon"
	case strings.Contains(familyText, "gemini"):
		family = "gemini"
	case regexp.MustCompile(`claude|gpt`).MatchString(familyText):
		family = "claude_gpt"
	default:
		return "", ""
	}
	window := "session"
	if strings.HasPrefix(strings.ToLower(windowText), "weekly") {
		window = "weekly"
	}
	return family, window
}

// parseACPUsage converte a resposta do /usage em quotas no formato do painel.
// Linhas que não casam são ignoradas: um texto mudado no agy não pode
// quebrar o painel, só deixar de listar a família.
func parseACPUsage(text string, now time.Time) map[string]any {
	result := map[string]any{}
	currentFamily := ""
	for _, line := range strings.Split(text, "\n") {
		if match := acpUsageFamilyLine.FindStringSubmatch(line); match != nil {
			currentFamily = match[1]
			continue
		}
		match := acpUsageWindowLine.FindStringSubmatch(line)
		if match == nil || currentFamily == "" {
			continue
		}
		family, window := acpFamilyWindow(currentFamily, match[1])
		if family == "" {
			continue
		}
		key := family + "_" + window
		if result[key] != nil {
			continue
		}
		percent := 0.0
		_, _ = fmt.Sscanf(match[2], "%f", &percent)
		fraction := percent / 100
		var reset any
		if match[3] != "" {
			reset = parseACPUsageReset(strings.TrimSpace(match[3]), now)
		}
		label := map[string]string{
			"gemini":         "Gemini",
			"gemini_4_argon": "Gemini 4 Argon",
			"claude_gpt":     "Claude & GPT",
		}[family] + agWindowLabel(window)
		result[key] = fractionQuota(key, fraction, reset, label)
	}
	return result
}

// parseACPUsageReset aceita "2026-12-24 20:33 -03" (formato do agy) e
// devolve a string de data no padrão do painel; nil se não parsear.
func parseACPUsageReset(value string, now time.Time) any {
	parsed, ok := acpNormalizeReset(value, now)
	if !ok {
		return nil
	}
	return usageResetDate(parsed.UTC().Format(time.RFC3339Nano))
}

// acpUsageQuota roda um turno "/usage" no agy e devolve as quotas por família.
func acpUsageQuota(ctx context.Context) (map[string]any, string, error) {
	workspace, err := acpWorkspace()
	if err != nil {
		return nil, "", err
	}
	runCtx, cancel := context.WithTimeout(ctx, acpUsageTurnTimeout)
	defer cancel()
	process, err := startACP(runCtx)
	if err != nil {
		return nil, "", err
	}
	defer process.Close()
	session, err := process.newSession(runCtx, workspace)
	if err != nil {
		return nil, "", err
	}
	defer process.closeSession(context.WithoutCancel(ctx), session.SessionID)
	result, _, err := process.prompt(runCtx, session.SessionID, "/usage", nil)
	if err != nil {
		return nil, "", err
	}
	text, _, _, _ := result.snapshot()
	plan := session.Plan
	return parseACPUsage(text, time.Now()), plan, nil
}

// antigravityACPUsage é a entrada do dispatch de quota do painel.
func (u *UsageContracts) antigravityACPUsage(w http.ResponseWriter, r *http.Request) {
	quotas, plan, err := acpUsageQuota(r.Context())
	if err != nil {
		message := "Antigravity (ACP) error: " + err.Error()
		if acpAuthRequired(err) {
			message = "Antigravity (ACP) is not signed in on this host. Chat will fail until `agy acp --login` is run."
		}
		nodeReply(w, 200, map[string]any{"message": message, "quotas": map[string]any{}})
		return
	}
	if plan == "" {
		plan = "Antigravity"
	}
	if len(quotas) == 0 {
		nodeReply(w, 200, map[string]any{"plan": plan, "message": "Antigravity (ACP) connected. Quota information unavailable.", "quotas": map[string]any{}})
		return
	}
	nodeReply(w, 200, map[string]any{"plan": plan, "quotas": quotas})
}
