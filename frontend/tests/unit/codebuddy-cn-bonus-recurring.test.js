// CodeBuddy CN mixes recurring refill packs with one-shot bonus packs.
// Bonus packs ("Bonus Pack N") must surface recurring:false so the dashboard
// shows "Expires in" instead of implying a monthly refill. The BACKEND tags
// the flag (usage_canonical.go); parseQuotaData only projects it.
import { describe, it, expect } from "vitest";
import { parseQuotaData } from "@/app/(dashboard)/dashboard/usage/components/ProviderLimits/utils.js";

describe("parseQuotaData codebuddy-cn recurring flag", () => {
  it("forwards recurring:false for bonus packs and true for refill packs", () => {
    const data = {
      plan: "CodeBuddy CN",
      quotas: [
        { key: "Monthly", name: "Monthly", kind: "window", used: 6.54, total: 500, remaining: 98.7, resetAt: "2026-07-31T00:00:00Z", recurring: true, unlimited: false },
        { key: "Bonus Pack 1", name: "Bonus Pack 1", kind: "window", used: 12, total: 100, remaining: 88, resetAt: "2026-07-15T00:00:00Z", recurring: false, unlimited: false },
      ],
    };
    const out = parseQuotaData("codebuddy-cn", data);
    const byName = Object.fromEntries(out.map((q) => [q.name, q]));
    expect(byName["Monthly"].recurring).toBe(true);
    expect(byName["Bonus Pack 1"].recurring).toBe(false);
  });

  it("defaults recurring to true when the flag is absent (back-compat)", () => {
    const out = parseQuotaData("codebuddy-cn", { quotas: [{ key: "Monthly", name: "Monthly", used: 0, total: 100, remaining: 100, resetAt: null }] });
    expect(out[0].recurring).toBe(true);
  });
});
