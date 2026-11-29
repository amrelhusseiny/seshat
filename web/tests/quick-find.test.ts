import { describe, expect, it } from "vitest";
import {
  buildQuickFindFilters,
  buildSearchDestination,
  readQuickFindQuery,
  resolveQuickFindSubmission,
} from "@/components/AppSidebar/QuickFindDialog";
import { type MemoFilter, parseFilterQuery, replaceFiltersByFactor } from "@/contexts/MemoFilterContext";

describe("Quick Find", () => {
  const scopedFilters: MemoFilter[] = [
    { factor: "tagSearch", value: "work" },
    { factor: "displayTime", value: "2026-08-03" },
    { factor: "contentSearch", value: "old" },
  ];

  it.each([
    "content.contains('urgent')",
    'tags.exists(t, t.startsWith("work/"))',
    'content.matches("(?i)urgent")',
    "space == null",
    'content.contains("50%, café & C++")\n || pinned',
  ])("retains CEL verbatim through a navigation URL: %s", (expression) => {
    const submission = resolveQuickFindSubmission("/attachments", expression, scopedFilters, "cel");
    const decoded = parseFilterQuery(new URL(submission.destination!, "https://memos.test").searchParams.get("filter"));
    expect(decoded).toEqual([
      ...scopedFilters.filter((filter) => filter.factor !== "contentSearch"),
      { factor: "celSearch", value: expression },
    ]);
  });

  it("replaces every kind of search without dropping facets", () => {
    const filters: MemoFilter[] = [...scopedFilters, { factor: "celSearch", value: "pinned" }];
    expect(buildQuickFindFilters("has_link", filters, true, "cel")).toEqual([
      ...scopedFilters.slice(0, 2),
      { factor: "celSearch", value: "has_link" },
    ]);
    expect(buildQuickFindFilters("new new", filters, true, "text")).toEqual([
      ...scopedFilters.slice(0, 2),
      { factor: "contentSearch", value: "new new" },
    ]);
    expect(buildQuickFindFilters("new\\s+plan", filters, true, "regex")).toEqual([
      ...scopedFilters.slice(0, 2),
      { factor: "regexSearch", value: "new\\s+plan" },
    ]);
    expect(buildQuickFindFilters(" \n ", filters, true, "cel")).toEqual(scopedFilters.slice(0, 2));
    expect(buildQuickFindFilters(" ", filters, true, "text")).toEqual(scopedFilters.slice(0, 2));
    expect(buildQuickFindFilters(" ", filters, true, "regex")).toEqual(scopedFilters.slice(0, 2));
  });

  it("searches a sentence as one phrase, not as separate words", () => {
    expect(buildQuickFindFilters("the calendar now has", scopedFilters, true, "text")).toEqual([
      { factor: "tagSearch", value: "work" },
      { factor: "displayTime", value: "2026-08-03" },
      { factor: "contentSearch", value: "the calendar now has" },
    ]);
    expect(buildQuickFindFilters("project plan project", [], false, "text")).toEqual([
      { factor: "contentSearch", value: "project plan project" },
    ]);
  });

  it("does not recognize expressions in Text mode", () => {
    expect(buildQuickFindFilters('content.contains("urgent")', [], false, "text")).toEqual([
      { factor: "contentSearch", value: 'content.contains("urgent")' },
    ]);
  });

  it("reads back the query and mode the filters carry", () => {
    expect(readQuickFindQuery([{ factor: "contentSearch", value: "project plan" }])).toEqual({
      query: "project plan",
      mode: "text",
    });
    expect(readQuickFindQuery([{ factor: "regexSearch", value: "cal\\w+" }])).toEqual({ query: "cal\\w+", mode: "regex" });
    expect(readQuickFindQuery([{ factor: "celSearch", value: "pinned" }])).toEqual({ query: "pinned", mode: "cel" });
    expect(readQuickFindQuery([{ factor: "tagSearch", value: "work" }])).toEqual({ query: "", mode: "text" });
  });

  it.each(["/", "/explore"])("keeps scoped filters and stays on %s in view scope", (pathname) => {
    expect(resolveQuickFindSubmission(pathname, "project plan", scopedFilters, "text", "", "view")).toEqual({
      filters: [
        { factor: "tagSearch", value: "work" },
        { factor: "displayTime", value: "2026-08-03" },
        { factor: "contentSearch", value: "project plan" },
      ],
      destination: undefined,
    });
  });

  it("searches Archived as a user collection", () => {
    expect(resolveQuickFindSubmission("/archived", "project", scopedFilters, "text", "", "view")).toEqual({
      filters: [
        { factor: "tagSearch", value: "work" },
        { factor: "displayTime", value: "2026-08-03" },
        { factor: "contentSearch", value: "project" },
      ],
      destination: undefined,
    });
  });

  it("keeps the collection filters when searching from Attachments", () => {
    expect(resolveQuickFindSubmission("/attachments", "project", scopedFilters, "text", "", "view")).toEqual({
      filters: [
        { factor: "tagSearch", value: "work" },
        { factor: "displayTime", value: "2026-08-03" },
        { factor: "contentSearch", value: "project" },
      ],
      destination: "/explore?filter=tagSearch%3Awork%2CdisplayTime%3A2026-08-03%2CcontentSearch%3Aproject",
    });
  });

  it("keeps the collection on a normalized Attachments route", () => {
    expect(resolveQuickFindSubmission("/Attachments/", "project", scopedFilters, "text", "", "view")).toEqual({
      filters: [
        { factor: "tagSearch", value: "work" },
        { factor: "displayTime", value: "2026-08-03" },
        { factor: "contentSearch", value: "project" },
      ],
      destination: "/explore?filter=tagSearch%3Awork%2CdisplayTime%3A2026-08-03%2CcontentSearch%3Aproject",
    });
  });

  it.each(["/inbox", "/setting", "/views", "/about", "/memos/abc", "/memos/shares/token", "/404"])(
    "starts a clean All search from %s",
    (pathname) => {
      expect(resolveQuickFindSubmission(pathname, "project", scopedFilters, "text", "", "view")).toEqual({
        filters: [{ factor: "contentSearch", value: "project" }],
        destination: "/explore?filter=contentSearch%3Aproject",
      });
    },
  );

  it("leaves the collection behind when searching everything", () => {
    expect(resolveQuickFindSubmission("/", "the calendar now has", scopedFilters, "text", "", "everything")).toEqual({
      filters: [],
      destination: "/search?q=the+calendar+now+has&mode=text",
    });
    expect(resolveQuickFindSubmission("/explore", "cal\\w+", scopedFilters, "regex", "", "everything")).toEqual({
      filters: [],
      destination: "/search?q=cal%5Cw%2B&mode=regex",
    });
  });

  it("opens the bare results page for an empty global search", () => {
    expect(buildSearchDestination("   ", "text")).toBe("/search");
    expect(buildSearchDestination("memo", "regex")).toBe("/search?q=memo&mode=regex");
  });

  it("keeps Expression mode on the collection even in everything scope", () => {
    expect(resolveQuickFindSubmission("/", "pinned", scopedFilters, "cel", "", "everything")).toEqual({
      filters: [
        { factor: "tagSearch", value: "work" },
        { factor: "displayTime", value: "2026-08-03" },
        { factor: "celSearch", value: "pinned" },
      ],
      destination: undefined,
    });
  });

  it("replaces only the selected date facet", () => {
    expect(replaceFiltersByFactor(scopedFilters, "displayTime", [{ factor: "displayTime", value: "2026-08-02" }])).toEqual([
      { factor: "tagSearch", value: "work" },
      { factor: "contentSearch", value: "old" },
      { factor: "displayTime", value: "2026-08-02" },
    ]);
  });
});
