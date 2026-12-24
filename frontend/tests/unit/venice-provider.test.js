import { describe, expect, it } from "vitest";

import REGISTRY from "../../src/catalogs/registry/index.js";
import { PROVIDERS, PROVIDER_MODELS } from "../../src/catalogs/index.js";

describe("Venice AI provider", () => {
  const venice = REGISTRY.find((e) => e.id === "venice");

  it("is registered as an OpenAI-compatible apikey provider", () => {
    expect(venice).toBeDefined();
    expect(venice.category).toBe("apikey");
    expect(venice.transport.baseUrl).toBe("https://api.venice.ai/api/v1/chat/completions");
    expect(venice.alias).toBe("venice");
    expect(venice.aliases).toContain("vn");
  });

  it("enables dynamic model discovery and passthrough", () => {
    expect(venice.passthroughModels).toBe(true);
    expect(venice.modelsFetcher).toMatchObject({
      url: "https://api.venice.ai/api/v1/models",
      type: "openai",
    });
  });

  it("builds into the runtime PROVIDERS map with the openai format default", () => {
    expect(PROVIDERS.venice).toBeDefined();
    expect(PROVIDERS.venice.format).toBe("openai");
    expect(PROVIDERS.venice.baseUrl).toBe("https://api.venice.ai/api/v1/chat/completions");
  });

  // Categoria = authType + "lista = o que o provedor entrega": com discovery
  // (/api/providers/{id}/models), o registry não carrega lista LLM escrita.
  it("keeps no hardcoded plain LLM ids (catalog comes from the provider)", () => {
    const plain = ((REGISTRY.find((r) => r.id === "venice") || {}).models || []).filter((m) => !m.kind && !m.upstreamModelId && !m.quotaFamily && !m.thinking && !m.thinkingLevels && !m.responsesLite && !m.params && !m.capabilities && !m.rateMultiplier && !m.contextLength);
    expect(plain.map((m) => m.id)).toEqual([]);
  });

  it("keeps every registry id unique after adding venice", () => {
    const ids = REGISTRY.map((e) => e.id);
    expect(new Set(ids).size).toBe(ids.length);
  });
});
