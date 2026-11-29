import { describe, expect, it } from "vitest";
import {
  buildMemoSearchCondition,
  caseInsensitivePattern,
  createSearchMatcher,
  isSearchMode,
  javascriptFlags,
  javascriptPattern,
  searchHighlight,
} from "@/lib/search";

describe("search syntax", () => {
  it("only accepts the two searchable modes", () => {
    expect(isSearchMode("text")).toBe(true);
    expect(isSearchMode("regex")).toBe(true);
    expect(isSearchMode("cel")).toBe(false);
    expect(isSearchMode(null)).toBe(false);
  });

  it("matches a whole sentence as one literal phrase", () => {
    expect(buildMemoSearchCondition("text", "  the calendar now has  ")).toBe('content.contains("the calendar now has")');
    expect(buildMemoSearchCondition("text", "")).toBeUndefined();
    expect(buildMemoSearchCondition("text", "   ")).toBeUndefined();
  });

  it("escapes quotes and backslashes in the CEL string literal", () => {
    expect(buildMemoSearchCondition("text", 'a "quote" and a \\ slash')).toBe('content.contains("a \\"quote\\" and a \\\\ slash")');
    expect(buildMemoSearchCondition("regex", "cal\\s+now")).toBe('content.matches("(?i)cal\\\\s+now")');
  });

  it("makes regex case-insensitive unless the pattern already says otherwise", () => {
    expect(caseInsensitivePattern("urgent")).toBe("(?i)urgent");
    expect(caseInsensitivePattern("(?i)urgent")).toBe("(?i)urgent");
    expect(caseInsensitivePattern("(?m)^urgent")).toBe("(?i)(?m)^urgent");
    expect(caseInsensitivePattern("(?-i)urgent")).toBe("(?i)(?-i)urgent");
  });

  it("translates inline flags into the JavaScript flag", () => {
    expect(javascriptPattern("(?i)urgent")).toBe("urgent");
    expect(javascriptPattern("(?im)^ur+gent")).toBe("^ur+gent");
    expect(javascriptPattern("(?-i)urgent")).toBe("urgent");
    expect(javascriptPattern("urgent(?i)plan")).toBe("urgent(?i)plan");
    expect(javascriptFlags("(?i)urgent")).toBe("i");
    expect(javascriptFlags("(?im)^ur+gent")).toBe("im");
    expect(javascriptFlags("(?s)urgent")).toBe("is");
    expect(javascriptFlags("(?-i)urgent")).toBe("");
    expect(javascriptFlags("urgent(?i)plan")).toBe("i");
  });
});

describe("client-side matcher", () => {
  it("matches a phrase, ignoring case", () => {
    const { matcher } = createSearchMatcher("text", "Calendar Now");
    expect(matcher?.test("the calendar now has views")).toBe(true);
    expect(matcher?.test("the calendar has views now")).toBe(false);
  });

  it("matches a regular expression, ignoring case", () => {
    const { matcher } = createSearchMatcher("regex", "cal\\w+");
    expect(matcher?.test("Calendar")).toBe(true);
    expect(matcher?.test("agenda")).toBe(false);
  });

  it("honors a pattern that turns case-insensitivity off", () => {
    expect(createSearchMatcher("regex", "(?-i)urgent").matcher?.test("URGENT")).toBe(false);
    expect(createSearchMatcher("regex", "(?-i)urgent").matcher?.test("urgent")).toBe(true);
  });

  it("reports a pattern JavaScript cannot compile", () => {
    expect(createSearchMatcher("regex", "[unclosed")).toEqual({ error: "invalid-regex" });
    // An inline flag group is CEL syntax; it is stripped before JavaScript sees the pattern.
    expect(createSearchMatcher("regex", "(?i)urgent")).toHaveProperty("matcher");
  });

  it("matches nothing for an empty query", () => {
    const { matcher } = createSearchMatcher("text", "   ");
    expect(matcher?.test("anything")).toBe(false);
  });
});

describe("highlight", () => {
  it("lights up a phrase whole and a regex by its JavaScript source", () => {
    expect(searchHighlight("text", "the calendar now has")).toEqual({ terms: ["the calendar now has"] });
    expect(searchHighlight("regex", "(?i)cal\\w+")).toEqual({ regex: "cal\\w+", flags: "i" });
    expect(searchHighlight("regex", "(?-i)Cal")).toEqual({ regex: "Cal", flags: "" });
    expect(searchHighlight("text", "  ")).toBeUndefined();
  });
});
