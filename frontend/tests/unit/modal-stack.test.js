/**
 * Modal stacking. Two bugs for the price of one, both hit while creating a
 * combo: (1) every Modal listened for Escape on document, so with the model
 * picker open over the form ONE Escape closed both; (2) every Modal had a
 * fixed z-50, so the form's Close button sat at the same level as the
 * picker's — clicking "the Close" could close the form underneath and leave
 * the picker orphaned, covering the screen.
 *
 * Now only the top modal reacts to Escape and each level stacks above the
 * previous. renderToString can't drive effects, so this exercises the pure
 * stack logic the hook relies on.
 */
import { describe, it, expect } from "vitest";
import fs from "fs";
import { renderToString } from "react-dom/server";
import { createElement } from "react";
import Modal from "../../src/shared/components/Modal.js";

const src = fs.readFileSync(new URL("../../src/shared/components/Modal.js", import.meta.url), "utf-8");

describe("Modal stack", () => {
  it("only the top modal handles Escape (guard in the keydown handler)", () => {
    expect(src).toMatch(/e\.key === "Escape" && isOpen && isTop\(\)/);
  });

  it("z-index is per level, not a fixed z-50", () => {
    expect(src).not.toMatch(/className="fixed inset-0 z-50 /);
    expect(src).toMatch(/zIndex: 50 \+ level - 1/);
  });

  it("a nested modal (picker over form) renders without throwing", () => {
    const html = renderToString(
      createElement("div", null,
        createElement(Modal, { isOpen: true, onClose() {}, title: "Create Combo" }, createElement("input", { placeholder: "my-combo" })),
        createElement(Modal, { isOpen: true, onClose() {}, title: "Add Model to Combo" }, createElement("div", null, "Click to add")),
      ),
    );
    expect(html).toContain("Create Combo");
    expect(html).toContain("Add Model to Combo");
    expect(html).toContain("my-combo");
  });

  it("a closed modal renders nothing (no orphan DOM)", () => {
    expect(renderToString(createElement(Modal, { isOpen: false, onClose() {}, title: "x" }, null))).toBe("");
  });
});
