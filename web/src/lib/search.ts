/**
 * One search query, two syntaxes. Text is a case-insensitive phrase: the whole query
 * as one substring, never split into separate words. Regex is a pattern with the
 * server's RE2 semantics for memos and JavaScript semantics for the lists the client
 * filters itself (tasks and calendar events). Both are case-insensitive unless the
 * pattern sets its own inline flags.
 */

export type SearchMode = "text" | "regex";

export const DEFAULT_SEARCH_MODE: SearchMode = "text";

export const isSearchMode = (value: string | null | undefined): value is SearchMode => value === "text" || value === "regex";

/** A leading inline flag group, such as `(?i)`, `(?im-s)` or `(?-i)`. */
const LEADING_FLAGS = /^\(\?([a-zA-Z]*)(?:-([a-zA-Z]*))?\)/;
/** A leading group that already turns case-insensitive matching on. `(?-i)` deliberately does not count. */
const LEADING_CASE_INSENSITIVE = /^\(\?[a-zA-Z]*i[a-zA-Z]*\)/;

const splitLeadingFlags = (pattern: string): { source: string; enabled: string; disabled: string } => {
  const match = LEADING_FLAGS.exec(pattern);
  if (!match) return { source: pattern, enabled: "", disabled: "" };
  return { source: pattern.slice(match[0].length), enabled: match[1] ?? "", disabled: match[2] ?? "" };
};

/** The pattern the server sees: case-insensitive unless the author chose flags itself. */
export const caseInsensitivePattern = (pattern: string): string => (LEADING_CASE_INSENSITIVE.test(pattern) ? pattern : `(?i)${pattern}`);

/** The same pattern as a JavaScript `RegExp` source: the inline flags are carried separately. */
export const javascriptPattern = (pattern: string): string => splitLeadingFlags(pattern).source;

/**
 * The JavaScript flags that reproduce the pattern's leading inline flags. Case-insensitive is
 * the default, so `(?-i)` turns it off just as it does on the server; `m` and `s` translate
 * directly. Flags JavaScript has no equivalent for are dropped rather than guessed at.
 */
export const javascriptFlags = (pattern: string): string => {
  const { enabled, disabled } = splitLeadingFlags(pattern);
  const flags = new Set<string>();
  if (!disabled.includes("i")) flags.add("i");
  if (enabled.includes("m") && !disabled.includes("m")) flags.add("m");
  if (enabled.includes("s") && !disabled.includes("s")) flags.add("s");
  return [...flags].join("");
};

const quote = (value: string): string => JSON.stringify(value);

/** The CEL condition `ListMemos` evaluates for this search, or undefined for an empty query. */
export const buildMemoSearchCondition = (mode: SearchMode, query: string): string | undefined => {
  const trimmed = query.trim();
  if (!trimmed) return undefined;
  return mode === "regex" ? `content.matches(${quote(caseInsensitivePattern(trimmed))})` : `content.contains(${quote(trimmed)})`;
};

export interface SearchMatcher {
  test(value: string): boolean;
}

export type SearchMatcherResult = { matcher: SearchMatcher; error?: never } | { matcher?: never; error: "invalid-regex" };

/**
 * The client-side matcher for the lists search filters locally. Text folds like the
 * server's `content.contains`; regex compiles once and is case-insensitive, so a
 * pattern JavaScript cannot compile is reported instead of guessed at.
 */
export const createSearchMatcher = (mode: SearchMode, query: string): SearchMatcherResult => {
  const trimmed = query.trim();
  if (!trimmed) return { matcher: { test: () => false } };
  if (mode === "text") {
    const needle = trimmed.toLocaleLowerCase();
    return { matcher: { test: (value) => value.toLocaleLowerCase().includes(needle) } };
  }
  try {
    const regex = new RegExp(javascriptPattern(trimmed), javascriptFlags(trimmed));
    return { matcher: { test: (value) => regex.test(value) } };
  } catch {
    return { error: "invalid-regex" };
  }
};

/** What a memo body should paint for this search. */
export interface SearchHighlight {
  /** Literal phrases, matched the way the server's `content.contains` matches them. */
  terms?: readonly string[];
  /** A JavaScript regex source, matched with `flags`. */
  regex?: string;
  /** JavaScript flags for `regex`; case-insensitive unless the pattern said otherwise. */
  flags?: string;
}

export const searchHighlight = (mode: SearchMode, query: string): SearchHighlight | undefined => {
  const trimmed = query.trim();
  if (!trimmed) return undefined;
  return mode === "regex" ? { regex: javascriptPattern(trimmed), flags: javascriptFlags(trimmed) } : { terms: [trimmed] };
};
