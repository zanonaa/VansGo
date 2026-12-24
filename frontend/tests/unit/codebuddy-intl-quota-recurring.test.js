// codebuddy-intl shares the bonus-pack semantics with codebuddy-cn. With the
// canonical format there is ONE code path, so "matches exactly" is trivially
// true — the test keeps that guarantee explicit.
import { describe, it, expect } from "vitest";
import { parseQuotaData } from "@/app/(dashboard)/dashboard/usage/components/ProviderLimits/utils.js";

describe("parseQuotaData forwards `recurring` for codebuddy-intl (#4362)", () => {
  const quotas = [
    { key: "Monthly", name: "Monthly", kind: "window", used: 1, total: 100, remaining: 99, resetAt: "2026-07-31T00:00:00Z", recurring: true, unlimited: false },
    { key: "Bonus Pack 1", name: "Bonus Pack 1", kind: "window", used: 1, total: 100, remaining: 99, resetAt: "2026-07-15T00:00:00Z", recurring: false, unlimited: false },
  ];
  it("marks a bonus pack as non-recurring, like codebuddy-cn does", () => {
    const intl = parseQuotaData("codebuddy-intl", { quotas });
    expect(intl.find((q) => q.name === "Bonus Pack 1").recurring).toBe(false);
    expect(intl.find((q) => q.name === "Monthly").recurring).toBe(true);
  });
  it("matches codebuddy-cn exactly for the same payload", () => {
    const cn = parseQuotaData("codebuddy-cn", { quotas });
    const intl = parseQuotaData("codebuddy-intl", { quotas });
    expect(intl).toEqual(cn);
  });
});
