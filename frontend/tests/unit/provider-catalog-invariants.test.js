import { describe, expect, it } from "vitest";
import fs from "fs";
import REGISTRY from "../../src/catalogs/registry/index.js";
import { authModesOf } from "../../src/shared/constants/providers.js";

const REQUIRED_ALIASES = ["gitlab", "mmf"];
const PROTECTED = {kimchi: {
    category: "apikey",
    authType: "apikey",
    hasOAuth: true,
    authModes: ["apikey", "oauth"],
    serviceKinds: ["llm", "webSearch"],
  },nvidia: {
    category: "apikey",
    authType: "apikey",
    authModes: ["apikey"],
    serviceKinds: ["llm", "embedding"],
  },agentrouter: {
    category: "apikey",
    authType: "apikey",
    hasOAuth: false,
    authModes: ["apikey"],
    serviceKinds: ["llm"],
  },claude: {
    category: "oauth",
    alias: "cc",
    uiAlias: "cc",
  },kiro: {
    category: "apikey",
    alias: "kr",
    uiAlias: "kr",
  },sambanova: {
    category: "apikey",
    authType: "apikey",
  },
};

function lookupTokens(entry) {
  return [entry.id, entry.alias, ...(entry.aliases || []), entry.uiAlias].filter(Boolean);
}

function modelKinds(entry, model) {
  if (model.kind) return [model.kind];
  return entry.serviceKinds?.length ? entry.serviceKinds.filter((kind) => kind === "llm") : ["llm"];
}

// authModesOf é a função de produção (providers.js) — o teste usa a mesma,
// não uma cópia. authModes explícito > noAuth > authType/hasOAuth/category oauth.
function deriveCategory(modes = []) {
  const m = new Set(modes);
  if (m.size === 1 && m.has("acp")) return "acp";
  if (m.size === 1 && m.has("none")) return "noauth";
  if (m.size === 1 && m.has("oauth")) return "oauth";
  return "apikey";
}

const discoveryProviders = new Set(Object.keys(JSON.parse(fs.readFileSync(new URL("../../../backend/internal/providers/discovery.json", import.meta.url), "utf-8"))).concat(["antigravity", "antigravity-acp"]));

describe("provider catalog invariants", () => {
  it("has no duplicate model IDs within a provider and service kind", () => {
    const seen = new Map();
    const duplicates = [];

    for (const entry of REGISTRY) {
      for (const model of entry.models || []) {
        for (const kind of modelKinds(entry, model)) {
          const key = `${entry.id}:${kind}:${model.id}`;
          if (seen.has(key)) duplicates.push(key);
          seen.set(key, true);
        }
      }
    }

    expect(duplicates).toEqual([]);
  });

  it("resolves required provider aliases", () => {
    for (const alias of REQUIRED_ALIASES) {
      expect(REGISTRY.some((entry) => lookupTokens(entry).includes(alias)), alias).toBe(true);
    }
  });

  it("preserves protected provider categories and auth (configuration, not model lists)", () => {
    for (const [id, expected] of Object.entries(PROTECTED)) {
      const entry = REGISTRY.find((candidate) => candidate.id === id);
      expect(entry, `${id}: registry entry`).toBeDefined();
      // Categoria = authType (#63): derivada de authModes, não escrita à mão.
      expect(entry.category, `${id}: category derives from authModes`).toBe(deriveCategory(authModesOf(entry)));
      if (expected.authType) expect(entry.authType, `${id}: authType`).toBe(expected.authType);
      if (expected.hasOAuth !== undefined) expect(entry.hasOAuth, `${id}: hasOAuth`).toBe(expected.hasOAuth);
      if (expected.authModes) expect(entry.authModes, `${id}: authModes`).toEqual(expected.authModes);
      if (expected.serviceKinds) expect(entry.serviceKinds, `${id}: serviceKinds`).toEqual(expected.serviceKinds);
      if (expected.alias) expect(entry.alias, `${id}: alias`).toBe(expected.alias);
      if (expected.uiAlias) expect(entry.uiAlias, `${id}: uiAlias`).toBe(expected.uiAlias);
    }
  });

});

export { modelKinds };
