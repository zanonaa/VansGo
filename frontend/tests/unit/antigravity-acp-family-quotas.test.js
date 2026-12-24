/**
 * Quota do antigravity-acp no tracker. O backend entrega o formato CANÔNICO
 * (array de {key,name,kind,used,total,remaining,resetAt}); o frontend só
 * projeta (parseQuotaData) e agrupa por família (splitAntigravityFamilyQuotas).
 *
 * Regressão histórica: parseQuotaData tinha um switch por nome sem
 * "antigravity-acp", que caía no default sem modelKey/displayName — o card
 * aparecia vazio. Com o formato canônico há um caminho só, sem case por nome.
 */
import { describe, it, expect } from "vitest";
import { parseQuotaData, splitAntigravityFamilyQuotas } from "../../src/app/(dashboard)/dashboard/usage/components/ProviderLimits/utils.js";

// Payload real de /api/usage/{id} no dev (v2.1.149).
const ACP_PAYLOAD = {
  plan: "Google AI Pro",
  // Formato canônico (array) — é isto que /api/usage/{id} entrega.
  quotas: [
    { key: "claude_gpt_session", name: "Claude & GPT (Session)", kind: "window", used: 20, total: 1000, remaining: 98, resetAt: "2026-12-24T22:31:00.000Z", recurring: true, unlimited: false },
    { key: "claude_gpt_weekly", name: "Claude & GPT (Weekly)", kind: "window", used: 10, total: 1000, remaining: 99, resetAt: "2026-12-31T17:31:00.000Z", recurring: true, unlimited: false },
    { key: "gemini_session", name: "Gemini (Session)", kind: "window", used: 20, total: 1000, remaining: 98, resetAt: "2026-12-24T21:52:00.000Z", recurring: true, unlimited: false },
    { key: "gemini_weekly", name: "Gemini (Weekly)", kind: "window", used: 70, total: 1000, remaining: 93, resetAt: "2026-12-24T23:33:00.000Z", recurring: true, unlimited: false },
  ],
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
    expect(gemini.weekly.remaining).toBe(93);
    expect(gemini.session.resetAt).toBe("2026-12-24T21:52:00.000Z");
  });

  it("same result as the antigravity HTTP provider (one code path, no name branch)", () => {
    const viaHttp = splitAntigravityFamilyQuotas(parseQuotaData("antigravity", ACP_PAYLOAD));
    const viaAcp = splitAntigravityFamilyQuotas(parseQuotaData("antigravity-acp", ACP_PAYLOAD));
    expect(viaAcp.groups.map((g) => ({ id: g.id, s: g.session?.modelKey, w: g.weekly?.modelKey })))
      .toEqual(viaHttp.groups.map((g) => ({ id: g.id, s: g.session?.modelKey, w: g.weekly?.modelKey })));
  });

  it("a provider with plain (non family) quotas keeps the table shape — no fake groups", () => {
    const rows = parseQuotaData("never-seen", { quotas: [{ key: "credits", name: "credits", kind: "window", used: 1, total: 10, remaining: 90, resetAt: null }] });
    expect(rows).toHaveLength(1);
    expect(splitAntigravityFamilyQuotas(rows).groups).toEqual([]);
  });
});
