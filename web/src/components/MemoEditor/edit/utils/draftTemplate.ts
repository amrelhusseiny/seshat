import { collectTags, parseMemoMarkdown } from "@/lib/memo-markdown";

/** What a task or event takes from the memo draft it is created from. */
export interface DraftTemplate {
  /** The first non-empty line, read as text rather than markup. */
  title: string;
  /** Everything after that line, as Markdown. */
  description: string;
  /** The draft's tags, as labels for the created record. */
  tags: string[];
}

/** Long enough for a sentence, short enough to stay a title. */
const TITLE_LIMIT = 200;

/**
 * The line as a title reads: block markers, link syntax and emphasis are markup,
 * not characters, so a memo's first line "## **Buy** [milk](https://example.com)"
 * names the task "Buy milk".
 */
const titleFrom = (line: string): string =>
  line
    .replace(/^\s*#{1,6}\s+/, "")
    .replace(/^\s*(?:[-*+]|\d+[.)])\s+(?:\[[ xX]\]\s+)?/, "")
    .replace(/^\s*>\s?/, "")
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/`+([^`]*)`+/g, "$1")
    .replace(/(\*\*|__)(.+?)\1/g, "$2")
    .replace(/~~(.+?)~~/g, "$1")
    .replace(/^(\*|_)(.+)\1$/, "$2")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, TITLE_LIMIT);

/**
 * Reads the memo being written as the seed of a task or event: its first line names
 * the record, the rest describes it, and its tags become labels. The draft is only
 * read, never changed, so inserting a record cannot lose what was typed.
 */
export const readDraftTemplate = (markdown: string): DraftTemplate => {
  const lines = markdown.replace(/\r\n?/g, "\n").split("\n");
  const first = lines.findIndex((line) => line.trim() !== "");
  if (first === -1) return { title: "", description: "", tags: [] };
  return {
    title: titleFrom(lines[first]),
    description: [...lines.slice(0, first), ...lines.slice(first + 1)].join("\n").replace(/^\n+/, "").replace(/\s+$/, ""),
    tags: collectTags(parseMemoMarkdown(markdown).blocks),
  };
};

/** A moment in the viewer's language, such as "Nov 30, 2026, 9:00 AM". */
export const formatMoment = (date: Date, locale: string): string =>
  date.toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" });

/** An event's window: the shared day once, or both dates when it spans midnight. */
export const formatEventWindow = (start: Date, end: Date, locale: string, allDay = false): string => {
  if (allDay) {
    const from = start.toLocaleDateString(locale, { dateStyle: "medium" });
    const to = end.toLocaleDateString(locale, { dateStyle: "medium" });
    return from === to ? from : `${from} – ${to}`;
  }
  const day = start.toLocaleDateString(locale, { dateStyle: "medium" });
  const from = start.toLocaleTimeString(locale, { timeStyle: "short" });
  const to = end.toLocaleTimeString(locale, { timeStyle: "short" });
  return start.toDateString() === end.toDateString()
    ? `${day}, ${from} – ${to}`
    : `${formatMoment(start, locale)} – ${formatMoment(end, locale)}`;
};

/** The `YYYY-MM-DD` day a calendar link opens on. */
export const isoDay = (date: Date): string => {
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
};

/** A title as the text of a Markdown link, so its brackets cannot end the link early. */
export const linkText = (text: string): string => text.replace(/([\\[\]])/g, "\\$1");
