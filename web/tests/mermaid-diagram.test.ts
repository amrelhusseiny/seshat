import { afterEach, describe, expect, it, vi } from "vitest";
import { buildMermaidFigure, MERMAID_VIEW_EVENT } from "@/lib/mermaid-diagram";

const SVG = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100"><text>Browser</text></svg>';

const mount = (source = "flowchart LR\n  A --> B") => {
  const figure = buildMermaidFigure(source, SVG, "Expand diagram");
  document.body.append(figure);
  return figure;
};

afterEach(() => {
  document.body.replaceChildren();
});

describe("buildMermaidFigure", () => {
  it("puts the drawn diagram in a figure, not in a code block", () => {
    const figure = mount();

    expect(figure.classList.contains("mermaid-figure")).toBe(true);
    expect(figure.querySelector("svg")).not.toBeNull();
    expect(figure.querySelector("pre")).toBeNull();
  });

  it("offers one labelled key that opens the full-screen viewer", () => {
    const figure = mount();
    const expand = figure.querySelector("button");

    expect(expand).not.toBeNull();
    expect(expand).toHaveTextContent("Expand diagram");
    expect(expand).toHaveAccessibleName("Expand diagram");
    expect(expand?.type).toBe("button");
  });

  it("hands the source and the SVG to the viewer without toggling the block", () => {
    const figure = mount("flowchart LR\n  A --> B");
    const expand = figure.querySelector("button") as HTMLButtonElement;
    const listener = vi.fn();
    const parentClick = vi.fn();
    figure.parentElement?.addEventListener("click", parentClick);
    window.addEventListener(MERMAID_VIEW_EVENT, listener);

    expand.click();

    expect(listener).toHaveBeenCalledTimes(1);
    const detail = (listener.mock.calls[0][0] as CustomEvent).detail;
    expect(detail).toEqual({ source: "flowchart LR\n  A --> B", svg: SVG });
    // The editor toggles a block into source mode when a click reaches it.
    expect(parentClick).not.toHaveBeenCalled();

    window.removeEventListener(MERMAID_VIEW_EVENT, listener);
  });

  it("still opens from the clone the editor inserts into the page", () => {
    // The editor caches a view by source and inserts a clone, which drops listeners;
    // the key has to work from the attributes alone.
    const clone = mount().cloneNode(true) as HTMLElement;
    document.body.replaceChildren(clone);
    const listener = vi.fn();
    window.addEventListener(MERMAID_VIEW_EVENT, listener);

    clone.querySelector("button")?.click();

    expect(listener).toHaveBeenCalledTimes(1);
    expect((listener.mock.calls[0][0] as CustomEvent).detail).toEqual({
      source: "flowchart LR\n  A --> B",
      svg: SVG,
    });

    window.removeEventListener(MERMAID_VIEW_EVENT, listener);
  });
});
