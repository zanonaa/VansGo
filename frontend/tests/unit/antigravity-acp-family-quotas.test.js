/**
 * Quota do antigravity-acp no tracker: o backend entrega quotas como mapa
 * {"gemini_weekly": {...}} (mesmo shape do antigravity HTTP). O tracker
 * agrupa por família via parseQuotaData → splitAntigravityFamilyQuotas.
 *
 * Regressão: parseQuotaData tinha um switch por nome sem "antigravity-acp",
 * que caía no default SEM modelKey/displayName — o card aparecia vazio.
 * Agora o default repassa esses campos: qualquer provider com quotas
 * "<family>_<session|weekly>" agrupa, sem case por nome.
 */
import { describe, it, expect } from "vitest";
import { parseQuotaData, splitAntigravityFamilyQuotas } from "../../src/app/(dashboard)/dashboard/usage/components/ProviderLimits/utils.js";

// Payload real de /api/usage/{id} no dev (v2.1.149).
const ACP_PAYLOAD = {
  plan: "Google AI Pro",
  quotas: {
    claude_gpt_session: { used: 20, total: 1000, resetAt: "2026-12-24T22:31:00.000Z", remainingPercentage: 98, unlimited: false, displayName: "Claude & GPT (Session)" },
    claude_gpt_weekly: { used: 10, total: 1000, resetAt: "2026-12-31T17:31:00.000Z", remainingPercentage: 99, unlimited: false, displayName: "Claude & GPT (Weekly)" },
    gemini_session: { used: 20, total: 1000, resetAt: "2026-12-24T21:52:00.000Z", remainingPercentage: 98, unlimited: false, displayName: "Gemini (Session)" },
    gemini_weekly: { used: 70, total: 1000, resetAt: "2026-12-24T23:33:00.000Z", remainingPercentage: 93, unlimited: false, displayName: "Gemini (Weekly)" },
  },
};

describe("antigravity-acp quota → family groups (regression: empty card)", () => {
  it("parseQuotaData keeps modelKey + displayName for a provider without a named case", () => {
    const rows = parseQuotaData("antigravity-acp", ACP_PAYLOAD);
    expect(rows).toHaveLength(4);
    for (const row of rows) {
      expect(row.modelKey).toMatch(/_(session|weekly)$/);
      expect(row.displayName ?? row.name).toBeTruthy();
    }
    expect(rows.find((r) => r.modelKey === "gemini_weekly").name).toBe("Gemini (Weekly)");
  });

  it("splits into the 4 windows: Gemini × (5h, 7d) and Claude&GPT × (5h, 7d)", () => {
    const { groups, models } = splitAntigravityFamilyQuotas(parseQuotaData("antigravity-acp", ACP_PAYLOAD));
    expect(models).toEqual([]);
    expect(groups.map((g) => g.id).sort()).toEqual(["claude_gpt", "gemini"]);
    for (const g of groups) {
      expect(g.session, `${g.id} 5h`).toBeTruthy();
      expect(g.weekly, `${g.id} 7d`).toBeTruthy();
    }
    const gemini = groups.find((g) => g.id === "gemini");
    expect(gemini.weekly.remainingPercentage).toBe(93);
    expect(gemini.session.resetAt).toBe("2026-12-24T21:52:00.000Z");
  });

  it("same result as the antigravity HTTP provider (one code path, no name branch)", () => {
    const viaHttp = splitAntigravityFamilyQuotas(parseQuotaData("antigravity", ACP_PAYLOAD));
    const viaAcp = splitAntigravityFamilyQuotas(parseQuotaData("antigravity-acp", ACP_PAYLOAD));
    expect(viaAcp.groups.map((g) => ({ id: g.id, s: g.session?.modelKey, w: g.weekly?.modelKey })))
      .toEqual(viaHttp.groups.map((g) => ({ id: g.id, s: g.session?.modelKey, w: g.weekly?.modelKey })));
  });

  it("a provider with plain (non family) quotas keeps the table shape — no fake groups", () => {
    const rows = parseQuotaData("never-seen", { quotas: { credits: { used: 1, total: 10 } } });
    expect(rows).toHaveLength(1);
    expect(splitAntigravityFamilyQuotas(rows).groups).toEqual([]);
  });
});
