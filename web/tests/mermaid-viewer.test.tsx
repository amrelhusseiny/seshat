import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import MermaidViewer from "@/components/MermaidViewer";
import { MERMAID_VIEW_EVENT, openMermaidDiagram } from "@/lib/mermaid-diagram";
import english from "../src/locales/en.json";

vi.mock("@/utils/i18n", () => ({
  findNearestMatchedLanguage: (language: string) => language || "en",
  useTranslate: () => (key: string, params?: Record<string, unknown>) => {
    const text = key.split(".").reduce<unknown>((node, part) => (node as Record<string, unknown>)?.[part], english);
    return typeof text === "string" ? text.replace(/\{\{(\w+)\}\}/g, (_, name) => String(params?.[name])) : key;
  },
}));

const DIAGRAM_SVG =
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 400" class="pele"><rect width="600" height="400" fill="none"/></svg>';

// jsdom has no pointer capture, and the viewer takes it on every drag so the pointer stays its own.
beforeEach(() => {
  Element.prototype.setPointerCapture = vi.fn();
  Element.prototype.hasPointerCapture = vi.fn(() => true);
  Element.prototype.releasePointerCapture = vi.fn();
});

afterEach(() => {
  for (const method of ["setPointerCapture", "hasPointerCapture", "releasePointerCapture"]) {
    Reflect.deleteProperty(Element.prototype, method);
  }
});

const open = (source = "flowchart LR\n  A --> B") => {
  act(() => openMermaidDiagram({ source, svg: DIAGRAM_SVG }));
};

describe("MermaidViewer", () => {
  it("stays closed until a diagram raises the event", () => {
    render(<MermaidViewer />);

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    open();

    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByText("Mermaid diagram")).toBeInTheDocument();
    expect(screen.getByText("Drag to pan · Scroll to zoom")).toBeInTheDocument();
  });

  it("ignores an event without a drawn diagram", () => {
    render(<MermaidViewer />);

    act(() => {
      window.dispatchEvent(new CustomEvent(MERMAID_VIEW_EVENT, { detail: { source: "", svg: "" } }));
    });

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("zooms in and out from the bar and follows the percentage", () => {
    render(<MermaidViewer />);
    open();

    fireEvent.click(screen.getByRole("button", { name: "Zoom in" }));
    expect(screen.getByText("125%")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Zoom out" }));
    expect(screen.getByText("100%")).toBeInTheDocument();
  });

  it("returns to the fitted view after a zoom", () => {
    render(<MermaidViewer />);
    open();

    fireEvent.click(screen.getByRole("button", { name: "Zoom in" }));
    expect(screen.getByText("125%")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Fit" }));
    expect(screen.getByText("100%")).toBeInTheDocument();
  });

  it("zooms with the keyboard on the diagram surface", () => {
    render(<MermaidViewer />);
    open();

    const surface = screen.getByRole("group", { name: "Mermaid diagram" });
    fireEvent.keyDown(surface, { key: "+" });
    expect(screen.getByText("125%")).toBeInTheDocument();

    fireEvent.keyDown(surface, { key: "0" });
    expect(screen.getByText("100%")).toBeInTheDocument();
  });
});
