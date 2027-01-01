import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { CalendarEventSchema } from "@/types/proto/api/calendar_service_pb";
import { MemoSchema } from "@/types/proto/api/memo_service_pb";
import { TaskPriority, TaskSchema, TaskStatus } from "@/types/proto/api/task_service_pb";

const state = vi.hoisted(() => ({
  memos: [] as Array<{ name: string; content: string }>,
  tasks: [] as unknown[],
  events: [] as unknown[],
  memoRequest: undefined as unknown,
  memoState: { isLoading: false, isError: false, error: null as unknown, hasNextPage: false, isFetchingNextPage: false },
}));

vi.mock("@/hooks/useCurrentUser", () => ({ default: () => ({ name: "users/alice", username: "alice" }) }));
vi.mock("@/hooks/useMemoFilters", () => ({ useCommentScopeFilter: () => "parent == null" }));
vi.mock("@/hooks/useMemoQueries", () => ({
  useInfiniteMemos: (request: unknown) => {
    state.memoRequest = request;
    return {
      data: { pages: [{ memos: state.memos }] },
      ...state.memoState,
      fetchNextPage: vi.fn(),
      refetch: vi.fn(),
    };
  },
}));
vi.mock("@/hooks/useTaskQueries", () => ({
  useTasks: () => ({ data: state.tasks, isLoading: false, error: null }),
}));
vi.mock("@/hooks/useCalendarEventQueries", () => ({
  useCalendarEvents: () => ({ data: state.events, isLoading: false, error: null }),
}));
vi.mock("@/components/MemoView", () => ({
  default: ({ memo, compact }: { memo: { content: string }; compact?: boolean }) => (
    <article data-compact={String(Boolean(compact))}>{memo.content}</article>
  ),
}));
vi.mock("@/components/Tasks/TaskEditorDialog", () => ({
  default: ({ open, task }: { open: boolean; task?: { title: string } }) =>
    open ? <div data-testid="task-editor">{task?.title}</div> : null,
}));
vi.mock("@/components/EventCalendar/EventEditorDialog", () => ({
  default: ({ open, event }: { open: boolean; event?: { title: string } }) =>
    open ? <div data-testid="event-editor">{event?.title}</div> : null,
}));

const Search = (await import("@/pages/Search")).default;

const memo = (content: string) => create(MemoSchema, { name: `memos/${content.length}-${content}`, content });

const task = (title: string, overrides: Partial<{ description: string; tags: string[] }> = {}) =>
  create(TaskSchema, {
    name: `tasks/${title.toLowerCase().replace(/\s+/g, "-")}`,
    title,
    status: TaskStatus.TODO,
    priority: TaskPriority.NONE,
    tags: [],
    ...overrides,
  });

const event = (title: string, overrides: Partial<{ description: string; location: string }> = {}) =>
  create(CalendarEventSchema, {
    name: `calendar-events/${title.toLowerCase().replace(/\s+/g, "-")}`,
    title,
    startTime: timestampFromDate(new Date("2026-12-03T10:00:00Z")),
    endTime: timestampFromDate(new Date("2026-12-03T11:00:00Z")),
    ...overrides,
  });

const LocationProbe = () => {
  const location = useLocation();
  return <output data-testid="location">{`${location.pathname}${location.search}`}</output>;
};

const renderSearch = (entry = "/search?q=calendar&mode=text") =>
  render(
    <MemoryRouter initialEntries={[entry]}>
      <Search />
      <LocationProbe />
    </MemoryRouter>,
  );

beforeEach(() => {
  vi.clearAllMocks();
  state.memoState = { isLoading: false, isError: false, error: null, hasNextPage: false, isFetchingNextPage: false };
  state.memos = [memo("The calendar now has a week view")];
  state.tasks = [task("Plan the calendar week"), task("Buy milk", { description: "and the calendar", tags: ["calendar"] }), task("Read")];
  state.events = [event("Calendar review", { location: "Room 2" }), event("Dentist")];
});

describe("search page", () => {
  it("searches memos, tasks and events with one phrase", () => {
    renderSearch();

    const memoResult = screen.getByText("The calendar now has a week view");
    expect(memoResult).toBeInTheDocument();
    expect(memoResult.closest("article")).toHaveAttribute("data-compact", "true");
    expect(screen.getByText("Plan the calendar week")).toBeInTheDocument();
    expect(screen.getByText("Buy milk")).toBeInTheDocument();
    expect(screen.queryByText("Read")).not.toBeInTheDocument();
    expect(screen.getByText("Calendar review")).toBeInTheDocument();
    expect(screen.queryByText("Dentist")).not.toBeInTheDocument();
  });

  it("asks the server for a sentence as one literal phrase", () => {
    renderSearch("/search?q=the%20calendar%20now%20has&mode=text");

    expect(state.memoRequest).toMatchObject({ filter: '(parent == null) && (content.contains("the calendar now has"))' });
  });

  it("asks the server for a regex and filters the local lists with it", () => {
    state.memos = [memo("Calendar memo")];
    state.tasks = [task("CALENDAR"), task("memo note")];
    state.events = [event("Calendar review"), event("Dentist")];
    renderSearch("/search?q=cal%5Cw%2B&mode=regex");

    expect(state.memoRequest).toMatchObject({ filter: '(parent == null) && (content.matches("(?i)cal\\\\w+"))' });
    // The local lists get the same case-insensitive pattern: matching titles stay, others go.
    expect(screen.getByText("Calendar memo")).toBeInTheDocument();
    expect(screen.getByText("CALENDAR")).toBeInTheDocument();
    expect(screen.queryByText("memo note")).not.toBeInTheDocument();
    expect(screen.getByText("Calendar review")).toBeInTheDocument();
    expect(screen.queryByText("Dentist")).not.toBeInTheDocument();
  });

  it("reports a regex JavaScript cannot compile without hiding memos", () => {
    renderSearch("/search?q=%5Bunclosed&mode=regex");

    expect(screen.getAllByText("That regular expression isn’t valid.").length).toBeGreaterThan(0);
    expect(state.memoRequest).toMatchObject({ filter: '(parent == null) && (content.matches("(?i)[unclosed"))' });
  });

  it("explains an empty search and a search with no matches", () => {
    const { unmount } = renderSearch("/search");
    expect(screen.getByText("Search everything")).toBeInTheDocument();
    unmount();

    state.memos = [];
    state.tasks = [];
    state.events = [];
    renderSearch();
    expect(screen.getByText("No matches")).toBeInTheDocument();
    expect(screen.getByText("Try different words, or switch between text and regex.")).toBeInTheDocument();
  });

  it("counts each kind of result and opens the matching editor", async () => {
    renderSearch();

    expect(within(screen.getByRole("region", { name: "Memos" })).getByText("1")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Tasks" })).getByText("2")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Calendar" })).getByText("1")).toBeInTheDocument();

    fireEvent.click(screen.getByText("Plan the calendar week"));
    expect(screen.getByTestId("task-editor")).toHaveTextContent("Plan the calendar week");

    fireEvent.click(screen.getByText("Calendar review"));
    expect(screen.getByTestId("event-editor")).toHaveTextContent("Calendar review");
  });

  it("moves the query into the URL on submit and keeps the mode", async () => {
    renderSearch("/search");

    fireEvent.change(screen.getByRole("searchbox", { name: "Search memos, tasks and events" }), {
      target: { value: "  week view  " },
    });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));

    await waitFor(() => expect(screen.getByTestId("location")).toHaveTextContent("/search?q=week+view&mode=text"));

    fireEvent.click(screen.getByRole("button", { name: "Regex" }));
    await waitFor(() => expect(screen.getByTestId("location")).toHaveTextContent("/search?q=week+view&mode=regex"));
  });

  it("sorts memos by creation time by default and by last update when asked", async () => {
    renderSearch();
    expect(state.memoRequest).toMatchObject({ orderBy: "create_time desc" });
    expect(screen.getByRole("button", { name: "Created at" })).toHaveAttribute("aria-pressed", "true");

    fireEvent.click(screen.getByRole("button", { name: "Last updated at" }));

    await waitFor(() => expect(screen.getByTestId("location")).toHaveTextContent("/search?q=calendar&mode=text&sort=updated"));
    expect(state.memoRequest).toMatchObject({ orderBy: "update_time desc" });

    // The choice sticks while the search terms change.
    fireEvent.change(screen.getByRole("searchbox", { name: "Search memos, tasks and events" }), {
      target: { value: "week view" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() => expect(screen.getByTestId("location")).toHaveTextContent("/search?q=week+view&mode=text&sort=updated"));
    expect(state.memoRequest).toMatchObject({ orderBy: "update_time desc" });
  });
});
