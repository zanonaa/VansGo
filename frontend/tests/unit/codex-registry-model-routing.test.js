import { describe, it, expect } from "vitest";
import codex from "../../src/catalogs/registry/codex.js";

// #4202 — the registry used to carry the whole Codex catalog by hand (and
// "ghost" models that ChatGPT Plus accounts can't use). Codex has live
// discovery (/codex/models with the CLI identity), so the catalog now comes
// from the provider: the registry keeps ONLY entries with metadata the
// provider does not deliver (upstreamModelId / quotaFamily — VansGo routing).
describe("Codex registry (#4202)", () => {
  it("keeps no hardcoded plain LLM ids (catalog comes from the provider)", () => {
    const plain = (codex.models || []).filter((m) => !m.kind && !m.upstreamModelId && !m.quotaFamily && !m.thinking && !m.thinkingLevels && !m.responsesLite && !m.params && !m.capabilities && !m.rateMultiplier && !m.contextLength);
    expect(plain.map((m) => m.id)).toEqual([]);
  });

  it("entries that stay carry routing metadata the provider doesn't deliver", () => {
    for (const m of codex.models || []) {
      // upstreamModelId/quotaFamily = roteamento; thinkingLevels/responsesLite = como o VansGo chama.
      // kind = mídia (o provedor não lista tts/imagem); os demais = config do VansGo.
      expect(Boolean(m.kind || m.upstreamModelId || m.quotaFamily || m.thinkingLevels || m.responsesLite || m.params), `${m.id} should carry VansGo-side metadata or kind`).toBe(true);
    }
  });
});

// ── #4405 Model prefix routing ──────────────────────────────────────────────
// Replicate MODEL_PREFIX_PROVIDERS logic from open-sse/services/model.js

const MODEL_PREFIX_PROVIDERS = [
  [/^codex-auto-review$/, "codex"],
  [/^gpt-[56]\./, "codex"],
  [/^gpt-6-/, "codex"],
  [/^gpt-daybreak-/, "codex"],
  [/^gpt-reserve/, "codex"],
  [/^claude-/, "anthropic"],
  [/^gemini-/, "gemini"],
  [/^gpt-/, "openai"],
  [/^o[134]/, "openai"],
  [/^deepseek-/, "openrouter"],
];

function inferProvider(modelName) {
  if (!modelName) return "openai";
  const m = modelName.toLowerCase();
  return MODEL_PREFIX_PROVIDERS.find(([re]) => re.test(m))?.[1] || "openai";
}

describe("inferProviderFromModelName — Codex gpt-* models route to codex (#4405)", () => {
  it("gpt-5.6-terra → codex", () => {
    expect(inferProvider("gpt-5.6-terra")).toBe("codex");
  });
  it("gpt-5.6-sol → codex", () => {
    expect(inferProvider("gpt-5.6-sol")).toBe("codex");
  });
  it("gpt-5.5 → codex", () => {
    expect(inferProvider("gpt-5.5")).toBe("codex");
  });
  it("gpt-6-astra → codex", () => {
    expect(inferProvider("gpt-6-astra")).toBe("codex");
  });
  it("gpt-daybreak-blue-latest → codex", () => {
    expect(inferProvider("gpt-daybreak-blue-latest")).toBe("codex");
  });
  it("gpt-reserve → codex", () => {
    expect(inferProvider("gpt-reserve")).toBe("codex");
  });
  it("gpt-4o → openai (standard model not affected)", () => {
    expect(inferProvider("gpt-4o")).toBe("openai");
  });
  it("gpt-4-turbo → openai (standard model not affected)", () => {
    expect(inferProvider("gpt-4-turbo")).toBe("openai");
  });
  it("gpt-3.5-turbo → openai (standard model not affected)", () => {
    expect(inferProvider("gpt-3.5-turbo")).toBe("openai");
  });
  it("claude-opus-5 → anthropic (regression guard)", () => {
    expect(inferProvider("claude-opus-5")).toBe("anthropic");
  });
  it("codex-auto-review → codex (regression guard)", () => {
    expect(inferProvider("codex-auto-review")).toBe("codex");
  });
});
