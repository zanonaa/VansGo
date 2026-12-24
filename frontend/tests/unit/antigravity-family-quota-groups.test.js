// Antigravity family quota groups (agy-style): the usage endpoint returns
// family windows keyed `<family>_<window>` (session = 5h, weekly) alongside
// per-model rows; the dashboard must render them as grouped bars, not as flat
// table rows mixed with the ~37 models.
import { describe, it, expect } from "vitest";
import {
  parseQuotaData,
  splitAntigravityFamilyQuotas,
  isMultiModelProvider,
  getModelOptionsForProvider,
} from "@/app/(dashboard)/dashboard/usage/components/ProviderLimits/utils.js";

const FAMILY_WINDOWS = [
    { key: "gemini_session", name: "Gemini (5h)", kind: "window", used: 22, total: 1000, remaining: 97.787046, resetAt: "2026-11-25T21:41:41.000Z", recurring: true, unlimited: false },
    { key: "gemini_weekly", name: "Gemini (Weekly)", kind: "window", used: 14, total: 1000, remaining: 98.56726, resetAt: "2026-12-02T11:41:41.000Z", recurring: true, unlimited: false },
    { key: "claude_gpt_session", name: "Claude & GPT (5h)", kind: "window", used: 0, total: 0, remaining: 100, resetAt: null, recurring: true, unlimited: true },
    { key: "claude_gpt_weekly", name: "Claude & GPT (Weekly)", kind: "window", used: 0, total: 1000, remaining: 99.99257, resetAt: "2026-12-02T14:24:23.000Z", recurring: true, unlimited: false }
  ];

const PER_MODEL = [
  { key: "gemini-2.5-flash", name: "gemini-2.5-flash", kind: "window", used: 22, total: 1000, remaining: 97.787046, resetAt: "2026-11-25T21:41:41.000Z", recurring: true, unlimited: false },
  { key: "claude-opus-5-5-high", name: "claude-opus-5-5-high", kind: "window", used: 3, total: 1000, remaining: 99.7, resetAt: "2026-12-02T14:24:23.000Z", recurring: true, unlimited: false }
];

describe("antigravity family quota groups", () => {
  it("parseQuotaData keeps family windows and forwards the unlimited flag", () => {
    const parsed = parseQuotaData("antigravity", {
      plan: "Free",
      quotas: [...FAMILY_WINDOWS, ...PER_MODEL],
    });

    const geminiSession = parsed.find((q) => q.modelKey === "gemini_session");
    expect(geminiSession).toBeDefined();
    expect(geminiSession.name).toBe("Gemini (5h)");
    expect(geminiSession.unlimited).toBe(false);

    const claudeGptSession = parsed.find(
      (q) => q.modelKey === "claude_gpt_session",
    );
    expect(claudeGptSession.unlimited).toBe(true);

    // Per-model rows keep the catalog ordering intact
    expect(parsed.find((q) => q.modelKey === "gemini-2.5-flash")).toBeDefined();
  });

  it("splitAntigravityFamilyQuotas groups windows per family and keeps models apart", () => {
    const parsed = parseQuotaData("antigravity", {
      plan: "Free",
      quotas: [...FAMILY_WINDOWS, ...PER_MODEL],
    });
    const { groups, models } = splitAntigravityFamilyQuotas(parsed);

    expect(groups.map((g) => g.id)).toEqual(["gemini", "claude_gpt"]);
    expect(groups[0].label).toBe("Gemini");
    expect(groups[1].label).toBe("Claude & GPT");

    expect(groups[0].session.modelKey).toBe("gemini_session");
    expect(groups[0].weekly.modelKey).toBe("gemini_weekly");
    expect(groups[1].session.unlimited).toBe(true);
    expect(groups[1].weekly.modelKey).toBe("claude_gpt_weekly");

    // Per-model rows are untouched by the split
    expect(models.every((q) => !/_(session|weekly)$/.test(q.modelKey))).toBe(
      true,
    );
    expect(
      models.find((q) => q.modelKey === "gemini-2.5-flash"),
    ).toBeDefined();
  });

  it("handles Ultra's gemini_4_argon family and unknown future families", () => {
    const parsed = parseQuotaData("antigravity", {
      plan: "Ultra",
      quotas: [
        { key: "gemini_4_argon_session", name: "Gemini 4 Argon (5h)", kind: "window", used: 5, total: 1000, remaining: 99.5, resetAt: null, recurring: true, unlimited: false },
        { key: "gemini_4_argon_weekly", name: "Gemini 4 Argon (Weekly)", kind: "window", used: 9, total: 1000, remaining: 99.1, resetAt: null, recurring: true, unlimited: false },
      ],
    });
    const { groups, models } = splitAntigravityFamilyQuotas(parsed);

    expect(groups).toHaveLength(1);
    expect(groups[0].id).toBe("gemini_4_argon");
    expect(groups[0].label).toBe("Gemini 4 Argon");
    expect(groups[0].session.used).toBe(5);
    expect(groups[0].weekly.used).toBe(9);
    expect(models).toHaveLength(0);
  });

  it("returns empty groups for empty or family-less quota lists", () => {
    expect(splitAntigravityFamilyQuotas([])).toEqual({
      groups: [],
      models: [],
    });

    const { groups, models } =
      splitAntigravityFamilyQuotas(PER_MODEL_ONLY());
    expect(groups).toEqual([]);
    expect(models).toHaveLength(2);
  });

  it("tolerates null/undefined input", () => {
    expect(splitAntigravityFamilyQuotas(null)).toEqual({
      groups: [],
      models: [],
    });
    expect(splitAntigravityFamilyQuotas(undefined)).toEqual({
      groups: [],
      models: [],
    });
  });

  it("keeps antigravity out of the per-model filter (groups-only card)", () => {
    // Regression guard: antigravity renders agy-style groups only, so it must
    // not appear in the filter dropdown (that would leave its card empty).
    expect(isMultiModelProvider("antigravity")).toBe(false);
    expect(getModelOptionsForProvider("antigravity")).toEqual([]);
    // gemini-cli still has per-model rows and keeps the filter.
    expect(isMultiModelProvider("gemini-cli")).toBe(true);
  });
});

function PER_MODEL_ONLY() {
  return Object.entries(PER_MODEL).map(([modelKey, quota]) => ({
    name: modelKey,
    modelKey,
    used: quota.used,
    total: quota.total,
    resetAt: quota.resetAt || null,
    remainingPercentage: quota.remainingPercentage,
    unlimited: quota.unlimited === true,
  }));
}
