import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, useSearchParams } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { type CalendarEvent, CalendarEventSchema } from "@/types/proto/api/calendar_service_pb";

const { deleteEvent, editorSpy, elementWidth } = vi.hoisted(() => ({
  deleteEvent: vi.fn(),
  editorSpy: vi.fn(),
  elementWidth: { value: 0 },
}));

vi.mock("@/hooks/useElementWidth", () => ({
  useElementWidth: () => [{ current: null }, elementWidth.value],
}));

let events: CalendarEvent[] = [];
let queryState: { isLoading: boolean; error: unknown } = { isLoading: false, error: null };

vi.mock("@/hooks/useCurrentUser", () => ({ default: () => ({ name: "users/steven", username: "steven" }) }));
vi.mock("@/hooks/useCalendarEventQueries", () => ({
  useCalendarEvents: () => ({ data: events, ...queryState }),
  useDeleteCalendarEvent: () => ({ mutateAsync: deleteEvent }),
}));
vi.mock("@/components/EventCalendar/EventEditorDialog", () => ({
  default: (props: { open: boolean; event?: CalendarEvent; defaultStart?: Date; onDelete?: () => void }) => {
    editorSpy(props);
    if (!props.open) return null;
    return (
      <div data-testid="event-editor">
        {props.onDelete ? (
          <button type="button" onClick={props.onDelete}>
            editor-delete
          </button>
        ) : null}
      </div>
    );
  },
}));

const CalendarEvents = (await import("@/pages/CalendarEvents")).default;

const ParamsProbe = () => {
  const [params] = useSearchParams();
  return <output data-testid="params">{params.toString()}</output>;
};

const renderPage = (entry = "/calendar?view=month&date=2026-11-24") =>
  render(
    <MemoryRouter initialEntries={[entry]}>
      <CalendarEvents />
      <ParamsProbe />
    </MemoryRouter>,
  );

const at = (year: number, month: number, day: number, hour = 0) => new Date(year, month - 1, day, hour);
const event = (title: string, start: Date, end: Date, color = "") =>
  create(CalendarEventSchema, {
    name: `calendar-events/${title.replace(/\s+/g, "-").toLowerCase()}`,
    title,
    startTime: timestampFromDate(start),
    endTime: timestampFromDate(end),
    color,
  });

beforeEach(() => {
  vi.clearAllMocks();
  queryState = { isLoading: false, error: null };
  elementWidth.value = 0;
  events = [event("Design review", at(2026, 11, 24, 14), at(2026, 11, 24, 15), "#3366ff")];
});

describe("events calendar page", () => {
  it("shows the anchored month with its events", () => {
    renderPage();
    expect(screen.getByRole("heading", { name: "November 2026" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Design review/ })).toBeInTheDocument();
  });

  it("moves to the next and previous month through the URL", () => {
    renderPage();

    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(screen.getByRole("heading", { name: "December 2026" })).toBeInTheDocument();
    expect(screen.getByTestId("params")).toHaveTextContent("view=month");
    expect(screen.getByTestId("params")).toHaveTextContent("date=2026-12-01");

    fireEvent.click(screen.getByRole("button", { name: "Previous" }));
    fireEvent.click(screen.getByRole("button", { name: "Previous" }));
    expect(screen.getByRole("heading", { name: "October 2026" })).toBeInTheDocument();
  });

  it("switches between day, week, month and agenda views", () => {
    renderPage();

    fireEvent.click(screen.getByRole("button", { name: "Day" }));
    expect(screen.getByTestId("params")).toHaveTextContent("view=day");
    expect(screen.getByRole("heading", { name: /November 24, 2026/ })).toBeInTheDocument();
    expect(screen.getByText("Design review")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Week" }));
    expect(screen.getByTestId("params")).toHaveTextContent("view=week");
    expect(screen.getByRole("heading", { name: /Nov 23/ })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Month" }));
    expect(screen.getByTestId("params")).toHaveTextContent("view=month");

    fireEvent.click(screen.getByRole("button", { name: "Agenda" }));
    expect(screen.getByTestId("params")).toHaveTextContent("view=agenda");
    expect(screen.getByText("Design review")).toBeInTheDocument();
  });

  it("moves a day view by one day through the URL", () => {
    renderPage("/calendar?view=day&date=2026-11-24");

    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(screen.getByTestId("params")).toHaveTextContent("view=day");
    expect(screen.getByTestId("params")).toHaveTextContent("date=2026-11-25");
    expect(screen.getByRole("heading", { name: /November 25, 2026/ })).toBeInTheDocument();
  });

  it("creates an event when a touch slot is pressed and held", () => {
    vi.useFakeTimers();
    try {
      renderPage("/calendar?view=day&date=2026-11-24");
      const slot = screen.getByRole("button", { name: /Add an event on Tuesday, November 24 at 9 AM/ });

      fireEvent.pointerDown(slot, { pointerType: "touch", clientX: 10, clientY: 10 });
      act(() => vi.advanceTimersByTime(500));
      expect(editorSpy.mock.lastCall?.[0]).toMatchObject({ open: true, defaultStart: at(2026, 11, 24, 9) });

      const calls = editorSpy.mock.calls.length;
      fireEvent.pointerUp(slot);
      fireEvent.click(slot);
      expect(editorSpy).toHaveBeenCalledTimes(calls);
    } finally {
      vi.useRealTimers();
    }
  });

  it("ignores a touch tap on a slot so scrolling cannot create an event", () => {
    renderPage("/calendar?view=day&date=2026-11-24");
    const slot = screen.getByRole("button", { name: /Add an event on Tuesday, November 24 at 9 AM/ });

    fireEvent.pointerDown(slot, { pointerType: "touch", clientX: 10, clientY: 10 });
    fireEvent.pointerUp(slot);
    fireEvent.click(slot);

    expect(editorSpy.mock.calls.every(([props]) => !props.open)).toBe(true);
  });

  it("cancels a hold when the finger moves to scroll", () => {
    vi.useFakeTimers();
    try {
      renderPage("/calendar?view=day&date=2026-11-24");
      const slot = screen.getByRole("button", { name: /Add an event on Tuesday, November 24 at 9 AM/ });

      fireEvent.pointerDown(slot, { pointerType: "touch", clientX: 10, clientY: 10 });
      fireEvent.pointerMove(slot, { pointerType: "touch", clientX: 10, clientY: 30 });
      act(() => vi.advanceTimersByTime(600));

      expect(editorSpy.mock.calls.every(([props]) => !props.open)).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it("opens a new event at 9:00 on the anchored day", () => {
    renderPage();
    fireEvent.click(screen.getByRole("button", { name: "New event" }));

    const props = editorSpy.mock.lastCall?.[0];
    expect(props.open).toBe(true);
    expect(props.event).toBeUndefined();
    expect(props.defaultStart).toEqual(at(2026, 11, 24, 9));
  });

  it("edits an event from its chip and deletes it after confirmation", async () => {
    deleteEvent.mockResolvedValueOnce({});
    renderPage();

    fireEvent.click(screen.getByRole("button", { name: /Design review/ }));
    expect(editorSpy.mock.lastCall?.[0].event?.title).toBe("Design review");

    fireEvent.click(screen.getByRole("button", { name: "editor-delete" }));
    const dialog = screen.getByRole("alertdialog");
    expect(dialog).toHaveAccessibleDescription("“Design review” will be removed for good.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Delete" }));

    await waitFor(() => expect(deleteEvent).toHaveBeenCalledWith("calendar-events/design-review"));
  });

  it("shows the agenda empty state when the month has no events", () => {
    events = [];
    renderPage("/calendar?view=agenda&date=2026-11-24");
    expect(screen.getByText("No events in this month")).toBeInTheDocument();
  });

  it("lists the week as days when the page is too narrow for seven columns", () => {
    events = [];
    elementWidth.value = 500;
    renderPage("/calendar?view=week&date=2026-11-24");
    expect(screen.getByText("No events this week")).toBeInTheDocument();
  });

  it("trades event titles for dots in a narrow month and opens the day instead", () => {
    elementWidth.value = 300;
    renderPage();

    expect(screen.queryByRole("button", { name: /Design review/ })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show November 24 in the agenda" }));
    expect(screen.getByTestId("params")).toHaveTextContent("view=agenda");
    expect(screen.getByTestId("params")).toHaveTextContent("date=2026-11-24");
  });

  it("reports a load failure instead of an empty month", () => {
    queryState = { isLoading: false, error: new Error("Calendar unavailable") };
    renderPage();
    expect(screen.getByText("Calendar unavailable")).toBeInTheDocument();
  });
});
