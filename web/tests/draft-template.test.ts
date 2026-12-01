import { describe, expect, test } from "vitest";
import { formatEventWindow, formatMoment, isoDay, linkText, readDraftTemplate } from "@/components/MemoEditor/edit/utils/draftTemplate";

describe("readDraftTemplate", () => {
  test("names the record after the first line, read as text", () => {
    expect(readDraftTemplate("## **Buy** [milk](https://example.com)\n\nFrom the corner shop")).toEqual({
      title: "Buy milk",
      description: "From the corner shop",
      tags: [],
    });
  });

  test("keeps the notes after the title as Markdown", () => {
    const draft = "Ship the release\n\n- [ ] tag it\n- [ ] announce it\n\n#release";
    expect(readDraftTemplate(draft)).toMatchObject({
      title: "Ship the release",
      description: "- [ ] tag it\n- [ ] announce it\n\n#release",
      tags: ["release"],
    });
  });

  test("reads a checklist item's own text as the title", () => {
    expect(readDraftTemplate("- [ ] Water the plants").title).toBe("Water the plants");
    expect(readDraftTemplate("1. Water the plants").title).toBe("Water the plants");
    expect(readDraftTemplate("> Water the plants").title).toBe("Water the plants");
  });

  test("has nothing to seed from an empty draft", () => {
    expect(readDraftTemplate("\n\n  \n")).toEqual({ title: "", description: "", tags: [] });
  });

  test("does not confuse code or tags with formatting", () => {
    expect(readDraftTemplate("Use `snake_case` here\n#dev").title).toBe("Use snake_case here");
  });
});

describe("reference formatting", () => {
  const start = new Date(2026, 10, 30, 10, 0);
  const end = new Date(2026, 10, 30, 11, 0);

  test("names a moment in the reader's language", () => {
    expect(formatMoment(start, "en-US")).toBe("Nov 30, 2026, 10:00 AM");
  });

  test("shares the day of an event that starts and ends on it", () => {
    expect(formatEventWindow(start, end, "en-US")).toBe("Nov 30, 2026, 10:00 AM – 11:00 AM");
  });

  test("keeps both days of an event that crosses midnight", () => {
    expect(formatEventWindow(start, new Date(2026, 11, 1, 0, 30), "en-US")).toBe("Nov 30, 2026, 10:00 AM – Dec 1, 2026, 12:30 AM");
  });

  test("shows an all-day event without a clock", () => {
    expect(formatEventWindow(new Date(2026, 10, 30), new Date(2026, 10, 31), "en-US", true)).toBe("Nov 30, 2026 – Dec 1, 2026");
  });

  test("links to the local day, not the UTC one", () => {
    expect(isoDay(new Date(2026, 0, 5, 23, 30))).toBe("2026-01-05");
  });

  test("brackets in a title cannot end its link early", () => {
    expect(linkText("read [this] first")).toBe("read \\[this\\] first");
  });
});
