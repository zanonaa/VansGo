import { describe, it, expect } from "vitest";
import { getCapabilitiesForModel } from "../../src/catalogs/capabilities.js";
import antigravityRegistry from "../../src/catalogs/registry/antigravity.js";
import geminiRegistry from "../../src/catalogs/registry/gemini.js";
import { MODEL_PRICING } from "../../src/catalogs/pricing.js";

describe("Gemini 3.8 Flash Support & Config", () => {
  it("registers gemini-3.8-flash tiered models in antigravity provider registry", () => {
    const agIds = antigravityRegistry.models.map((m) => m.id);
    expect(agIds).toContain("gemini-3.8-flash-high");
    expect(agIds).toContain("gemini-3.8-flash-medium");
    expect(agIds).toContain("gemini-3.8-flash-low");
    expect(agIds).not.toContain("gemini-3.8-flash");
  });

  // Categoria = authType + "lista = o que o provedor entrega": com discovery
  // (/api/providers/{id}/models), o registry não carrega lista LLM escrita.
  it("keeps no hardcoded plain LLM ids (catalog comes from the provider)", () => {
    const plain = (geminiRegistry.models || []).filter((m) => !m.kind && !m.upstreamModelId && !m.quotaFamily && !m.thinking && !m.thinkingLevels && !m.responsesLite && !m.params && !m.capabilities && !m.rateMultiplier && !m.contextLength);
    expect(plain.map((m) => m.id)).toEqual([]);
  });

  it("resolves capabilities correctly for gemini-3.8 models with official limits", () => {
    const caps = getCapabilitiesForModel("antigravity", "gemini-3.8-flash-high");
    expect(caps.vision).toBe(true);
    expect(caps.reasoning).toBe(true);
    expect(caps.thinkingFormat).toBe("gemini-level");
    expect(caps.contextWindow).toBe(1048576);
    expect(caps.maxOutput).toBe(65536);
  });

  it("defines pricing matching standard Google AI Studio gemini-3.8-flash rate", () => {
    expect(MODEL_PRICING["gemini-3.8-flash"]).toEqual({
      input: 0.75,
      output: 3.75,
      cached: 0.1875,
      reasoning: 3.75,
      cache_creation: 0.75,
    });
    expect(MODEL_PRICING["gemini-3.8-flash-high"]).toEqual(MODEL_PRICING["gemini-3.8-flash"]);
    expect(MODEL_PRICING["gemini-3.8-flash-medium"]).toEqual(MODEL_PRICING["gemini-3.8-flash"]);
    expect(MODEL_PRICING["gemini-3.8-flash-low"]).toEqual(MODEL_PRICING["gemini-3.8-flash"]);
  });
});
