/**
 * Tests for #4410 — Kiro registry missing claude-opus-5.5 models.
 *
 * Kiro added Claude Opus 5.5 as an experimental preview on 2026-09-22.
 * The model was missing from open-sse/providers/registry/kiro.js and
 * open-sse/providers/capabilities.js.
 *
 * Fix:
 * - Add claude-opus-5.5 / -thinking / -agentic / -thinking-agentic to kiro.js
 * - Add capability entries (vision, reasoning, search, 1M context, adaptive thinking)
 */

import { describe, it, expect } from "vitest";
import { getCapabilitiesForModel } from "../../src/catalogs/capabilities.js";
import kiro from "../../src/catalogs/registry/kiro.js";
import fs from "fs";
import path from "path";

const kiroSrc = fs.readFileSync(
  new URL("../../src/catalogs/registry/kiro.js", import.meta.url),
  "utf-8"
);

describe("Kiro registry — claude-opus-5.5 (#4410)", () => {
  // Kiro tem discovery: a lista de modelos vem do provedor; o registry só
  // carrega o que o provedor não entrega (nada aqui).
  // Categoria = authType + "lista = o que o provedor entrega": com discovery
  // (/api/providers/{id}/models), o registry não carrega lista LLM escrita.
  it("keeps no hardcoded plain LLM ids (catalog comes from the provider)", () => {
    const plain = (kiro.models || []).filter((m) => !m.kind && !m.upstreamModelId && !m.quotaFamily && !m.thinking && !m.thinkingLevels && !m.responsesLite && !m.params && !m.capabilities && !m.rateMultiplier && !m.contextLength);
    expect(plain.map((m) => m.id)).toEqual([]);
  });
});

describe("capabilities — claude-opus-5.5 (#4410)", () => {
  it("claude-opus-5.5 has vision:true", () => {
    const caps = getCapabilitiesForModel("kiro", "claude-opus-5.5");
    expect(caps.vision).toBe(true);
  });

  it("claude-opus-5.5 has reasoning:true", () => {
    const caps = getCapabilitiesForModel("kiro", "claude-opus-5.5");
    expect(caps.reasoning).toBe(true);
  });

  it("claude-opus-5.5 has contextWindow 1M", () => {
    const caps = getCapabilitiesForModel("kiro", "claude-opus-5.5");
    expect(caps.contextWindow).toBe(1000000);
  });

  it("claude-opus-5.5 has maxOutput 128000", () => {
    const caps = getCapabilitiesForModel("kiro", "claude-opus-5.5");
    expect(caps.maxOutput).toBe(128000);
  });

  it("claude-opus-5.5-thinking has same capabilities", () => {
    const caps = getCapabilitiesForModel("kiro", "claude-opus-5.5-thinking");
    expect(caps.vision).toBe(true);
    expect(caps.reasoning).toBe(true);
    expect(caps.contextWindow).toBe(1000000);
  });

  it("claude-opus-5 still has 1M context (regression guard)", () => {
    const caps = getCapabilitiesForModel("kiro", "claude-opus-5");
    expect(caps.contextWindow).toBe(1000000);
  });
});