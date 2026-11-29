import { render, waitFor } from "@testing-library/react";
import { useRef } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SEARCH_MATCH_HIGHLIGHT_NAME, useSearchMatchHighlight } from "@/components/MemoEditor/view/useSearchMatchHighlight";
import type { SearchHighlight } from "@/lib/search";

// jsdom has no CSS Custom Highlight API; a Set-backed Highlight and a Map registry are
// exactly the surface the hook uses (add/delete on the highlight, get/set on the registry).
class HighlightStub extends Set<Range> {}

const registry = new Map<string, HighlightStub>();

const paintedRanges = (): string[] => {
  const highlight = registry.get(SEARCH_MATCH_HIGHLIGHT_NAME);
  return highlight ? Array.from(highlight, (range) => range.toString()) : [];
};

const Body = ({ highlight, html }: { highlight: SearchHighlight; html: string }) => {
  const ref = useRef<HTMLDivElement>(null);
  useSearchMatchHighlight(ref, highlight);
  return <div ref={ref} dangerouslySetInnerHTML={{ __html: html }} />;
};

describe("useSearchMatchHighlight", () => {
  beforeEach(() => {
    registry.clear();
    vi.stubGlobal("Highlight", HighlightStub);
    vi.stubGlobal("CSS", { highlights: registry });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("registers one shared highlight and paints every case-folded hit as a range", () => {
    render(<Body highlight={{ terms: ["memo"] }} html="<p>A <em>Memo</em> about memos.</p>" />);

    expect(registry.has(SEARCH_MATCH_HIGHLIGHT_NAME)).toBe(true);
    expect(paintedRanges()).toEqual(["Memo", "memo"]);
  });

  it("paints the whole phrase, not its separate words", () => {
    render(<Body highlight={{ terms: ["calendar now"] }} html="<p>the calendar now has views; the calendar moved</p>" />);

    expect(paintedRanges()).toEqual(["calendar now"]);
  });

  it("paints every regex match, ignoring case", () => {
    render(<Body highlight={{ regex: "cal\\w+" }} html="<p>Calendar, calendar and the cal.</p>" />);

    expect(paintedRanges()).toEqual(["Calendar", "calendar"]);
  });

  it("respects a pattern that asked for exact case", () => {
    render(<Body highlight={{ regex: "cal", flags: "" }} html="<p>Calendar and cal.</p>" />);

    expect(paintedRanges()).toEqual(["cal"]);
  });

  it("paints nothing for a pattern JavaScript rejects", () => {
    render(<Body highlight={{ regex: "(?i)[unclosed" }} html="<p>memo</p>" />);

    expect(registry.has(SEARCH_MATCH_HIGHLIGHT_NAME)).toBe(false);
  });

  it("leaves math and SVG subtrees alone", () => {
    render(<Body highlight={{ terms: ["x"] }} html='<p>x<span class="katex">x</span><svg><text>x</text></svg></p>' />);

    expect(paintedRanges()).toEqual(["x"]);
  });

  it("does nothing without a search", () => {
    render(<Body highlight={{}} html="<p>memo</p>" />);

    expect(registry.has(SEARCH_MATCH_HIGHLIGHT_NAME)).toBe(false);
  });

  it("rebuilds the ranges after the subtree changes", async () => {
    const { container } = render(<Body highlight={{ terms: ["memo"] }} html="<p>loading</p>" />);
    expect(paintedRanges()).toEqual([]);

    // Simulates an async renderer (code highlighting, a lazy link card) replacing content later.
    container.querySelector("p")!.textContent = "memo, then memo";

    await waitFor(() => expect(paintedRanges()).toEqual(["memo", "memo"]));
  });

  it("follows the search as the highlight changes and removes its ranges on unmount", async () => {
    const { rerender, unmount } = render(<Body highlight={{ terms: ["alpha"] }} html="<p>alpha bravo</p>" />);
    expect(paintedRanges()).toEqual(["alpha"]);

    rerender(<Body highlight={{ terms: ["bravo"] }} html="<p>alpha bravo</p>" />);
    expect(paintedRanges()).toEqual(["bravo"]);

    unmount();
    expect(paintedRanges()).toEqual([]);
  });

  it("switches between a phrase and a pattern without leaving stale ranges", () => {
    const { rerender } = render(<Body highlight={{ terms: ["alpha"] }} html="<p>alpha bravo</p>" />);
    expect(paintedRanges()).toEqual(["alpha"]);

    rerender(<Body highlight={{ regex: "br\\w+" }} html="<p>alpha bravo</p>" />);
    expect(paintedRanges()).toEqual(["bravo"]);
  });

  it("only removes its own ranges when several bodies share the highlight", () => {
    const first = render(<Body highlight={{ terms: ["memo"] }} html="<p>first memo</p>" />);
    render(<Body highlight={{ terms: ["memo"] }} html="<p>second memo</p>" />);
    expect(paintedRanges()).toHaveLength(2);

    first.unmount();
    expect(paintedRanges()).toHaveLength(1);
  });

  it("is a no-op where the browser lacks the API", () => {
    vi.stubGlobal("CSS", {});

    expect(() => render(<Body highlight={{ terms: ["memo"] }} html="<p>memo</p>" />)).not.toThrow();
    expect(registry.size).toBe(0);
  });
});
