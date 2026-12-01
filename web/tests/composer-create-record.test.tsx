import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeAll, beforeEach, describe, expect, test, vi } from "vitest";
import { createInitialState, EditorProvider } from "@/components/MemoEditor/edit/state";
import InsertMenu from "@/components/MemoEditor/edit/Toolbar/InsertMenu";
import { isoDay } from "@/components/MemoEditor/edit/utils/draftTemplate";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import type { Task } from "@/types/proto/api/task_service_pb";

const { createTask, createEvent } = vi.hoisted(() => ({ createTask: vi.fn(), createEvent: vi.fn() }));

vi.mock("@/utils/i18n", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/i18n")>()),
  useTranslate: () => (key: string) => key,
}));
vi.mock("@/hooks/useCurrentUser", () => ({ default: () => ({ name: "users/steven", username: "steven" }) }));
vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ userGeneralSetting: undefined }) }));
vi.mock("@/hooks/useSpaceQueries", () => ({ useSpaces: () => ({ data: [] }) }));
vi.mock("@/contexts/SpaceContext", () => ({ useSpaceContext: () => ({ selectedSpaceName: undefined }) }));
vi.mock("@/components/map/useReverseGeocoding", () => ({ useReverseGeocoding: () => ({ data: undefined }) }));
vi.mock("@/hooks/useTaskQueries", () => ({
  useCreateTask: () => ({ mutateAsync: createTask, isPending: false }),
  useUpdateTask: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));
vi.mock("@/hooks/useCalendarEventQueries", () => ({
  useCreateCalendarEvent: () => ({ mutateAsync: createEvent, isPending: false }),
  useUpdateCalendarEvent: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));

beforeAll(() => {
  Element.prototype.scrollIntoView = vi.fn();
  Element.prototype.hasPointerCapture = vi.fn(() => false);
  Element.prototype.setPointerCapture = vi.fn();
  Element.prototype.releasePointerCapture = vi.fn();
});

beforeEach(() => {
  vi.clearAllMocks();
});

const sourceMode = { isSourceMode: false, onToggle: vi.fn() };

const renderComposer = (content: string) => {
  const onInsertMarkdown = vi.fn();
  const state = createInitialState();
  state.content = content;
  render(
    <EditorProvider initialEditorState={state}>
      <InsertMenu onLocationChange={vi.fn()} onInsertImages={vi.fn()} sourceMode={sourceMode} onInsertMarkdown={onInsertMarkdown} />
    </EditorProvider>,
  );
  fireEvent.click(screen.getByRole("button", { name: "common.add" }));
  return onInsertMarkdown;
};

describe("creating a task or event from a memo", () => {
  test("a task takes its name, notes and tags from the draft, and the memo keeps a link", async () => {
    createTask.mockImplementation(async (draft: { title: string }) => ({ name: "tasks/1", title: draft.title }) as Task);
    const onInsertMarkdown = renderComposer("Buy milk for Monday\n\nFrom the corner shop #errand");

    fireEvent.click(screen.getByRole("menuitem", { name: "tasks.new" }));

    const title = (await screen.findByLabelText("tasks.field-title")) as HTMLInputElement;
    expect(title.value).toBe("Buy milk for Monday");
    expect((screen.getByLabelText("tasks.field-description") as HTMLTextAreaElement).value).toBe("From the corner shop #errand");
    expect((screen.getByLabelText("tasks.field-tags") as HTMLInputElement).value).toBe("errand");
    expect(onInsertMarkdown).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "common.create" }));

    await waitFor(() => expect(onInsertMarkdown).toHaveBeenCalledWith("tasks.created: [Buy milk for Monday](/tasks)"));
    expect(createTask).toHaveBeenCalledWith(expect.objectContaining({ title: "Buy milk for Monday", tags: ["errand"] }));
  });

  test("an event starts at the next full hour and links to its own day", async () => {
    createEvent.mockImplementation(
      async (draft: { title: string; start: Date; end: Date }) =>
        ({
          name: "calendar-events/1",
          title: draft.title,
          startTime: timestampFromDate(draft.start),
          endTime: timestampFromDate(draft.end),
          allDay: false,
        }) as unknown as CalendarEvent,
    );
    const onInsertMarkdown = renderComposer("Team offsite\n\nAgenda in the doc");

    fireEvent.click(screen.getByRole("menuitem", { name: "calendar-events.new" }));

    const title = (await screen.findByLabelText("calendar-events.field-title")) as HTMLInputElement;
    expect(title.value).toBe("Team offsite");
    expect((screen.getByLabelText("calendar-events.field-description") as HTMLTextAreaElement).value).toBe("Agenda in the doc");

    fireEvent.click(screen.getByRole("button", { name: "common.create" }));

    await waitFor(() => expect(onInsertMarkdown).toHaveBeenCalled());
    const start: Date = createEvent.mock.calls[0][0].start;
    expect(start.getMinutes()).toBe(0);
    expect(start.getSeconds()).toBe(0);
    expect(onInsertMarkdown.mock.calls[0][0]).toMatch(
      new RegExp(`^calendar-events\\.created: \\[Team offsite\\]\\(/calendar\\?date=${isoDay(start)}\\) · `),
    );
  });
});
