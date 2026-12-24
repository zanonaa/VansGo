/**
 * Tests for two independent frontend/capabilities fixes:
 *
 * #4293 — deepseek-v4-1-flash (hyphen) has vision=false
 *   Kenari exposes the model under the ID "deepseek-v4-1-flash" (dash instead
 *   of dot).  The capabilities table only had "deepseek-v4.1-flash" (dot), so
 *   the hyphenated variant fell through to the generic *deepseek* pattern which
 *   has vision:false.  Fix: add "deepseek-v4-1-flash" as an alias with the same
 *   vision:true entry.
 *
 * #4244 — Zed missing from the combo picker (and the real fix)
 *   Zed was missing because the picker only fetched live catalogs for a
 *   hardcoded list of provider names (["cursor","cline","clinepass"]) with one
 *   hook per name. Adding "zed" to the list "fixed" it — until the next
 *   provider (antigravity-acp) hit the same wall twice. The real fix: the
 *   picker asks EVERY active connection for its models
 *   (/api/providers/{id}/models) and no longer knows provider names.
 */

import { describe, it, expect, beforeAll } from "vitest";
import { getCapabilitiesForModel } from "../../src/catalogs/capabilities.js";

// ── #4293 deepseek-v4-1-flash vision capability ───────────────────────────

describe("deepseek-v4-1-flash capabilities (#4293)", () => {
  it("reports vision:true for the hyphenated deepseek-v4-1-flash id (Kenari variant)", () => {
    // Any provider that uses the hyphenated id should get vision:true
    const caps = getCapabilitiesForModel("kenari", "deepseek-v4-1-flash");
    expect(caps.vision).toBe(true);
  });

  it("still reports vision:true for the dotted deepseek-v4.1-flash id", () => {
    const caps = getCapabilitiesForModel("ollama", "deepseek-v4.1-flash");
    expect(caps.vision).toBe(true);
  });

  it("still reports reasoning:true for deepseek-v4-1-flash", () => {
    const caps = getCapabilitiesForModel("kenari", "deepseek-v4-1-flash");
    expect(caps.reasoning).toBe(true);
  });

  it("reports the correct contextWindow (1M) for deepseek-v4-1-flash", () => {
    const caps = getCapabilitiesForModel("kenari", "deepseek-v4-1-flash");
    expect(caps.contextWindow).toBe(1000000);
  });
});

// ── #4244 LIVE_CATALOG_PROVIDERS includes zed ────────────────────────────
// ModelSelectModal.js is JSX so we cannot import it in Vitest without a
// JSX transform.  Read the source text and verify the constant definition
// directly — this is reliable and does not require a full React setup.

import fs from "fs";
import path from "path";

describe("ModelSelectModal: models come from every active connection (#4244)", () => {
  let src;
  beforeAll(() => {
    const fileUrl = new URL("../../src/shared/components/ModelSelectModal.js", import.meta.url);
    src = fs.readFileSync(fileUrl, "utf-8");
  });

  it("has no hardcoded list of providers with live catalog", () => {
    // The list was the bug: a provider only showed up if someone remembered
    // to add its name here AND wire a hook AND a ternary. Gone.
    expect(src).not.toMatch(/LIVE_CATALOG_PROVIDERS/);
    expect(src).not.toMatch(/providerId === "(cursor|cline|clinepass|zed|antigravity-acp)"/);
  });

  it("asks every active connection for its models via /api/providers/{id}/models", () => {
    expect(src).includes("fetch(`/api/providers/${connectionId}/models`");
    // The hook is driven by the active connections, not by provider names.
    expect(src).toMatch(/useConnectionModels\(isOpen, activeProviders\)/);
  });

  it("resolves a provider's models from all of its connections, deduped by id", () => {
    expect(src).toMatch(/const providerLiveModels = \(providerId\) =>/);
    expect(src).toMatch(/\.filter\(\(p\) => p\.provider === providerId\)/);
    expect(src).toMatch(/connectionModels\[p\.id\]/);
  });

  it("uses that same source in the passthrough branch (zed, antigravity-acp…)", () => {
    const passthrough = src.slice(src.indexOf("if (providerInfo.passthroughModels)"));
    expect(passthrough).toMatch(/providerLiveModels\(providerId\)/);
  });

  it("keeps the registry only as fallback when nothing came from the provider", () => {
    expect(src).toMatch(/liveModels\.length > 0\s*\? liveModels\s*: getModelsByProviderId\(providerId\)/);
  });
});