import { Button, Dialog, Input, Textarea, Toggle, ToggleGroup, Tooltip } from "@usememos/ui";
import { CornerDownLeftIcon, Regex as RegexIcon, SearchIcon } from "lucide-react";
import { type ChangeEvent, type FormEvent, type KeyboardEvent, useEffect, useId, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { useAppSidebar } from "@/contexts/AppSidebarContext";
import { getFilterSearch, isSearchFilter, type MemoFilter, useMemoFilterContext } from "@/contexts/MemoFilterContext";
import { useSpaceContext } from "@/contexts/SpaceContext";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useMemoViews } from "@/hooks/useUserQueries";
import { FILTER_DOCUMENTATION_URL } from "@/lib/constants";
import { getMemoViewId, isMemoCollectionRoute } from "@/lib/memo-views";
import { isSearchMode, type SearchMode } from "@/lib/search";
import { extractSpaceUidFromName, formatSpaceUidForDisplay } from "@/lib/space-display";
import { getCollectionCreator, ROUTES, resolveCollectionRoute, withCollectionCreator } from "@/router/routes";
import { useTranslate } from "@/utils/i18n";
import { getRouteActionPolicy, getSidebarRouteKind } from "./routes";

/** Expression mode is the CEL editor; text and regex are the two ways to search everything. */
export type QuickFindMode = SearchMode | "cel";

/** `everything` searches across the instance; `view` narrows the collection in place, as before. */
export type QuickFindScope = "everything" | "view";

export const QUICK_FIND_MODES: readonly QuickFindMode[] = ["text", "regex", "cel"];

const trimmedQuery = (query: string): string => query.trim();

/**
 * Text is one phrase, not a bag of words: the whole query is matched as a substring, so
 * "project plan" finds that sentence and not every memo containing either word.
 */
const buildSearchFilters = (query: string, mode: QuickFindMode): MemoFilter[] => {
  const trimmed = trimmedQuery(query);
  if (!trimmed) return [];
  if (mode === "cel") return [{ factor: "celSearch", value: trimmed }];
  if (mode === "regex") return [{ factor: "regexSearch", value: trimmed }];
  return [{ factor: "contentSearch", value: trimmed }];
};

export const buildQuickFindFilters = (
  query: string,
  currentFilters: MemoFilter[],
  preserveCurrentScope: boolean,
  mode: QuickFindMode,
): MemoFilter[] => {
  const scopeFilters = preserveCurrentScope ? currentFilters.filter((filter) => !isSearchFilter(filter)) : [];
  return [...scopeFilters, ...buildSearchFilters(query, mode)];
};

/** The inverse of buildQuickFindFilters: the query and mode that the active filters were submitted with. */
export const readQuickFindQuery = (filters: MemoFilter[]): { query: string; mode: QuickFindMode } => {
  const celSearch = filters.find((filter) => filter.factor === "celSearch");
  if (celSearch) return { query: celSearch.value, mode: "cel" };
  const regexSearch = filters.find((filter) => filter.factor === "regexSearch");
  if (regexSearch) return { query: regexSearch.value, mode: "regex" };
  return {
    query: filters
      .filter((filter) => filter.factor === "contentSearch")
      .map((filter) => filter.value)
      .join(" "),
    mode: "text",
  };
};

/** The results page URL that carries a global search, or the bare page for an empty query. */
export const buildSearchDestination = (query: string, mode: SearchMode): string => {
  const trimmed = trimmedQuery(query);
  if (!trimmed) return ROUTES.SEARCH;
  return `${ROUTES.SEARCH}?${new URLSearchParams({ q: trimmed, mode }).toString()}`;
};

/** The search a results page URL carries. Undefined when the page was opened without one. */
export const readSearchDestination = (search: string): { query: string; mode: SearchMode } | undefined => {
  const params = new URLSearchParams(search);
  const query = (params.get("q") ?? "").trim();
  if (!query) return undefined;
  return { query, mode: isSearchMode(params.get("mode")) ? (params.get("mode") as SearchMode) : "text" };
};

export interface QuickFindSubmission {
  filters: MemoFilter[];
  destination?: string;
}

export const resolveQuickFindSubmission = (
  pathname: string,
  query: string,
  currentFilters: MemoFilter[],
  mode: QuickFindMode,
  search = "",
  scope: QuickFindScope = "view",
): QuickFindSubmission => {
  // A global search leaves the collection behind: its facets do not narrow the results.
  if (scope === "everything" && mode !== "cel") {
    return { filters: [], destination: buildSearchDestination(query, mode) };
  }
  const routePolicy = getRouteActionPolicy(pathname, search);
  const filters = buildQuickFindFilters(query, currentFilters, routePolicy.searchScope !== "all", mode);
  return {
    filters,
    destination: routePolicy.searchDestination
      ? `${routePolicy.searchDestination}${withCollectionCreator(getFilterSearch(filters), routePolicy.searchScope === "route-collection" ? getCollectionCreator(search) : undefined)}`
      : undefined,
  };
};

const getScopeLabel = (pathname: string, t: ReturnType<typeof useTranslate>) => {
  const routeKind = getSidebarRouteKind(pathname);
  if (routeKind === "search") return t("search.everything");
  if (routeKind === "archived") return t("common.archived");
  // A Space's timeline shares Explore's scope but is not the Explore page.
  if (routeKind === "explore" && !resolveCollectionRoute(pathname).spaceName) return t("common.explore");
  return t("common.memos");
};

const MODE_LABEL: Record<QuickFindMode, "search.text" | "search.regex" | "search.expression-mode"> = {
  text: "search.text",
  regex: "search.regex",
  cel: "search.expression-mode",
};

const QuickFindDialog = () => {
  const t = useTranslate();
  const location = useLocation();
  const navigate = useNavigate();
  const currentUser = useCurrentUser();
  const { data: memoViews = [] } = useMemoViews(currentUser?.name);
  const { filters, setFilters, setMemoView, memoView } = useMemoFilterContext();
  const { duplicateSpaceTitles, selectedSpace, selectedSpaceName } = useSpaceContext();
  const { quickFindOpen, setQuickFindOpen } = useAppSidebar();
  const [query, setQuery] = useState("");
  const [mode, setMode] = useState<QuickFindMode>("text");
  const [scope, setScope] = useState<QuickFindScope>("everything");
  const [autoFocusField, setAutoFocusField] = useState(true);
  const hintId = useId();
  const onSearchPage = location.pathname === ROUTES.SEARCH;
  // The results page has no collection to narrow, so its search is always global.
  const scopeAvailable = mode !== "cel" && !onSearchPage;
  const viewApplies = isMemoCollectionRoute(location.pathname);
  const selectedMemoView = viewApplies ? memoViews.find((item) => getMemoViewId(item.name) === memoView) : undefined;
  const lensLabel = selectedMemoView?.title || getScopeLabel(location.pathname, t);
  const selectedSpaceUid = selectedSpaceName ? extractSpaceUidFromName(selectedSpaceName) : "";
  const selectedSpaceUidDisplay = selectedSpaceName ? formatSpaceUidForDisplay(selectedSpaceName) : "";
  const showSelectedSpaceUid = selectedSpace ? duplicateSpaceTitles.has(selectedSpace.title) : Boolean(selectedSpaceName);
  const selectedSpaceLabel = `${selectedSpace?.title || t("space.current")}${
    showSelectedSpaceUid && selectedSpaceUid ? ` (${selectedSpaceUid})` : ""
  }`;
  const compactSelectedSpaceLabel = `${selectedSpace?.title || t("space.current")}${
    showSelectedSpaceUid && selectedSpaceUidDisplay ? ` (${selectedSpaceUidDisplay})` : ""
  }`;
  const scopeLabel = selectedSpaceName ? `${selectedSpaceLabel} · ${lensLabel}` : lensLabel;
  const compactScopeLabel = selectedSpaceName ? `${compactSelectedSpaceLabel} · ${lensLabel}` : lensLabel;
  const globalSearch = mode !== "cel" && (onSearchPage || scope === "everything");

  useEffect(() => {
    if (!quickFindOpen) return;
    setAutoFocusField(true);
    // A results page owns the query in its URL; reopening Quick Find there edits the same search.
    const fromPage = onSearchPage ? readSearchDestination(location.search) : undefined;
    if (fromPage) {
      setMode(fromPage.mode);
      setQuery(fromPage.query);
      setScope("everything");
      return;
    }
    const active = readQuickFindQuery(filters);
    setMode(active.mode);
    setQuery(active.query);
    setScope(active.mode === "cel" ? "view" : "everything");
  }, [filters, quickFindOpen, onSearchPage, location.search]);

  const submitQuery = () => {
    if (globalSearch) {
      // The results page is where the query lives; the collection's own filters are left behind.
      setFilters([]);
      setMemoView(undefined);
      navigate(buildSearchDestination(query, mode as SearchMode));
      setQuickFindOpen(false);
      return;
    }
    const submission = resolveQuickFindSubmission(location.pathname, query, filters, mode, location.search, scope);
    if (submission.destination) {
      setMemoView(undefined);
      navigate(submission.destination);
    } else {
      setFilters(submission.filters);
    }
    setQuickFindOpen(false);
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    submitQuery();
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    // Shift+Enter inserts a newline in an expression; every other Enter submits.
    if (event.key !== "Enter" || (mode === "cel" && event.shiftKey)) return;
    // Enter that commits an IME composition must not also submit the search.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    submitQuery();
  };

  const fieldProps = {
    autoFocus: autoFocusField,
    value: query,
    onChange: (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => setQuery(event.target.value),
    onKeyDown: handleKeyDown,
  };

  return (
    <Dialog.Root open={quickFindOpen} onOpenChange={setQuickFindOpen}>
      {/* Anchored near the top, not centered, so switching modes grows the panel downward instead of shifting it. */}
      <Dialog.Popup
        variant="bare"
        sheet={false}
        className="w-lg self-start mt-[max(0px,calc(12vh-var(--mu-space-6)))] sm:mt-[max(0px,calc(16vh-var(--mu-space-6)))]"
      >
        <Dialog.Title className="mu-visually-hidden">{t("common.search")}</Dialog.Title>
        <Dialog.Description className="mu-visually-hidden">
          {t("common.search")} {globalSearch ? t("search.everything") : scopeLabel}
        </Dialog.Description>
        <form onSubmit={handleSubmit}>
          <div className="flex items-center justify-between gap-3 border-b border-mu-line/50 px-4 py-2">
            <span className="min-w-0 truncate mu-caption text-mu-text-secondary" title={globalSearch ? t("search.everything") : scopeLabel}>
              {globalSearch ? t("search.everything") : compactScopeLabel}
            </span>
            <ToggleGroup
              size="sm"
              className="shrink-0"
              aria-label={t("search.mode")}
              value={[mode]}
              onValueChange={([next]: string[]) => next && setMode(next as QuickFindMode)}
              // Keyboard choices keep focus on the switch; clicking a mode focuses its field.
              onKeyDownCapture={() => setAutoFocusField(false)}
              onClickCapture={() => setAutoFocusField(true)}
            >
              {QUICK_FIND_MODES.map((value) => (
                <Toggle key={value} value={value}>
                  {t(MODE_LABEL[value])}
                </Toggle>
              ))}
            </ToggleGroup>
          </div>
          {mode === "cel" ? (
            <div className="space-y-3 p-4">
              <Textarea
                {...fieldProps}
                rows={3}
                className="field-sizing-fixed max-h-[40dvh] resize-y font-mono"
                placeholder={'"work" in tags && !content.contains("GitHub")'}
                aria-label={t("search.expression")}
                aria-describedby={hintId}
              />
              <div className="flex items-end justify-between gap-3">
                <div className="min-w-0 space-y-1 mu-caption text-mu-text-secondary">
                  <p id={hintId}>{t("search.keyboard-hint")}</p>
                  <a
                    href={FILTER_DOCUMENTATION_URL}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="inline-block underline underline-offset-2 hover:text-mu-text"
                  >
                    {t("search.syntax-help")}
                  </a>
                </div>
                <Button variant="primary" type="submit" size="sm" className="shrink-0">
                  {t("common.search")}
                </Button>
              </div>
            </div>
          ) : (
            <div className="px-4 py-3">
              <Input
                {...fieldProps}
                prefix={mode === "regex" ? <RegexIcon /> : <SearchIcon />}
                placeholder={globalSearch ? t("search.placeholder-all") : `${t("common.search")} ${compactScopeLabel}`}
                aria-label={globalSearch ? t("search.placeholder-all") : `${t("common.search")} ${scopeLabel}`}
                suffix={
                  <Tooltip.Root>
                    <Tooltip.Trigger
                      render={
                        <Button type="submit" variant="ghost" size="sm" aria-label={t("common.search")} icon={<CornerDownLeftIcon />} />
                      }
                    />
                    <Tooltip.Popup>{t("common.search")}</Tooltip.Popup>
                  </Tooltip.Root>
                }
              />
              <div className="mt-2 flex items-center justify-between gap-3">
                {scopeAvailable ? (
                  <ToggleGroup
                    size="sm"
                    aria-label={t("search.scope")}
                    value={[scope]}
                    onValueChange={([next]: string[]) => next && setScope(next as QuickFindScope)}
                    onKeyDownCapture={() => setAutoFocusField(false)}
                    onClickCapture={() => setAutoFocusField(true)}
                  >
                    <Toggle value="everything">{t("search.everything")}</Toggle>
                    <Toggle value="view">{t("search.this-view")}</Toggle>
                  </ToggleGroup>
                ) : (
                  <span />
                )}
                <span className="min-w-0 truncate mu-caption text-mu-text-secondary">
                  {mode === "regex" ? t("search.regex-hint") : t("search.enter-hint")}
                </span>
              </div>
            </div>
          )}
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
};

export default QuickFindDialog;
