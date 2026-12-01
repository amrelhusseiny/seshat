import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Button, Input, Skeleton, Toggle, ToggleGroup } from "@usememos/ui";
import { CalendarClockIcon, CalendarDaysIcon, ListChecksIcon, MapPinIcon, SearchIcon, SearchXIcon } from "lucide-react";
import { type FormEvent, type ReactNode, useCallback, useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import EventEditorDialog from "@/components/EventCalendar/EventEditorDialog";
import MemoView from "@/components/MemoView";
import TaskEditorDialog from "@/components/Tasks/TaskEditorDialog";
import { SearchHighlightProvider } from "@/contexts/SearchHighlightContext";
import { useCalendarEvents } from "@/hooks/useCalendarEventQueries";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useCommentScopeFilter } from "@/hooks/useMemoFilters";
import { useInfiniteMemos } from "@/hooks/useMemoQueries";
import { useTasks } from "@/hooks/useTaskQueries";
import i18n from "@/i18n";
import { combineCELFilters } from "@/lib/cel-filter";
import { getErrorMessage } from "@/lib/error";
import {
  buildMemoSearchCondition,
  createSearchMatcher,
  DEFAULT_SEARCH_MODE,
  isSearchMode,
  type SearchMode,
  searchHighlight,
} from "@/lib/search";
import { cn } from "@/lib/utils";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { type Task, TaskPriority, TaskStatus } from "@/types/proto/api/task_service_pb";
import { useTranslate } from "@/utils/i18n";

/**
 * Every event the viewer owns, either side of the visible calendar. Tasks and events are
 * filtered locally, so the range is deliberately wide: search is not a month view.
 */
const EVENT_SEARCH_START = new Date(Date.UTC(1900, 0, 1));
const EVENT_SEARCH_END = new Date(Date.UTC(2200, 0, 1));

const MEMO_RESULT_PAGE_SIZE = 20;

/** Memo results order by when they were written or by when they last changed. */
type MemoSort = "created" | "updated";

const isMemoSort = (value: string | null | undefined): value is MemoSort => value === "created" || value === "updated";

const PRIORITY_LABEL = {
  [TaskPriority.UNSPECIFIED]: "tasks.priority-none",
  [TaskPriority.NONE]: "tasks.priority-none",
  [TaskPriority.LOW]: "tasks.priority-low",
  [TaskPriority.MEDIUM]: "tasks.priority-medium",
  [TaskPriority.HIGH]: "tasks.priority-high",
  [TaskPriority.URGENT]: "tasks.priority-urgent",
} as const;

const PRIORITY_TONE = {
  [TaskPriority.UNSPECIFIED]: "neutral",
  [TaskPriority.NONE]: "neutral",
  [TaskPriority.LOW]: "neutral",
  [TaskPriority.MEDIUM]: "primary",
  [TaskPriority.HIGH]: "warning",
  [TaskPriority.URGENT]: "danger",
} as const;

const STATUS_LABEL = {
  [TaskStatus.UNSPECIFIED]: "tasks.status-todo",
  [TaskStatus.TODO]: "tasks.status-todo",
  [TaskStatus.IN_PROGRESS]: "tasks.status-in-progress",
  [TaskStatus.DONE]: "tasks.status-done",
  [TaskStatus.CANCELED]: "tasks.status-canceled",
} as const;

const formatTaskDue = (due: Date): string =>
  due.toLocaleString(i18n.language, {
    month: "short",
    day: "numeric",
    year: due.getFullYear() === new Date().getFullYear() ? undefined : "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });

const formatEventWhen = (event: CalendarEvent): string => {
  if (!event.startTime || !event.endTime) return "";
  const start = timestampDate(event.startTime);
  const end = timestampDate(event.endTime);
  const sameYear = start.getFullYear() === new Date().getFullYear();
  const day = start.toLocaleDateString(i18n.language, {
    weekday: "short",
    month: "short",
    day: "numeric",
    year: sameYear ? undefined : "numeric",
  });
  if (event.allDay) return day;
  const time = (date: Date) => date.toLocaleTimeString(i18n.language, { hour: "2-digit", minute: "2-digit" });
  return `${day} · ${time(start)} – ${time(end)}`;
};

const Section = ({
  icon: Icon,
  title,
  count,
  children,
}: {
  icon: typeof SearchIcon;
  title: string;
  /** Loaded results, or `20+` while the memos section still has pages to fetch. */
  count?: number | string;
  children: ReactNode;
}) => (
  <section className="flex flex-col gap-2" aria-label={title}>
    <div className="flex items-center gap-2">
      <Icon className="mu-icon-sm text-mu-text-secondary" aria-hidden="true" />
      <h2 className="seshat-micro">{title}</h2>
      {count !== undefined && <span className="seshat-micro tabular-nums">{count}</span>}
    </div>
    {children}
  </section>
);

const NoMatches = () => {
  const t = useTranslate();
  return (
    <p className="rounded-mu-lg border border-dashed border-mu-line px-3 py-3 mu-caption text-mu-text-secondary">
      {t("search.no-matches")}
    </p>
  );
};

const Search = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const [searchParams, setSearchParams] = useSearchParams();
  const query = (searchParams.get("q") ?? "").trim();
  const modeParam = searchParams.get("mode");
  const mode: SearchMode = isSearchMode(modeParam) ? modeParam : DEFAULT_SEARCH_MODE;
  const sortParam = searchParams.get("sort");
  const sort: MemoSort = isMemoSort(sortParam) ? sortParam : "created";
  const [draft, setDraft] = useState(query);
  const commentScope = useCommentScopeFilter();

  // The URL owns the query: editing the box and submitting is what moves the page.
  useEffect(() => setDraft(query), [query]);

  const runSearch = useCallback(
    (nextQuery: string, nextMode: SearchMode, nextSort: MemoSort = sort) => {
      const trimmed = nextQuery.trim();
      const params = new URLSearchParams();
      if (trimmed) params.set("q", trimmed);
      params.set("mode", nextMode);
      if (nextSort !== "created") params.set("sort", nextSort);
      setSearchParams(params);
    },
    [setSearchParams, sort],
  );

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    runSearch(draft, mode);
  };

  const highlight = useMemo(() => searchHighlight(mode, query), [mode, query]);
  const memoFilter = useMemo(() => combineCELFilters(commentScope, buildMemoSearchCondition(mode, query)), [commentScope, mode, query]);
  const matcherResult = useMemo(() => createSearchMatcher(mode, query), [mode, query]);
  const matcher = matcherResult.matcher;

  const memos = useInfiniteMemos(
    { pageSize: MEMO_RESULT_PAGE_SIZE, orderBy: sort === "updated" ? "update_time desc" : "create_time desc", filter: memoFilter },
    { enabled: Boolean(query) },
  );
  const memoList = useMemo(() => memos.data?.pages.flatMap((page) => page.memos) ?? [], [memos.data]);

  const tasks = useTasks(user?.name, { enabled: Boolean(query) });
  const matchingTasks = useMemo(() => {
    if (!matcher) return [];
    return (tasks.data ?? []).filter(
      (task) => matcher.test(task.title) || matcher.test(task.description) || task.tags.some((tag) => matcher.test(tag)),
    );
  }, [tasks.data, matcher]);

  const events = useCalendarEvents(user?.name, EVENT_SEARCH_START, EVENT_SEARCH_END, { enabled: Boolean(query) });
  const matchingEvents = useMemo(() => {
    if (!matcher) return [];
    const startOf = (event: CalendarEvent) => (event.startTime ? timestampDate(event.startTime).getTime() : 0);
    return (events.data ?? [])
      .filter((event) => matcher.test(event.title) || matcher.test(event.description) || matcher.test(event.location))
      .sort((left, right) => startOf(right) - startOf(left));
  }, [events.data, matcher]);

  const [editingTask, setEditingTask] = useState<Task | undefined>(undefined);
  const [editingEvent, setEditingEvent] = useState<CalendarEvent | undefined>(undefined);

  const isLoading = Boolean(query) && (memos.isLoading || tasks.isLoading || events.isLoading);
  const nothingMatched =
    Boolean(query) &&
    !isLoading &&
    memoList.length === 0 &&
    matchingTasks.length === 0 &&
    matchingEvents.length === 0 &&
    !memos.isError &&
    !tasks.error &&
    !events.error;

  return (
    <section className="mx-auto flex w-full max-w-4xl flex-col gap-6 pb-10">
      <div className="flex flex-col gap-4 border-b border-mu-line pb-5">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <SearchIcon className="mu-icon text-mu-text-secondary" aria-hidden="true" />
            <h1 className="mu-heading tracking-normal text-mu-text">{t("common.search")}</h1>
          </div>
          <p className="max-w-2xl mu-body text-mu-text-secondary">{t("search.subtitle")}</p>
        </div>
        <form onSubmit={handleSubmit} className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <div className="min-w-0 flex-1">
            <Input
              type="search"
              value={draft}
              autoFocus={!query}
              prefix={<SearchIcon />}
              placeholder={t("search.placeholder-all")}
              aria-label={t("search.placeholder-all")}
              onChange={(event) => setDraft(event.target.value)}
            />
          </div>
          <div className="flex items-center justify-between gap-2 sm:justify-start">
            <ToggleGroup
              aria-label={t("search.mode")}
              value={[mode]}
              onValueChange={([next]: string[]) => next && runSearch(draft, next as SearchMode)}
            >
              <Toggle value="text">{t("search.text")}</Toggle>
              <Toggle value="regex">{t("search.regex")}</Toggle>
            </ToggleGroup>
            <Button type="submit" variant="primary" icon={<SearchIcon />}>
              {t("common.search")}
            </Button>
          </div>
        </form>
        {query && (
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="mu-caption text-mu-text-secondary" aria-live="polite">
              {t("search.results-for", { query })}
            </p>
            <ToggleGroup
              aria-label={t("memo.order-by")}
              value={[sort]}
              onValueChange={([next]: string[]) => next && runSearch(draft, mode, next as MemoSort)}
            >
              <Toggle value="created">{t("common.created-at")}</Toggle>
              <Toggle value="updated">{t("common.last-updated-at")}</Toggle>
            </ToggleGroup>
          </div>
        )}
      </div>

      {!query ? (
        <div className="flex flex-col items-center gap-2 rounded-mu-lg border border-dashed border-mu-line px-6 py-14 text-center">
          <SearchIcon className="mu-icon text-mu-text-secondary" aria-hidden="true" />
          <h2 className="mu-title text-mu-text">{t("search.start-title")}</h2>
          <p className="max-w-md mu-body text-mu-text-secondary">{t("search.start-description")}</p>
        </div>
      ) : nothingMatched ? (
        <div className="flex flex-col items-center gap-2 rounded-mu-lg border border-dashed border-mu-line px-6 py-14 text-center">
          <SearchXIcon className="mu-icon text-mu-text-secondary" aria-hidden="true" />
          <h2 className="mu-title text-mu-text">{t("search.no-results-title")}</h2>
          <p className="max-w-md mu-body text-mu-text-secondary">{t("search.no-results-description")}</p>
        </div>
      ) : (
        <SearchHighlightProvider value={highlight}>
          <div className="flex flex-col gap-8">
            <Section
              icon={SearchIcon}
              title={t("common.memos")}
              count={memos.isLoading ? undefined : memos.hasNextPage ? `${memoList.length}+` : memoList.length}
            >
              {memos.isError ? (
                <div className="flex flex-wrap items-center gap-2 rounded-mu-lg border border-mu-line bg-mu-canvas px-3 py-3">
                  <p className="min-w-0 flex-1 mu-caption text-mu-danger">
                    {getErrorMessage(
                      memos.error,
                      matcherResult.error === "invalid-regex" ? t("search.invalid-regex") : t("search.load-error"),
                    )}
                  </p>
                  <Button variant="ghost" size="sm" onClick={() => void memos.refetch()}>
                    {t("search.retry")}
                  </Button>
                </div>
              ) : memos.isLoading ? (
                <div className="flex flex-col gap-2" aria-hidden="true">
                  {[0, 1].map((row) => (
                    <div key={row} className="rounded-mu-lg border border-mu-line bg-mu-canvas p-4">
                      <Skeleton width="30%" height={12} />
                      <Skeleton />
                      <Skeleton width="70%" />
                    </div>
                  ))}
                </div>
              ) : memoList.length === 0 ? (
                <NoMatches />
              ) : (
                <>
                  <div className="flex flex-col">
                    {memoList.map((memo) => (
                      <MemoView key={memo.name} memo={memo} showCreator showSpace />
                    ))}
                  </div>
                  {memos.hasNextPage && (
                    <Button
                      variant="neutral"
                      size="sm"
                      className="self-center"
                      loading={memos.isFetchingNextPage}
                      loadingLabel={t("search.loading")}
                      onClick={() => void memos.fetchNextPage()}
                    >
                      {t("search.more-memos")}
                    </Button>
                  )}
                </>
              )}
            </Section>

            {user && (
              <>
                <Section icon={ListChecksIcon} title={t("common.tasks")} count={tasks.isLoading ? undefined : matchingTasks.length}>
                  {tasks.error ? (
                    <p className="rounded-mu-lg border border-mu-line bg-mu-canvas px-3 py-3 mu-body text-mu-danger">
                      {getErrorMessage(tasks.error, t("tasks.load-failed"))}
                    </p>
                  ) : tasks.isLoading ? (
                    <div className="flex flex-col gap-2" aria-hidden="true">
                      {[0, 1].map((row) => (
                        <div key={row} className="h-12 animate-pulse rounded-mu-lg border border-mu-line bg-mu-well/40" />
                      ))}
                    </div>
                  ) : matcherResult.error ? (
                    <p className="rounded-mu-lg border border-dashed border-mu-line px-3 py-3 mu-caption text-mu-danger">
                      {t("search.invalid-regex")}
                    </p>
                  ) : matchingTasks.length === 0 ? (
                    <NoMatches />
                  ) : (
                    <ul className="seshat-card divide-y divide-mu-line overflow-hidden rounded-mu-lg border border-mu-line bg-mu-canvas">
                      {matchingTasks.map((task) => {
                        const due = task.dueTime ? timestampDate(task.dueTime) : undefined;
                        const priority = task.priority === TaskPriority.UNSPECIFIED ? TaskPriority.NONE : task.priority;
                        return (
                          <li key={task.name}>
                            <button
                              type="button"
                              onClick={() => setEditingTask(task)}
                              className="mu-focus block w-full px-3 py-2.5 text-left transition-colors hover:bg-mu-well/60 sm:px-4"
                            >
                              <span className="flex items-center gap-2">
                                <span
                                  className={cn(
                                    "min-w-0 flex-1 truncate mu-body text-mu-text",
                                    task.status === TaskStatus.DONE && "text-mu-text-secondary line-through",
                                  )}
                                >
                                  {task.title}
                                </span>
                                <Badge size="xs" tone={task.status === TaskStatus.DONE ? "success" : "neutral"}>
                                  {t(STATUS_LABEL[task.status])}
                                </Badge>
                              </span>
                              {task.description && (
                                <span className="mt-0.5 block truncate mu-caption text-mu-text-secondary">{task.description}</span>
                              )}
                              <span className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1">
                                {due && (
                                  <span className="inline-flex items-center gap-1 mu-caption text-mu-text-secondary">
                                    <CalendarClockIcon className="mu-icon-xs" aria-hidden="true" />
                                    {formatTaskDue(due)}
                                  </span>
                                )}
                                {priority !== TaskPriority.NONE && (
                                  <Badge size="xs" tone={PRIORITY_TONE[priority]}>
                                    {t(PRIORITY_LABEL[priority])}
                                  </Badge>
                                )}
                                {task.tags.map((tag) => (
                                  <span key={tag} className="mu-caption text-mu-text-secondary">
                                    #{tag}
                                  </span>
                                ))}
                              </span>
                            </button>
                          </li>
                        );
                      })}
                    </ul>
                  )}
                </Section>

                <Section icon={CalendarDaysIcon} title={t("common.calendar")} count={events.isLoading ? undefined : matchingEvents.length}>
                  {events.error ? (
                    <p className="rounded-mu-lg border border-mu-line bg-mu-canvas px-3 py-3 mu-body text-mu-danger">
                      {getErrorMessage(events.error, t("calendar-events.load-failed"))}
                    </p>
                  ) : events.isLoading ? (
                    <div className="flex flex-col gap-2" aria-hidden="true">
                      {[0, 1].map((row) => (
                        <div key={row} className="h-12 animate-pulse rounded-mu-lg border border-mu-line bg-mu-well/40" />
                      ))}
                    </div>
                  ) : matcherResult.error ? (
                    <p className="rounded-mu-lg border border-dashed border-mu-line px-3 py-3 mu-caption text-mu-danger">
                      {t("search.invalid-regex")}
                    </p>
                  ) : matchingEvents.length === 0 ? (
                    <NoMatches />
                  ) : (
                    <ul className="seshat-card divide-y divide-mu-line overflow-hidden rounded-mu-lg border border-mu-line bg-mu-canvas">
                      {matchingEvents.map((event) => (
                        <li key={event.name}>
                          <button
                            type="button"
                            onClick={() => setEditingEvent(event)}
                            className="mu-focus flex w-full items-start gap-3 px-3 py-2.5 text-left transition-colors hover:bg-mu-well/60 sm:px-4"
                          >
                            <span
                              className="mt-1 size-2.5 shrink-0 rounded-mu-full border border-mu-line"
                              style={{ backgroundColor: event.color || "var(--mu-accent)" }}
                              aria-hidden="true"
                            />
                            <span className="min-w-0 flex-1">
                              <span className="block truncate mu-body text-mu-text">{event.title}</span>
                              <span className="mt-0.5 block truncate mu-caption text-mu-text-secondary">{formatEventWhen(event)}</span>
                              {event.location && (
                                <span className="mt-1 inline-flex items-center gap-1 mu-caption text-mu-text-secondary">
                                  <MapPinIcon className="mu-icon-xs" aria-hidden="true" />
                                  {event.location}
                                </span>
                              )}
                              {event.description && (
                                <span className="mt-0.5 block truncate mu-caption text-mu-text-secondary">{event.description}</span>
                              )}
                            </span>
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </Section>
              </>
            )}
          </div>
        </SearchHighlightProvider>
      )}

      <TaskEditorDialog
        open={Boolean(editingTask)}
        onOpenChange={(open) => !open && setEditingTask(undefined)}
        viewerName={user?.name}
        task={editingTask}
      />
      <EventEditorDialog
        open={Boolean(editingEvent)}
        onOpenChange={(open) => !open && setEditingEvent(undefined)}
        viewerName={user?.name}
        event={editingEvent}
        rangeStart={EVENT_SEARCH_START}
        rangeEnd={EVENT_SEARCH_END}
      />
    </section>
  );
};

export default Search;
