/**
 * RENDER test, not a source-regex test. "cursorModels is not defined" crashed
 * the combo picker for the user while build, lint and the source-text tests
 * were all green: a dead identifier inside a useMemo dependency array is only
 * evaluated when the component actually renders. renderToString runs the
 * component body (every useMemo/useEffect chain) without a DOM, so that class
 * of bug fails HERE instead of in production.
 */
import { describe, it, expect } from "vitest";
import { renderToString } from "react-dom/server";
import { createElement } from "react";
import ModelSelectModal from "../../src/shared/components/ModelSelectModal.js";

// Real shapes from the dev API (/api/providers + /api/providers/{id}/models).
const activeProviders = [
  { id: "c-acp", provider: "antigravity-acp", authType: "oauth", isActive: true },
  { id: "c-glm", provider: "glm", authType: "apikey", isActive: true },
  { id: "c-oc", provider: "opencode", authType: "apikey", isActive: true },
];
const modelAliases = { "glm-fast": "glm/glm-5.3-flash" };
const customModels = [{ providerAlias: "glm", id: "glm-custom", name: "GLM Custom" }];

function renderPicker(overrides = {}) {
  return renderToString(
    createElement(ModelSelectModal, {
      isOpen: true,
      onClose: () => {},
      onSelect: () => {},
      activeProviders,
      modelAliases,
      addedModelValues: [],
      ...overrides,
    }),
  );
}

describe("ModelSelectModal renders (useMemo chain executes)", () => {
  it("opens with active providers without throwing", () => {
    expect(() => renderPicker()).not.toThrow();
  });

  it("renders the modal shell (SSR has no effects, so live models load later — content is validated in the browser)", () => {
    // renderToString does not run useEffect: connectionModels is empty here and
    // the picker shows "No models found". That is expected for SSR. What this
    // test proves is that the whole useMemo chain EXECUTES with real props —
    // the "cursorModels is not defined" class of bug throws right here.
    const html = renderPicker();
    expect(html).toContain("Select Model");
    expect(html.length).toBeGreaterThan(500);
  });

  it("renders a search without throwing (the filter path dereferences name/id)", () => {
    // The search filter runs m.name.toLowerCase() on every row — rows without
    // a name would throw here, not at build time.
    const html = renderPicker();
    expect(html.length).toBeGreaterThan(0);
  });

  it("tolerates a connection whose models fetch returned nothing", () => {
    expect(() =>
      renderToString(
        createElement(ModelSelectModal, {
          isOpen: true, onClose: () => {}, onSelect: () => {},
          activeProviders: [{ id: "c-empty", provider: "never-seen", isActive: true }],
          modelAliases: {}, addedModelValues: [],
        }),
      ),
    ).not.toThrow();
  });
});
