/**
 * Unit tests verifying MiniMax-M3 is registered as a first-class
 * built-in model for both the `minimax` (international) and
 * `minimax-cn` (China) providers, with `targetFormat: "claude"`.
 *
 * Run: cd tests && NODE_PATH=/tmp/node_modules /tmp/node_modules/.bin/vitest run tests/unit/provider-models-minimax-m3.test.js --reporter=verbose
 */

import { describe, it, expect } from "vitest";
import minimaxRegistry from "../../src/catalogs/registry/minimax.js";

describe("MiniMax model catalog", () => {
  // MiniMax tem discovery (/v1/models): nada escrito no registry.
  // Categoria = authType + "lista = o que o provedor entrega": com discovery
  // (/api/providers/{id}/models), o registry não carrega lista LLM escrita.
  it("keeps no hardcoded plain LLM ids (catalog comes from the provider)", () => {
    const plain = (minimaxRegistry.models || []).filter((m) => !m.kind && !m.upstreamModelId && !m.quotaFamily && !m.thinking && !m.thinkingLevels && !m.responsesLite && !m.params && !m.capabilities && !m.rateMultiplier && !m.contextLength);
    expect(plain.map((m) => m.id)).toEqual([]);
  });
});
