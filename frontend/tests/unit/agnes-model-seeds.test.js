import { describe, expect, it } from "vitest";

import agnes from "../../src/catalogs/registry/agnes.js";

// Seeds for Agnes AI. The live catalogue (apihub.agnes-ai.com/v1/models)
// answers 401 without a token, so these ids are a curated starting set and
// passthroughModels still accepts anything the account actually has.

describe("agnes registry model seeds", () => {
  // Categoria = authType + "lista = o que o provedor entrega": com discovery
  // (/api/providers/{id}/models), o registry não carrega lista LLM escrita.
  it("keeps no hardcoded plain LLM ids (catalog comes from the provider)", () => {
    const plain = (agnes.models || []).filter((m) => !m.kind && !m.upstreamModelId && !m.quotaFamily && !m.thinking && !m.thinkingLevels && !m.responsesLite && !m.params && !m.capabilities && !m.rateMultiplier && !m.contextLength);
    expect(plain.map((m) => m.id)).toEqual([]);
  });

  it("gives every model a display name", () => {
    for (const m of agnes.models) {
      expect(typeof m.name, m.id).toBe("string");
      expect(m.name.length, m.id).toBeGreaterThan(0);
    }
  });

  it("keeps passthroughModels so newer ids still work", () => {
    expect(agnes.passthroughModels).toBe(true);
  });

  it("does not claim a modelsFetcher for an endpoint that needs a token", () => {
    // /v1/models returns 401 "Token not provided" without auth, so a public
    // modelsFetcher would just surface an error instead of a list.
    expect(agnes.modelsFetcher).toBeUndefined();
  });

  it("leaves transport untouched", () => {
    expect(agnes.transport.baseUrl).toBe("https://apihub.agnes-ai.com/v1/chat/completions");
    expect(agnes.transport.validateUrl).toBe("https://apihub.agnes-ai.com/v1/models");
  });
});
