import { describe, it, expect } from "vitest";
import { parseQuotaData } from "@/app/(dashboard)/dashboard/usage/components/ProviderLimits/utils.js";

// Codex Spark (#3431): the backend resolves keys like spark_session into the
// display names ("Spark (5h)") and the canonical row; the frontend projects.
describe("Codex Spark Quota Tracking (#3431)", () => {
  it("projects spark_session and spark_weekly rows with their display names", () => {
    const mockCodexUsage = {
      plan: "team",
      quotas: [
        { key: "session", name: "5h", kind: "window", used: 20, total: 100, remaining: 80, resetAt: "2026-08-22T05:00:00.000Z", recurring: true, unlimited: false },
        { key: "weekly", name: "Weekly", kind: "window", used: 40, total: 100, remaining: 60, resetAt: "2026-08-28T05:00:00.000Z", recurring: true, unlimited: false },
        { key: "review_session", name: "Review (5h)", kind: "window", used: 0, total: 100, remaining: 100, resetAt: "2026-08-22T05:00:00.000Z", recurring: true, unlimited: false },
        { key: "spark_session", name: "Spark (5h)", kind: "window", used: 12, total: 100, remaining: 88, resetAt: "2026-08-22T05:00:00.000Z", recurring: true, unlimited: false },
        { key: "spark_weekly", name: "Spark (Weekly)", kind: "window", used: 25, total: 100, remaining: 75, resetAt: "2026-08-28T05:00:00.000Z", recurring: true, unlimited: false },
      ],
    };
    const parsed = parseQuotaData("codex", mockCodexUsage);
    const sparkSession = parsed.find((q) => q.name === "Spark (5h)");
    const sparkWeekly = parsed.find((q) => q.name === "Spark (Weekly)");
    expect(sparkSession).toBeDefined();
    expect(sparkSession.used).toBe(12);
    expect(sparkSession.remaining).toBe(88);
    expect(sparkWeekly).toBeDefined();
    expect(sparkWeekly.used).toBe(25);
    expect(sparkWeekly.remaining).toBe(75);
    expect(parsed.find((q) => q.name === "5h").remaining).toBe(80);
    expect(parsed.find((q) => q.name === "Weekly").remaining).toBe(60);
  });
});
