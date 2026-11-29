import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { type Task, TaskPriority, TaskSchema, TaskStatus } from "@/types/proto/api/task_service_pb";

const { updateTask, deleteTask, editorSpy } = vi.hoisted(() => ({
  updateTask: vi.fn(),
  deleteTask: vi.fn(),
  editorSpy: vi.fn(),
}));

let tasks: Task[] = [];
let queryState: { isLoading: boolean; error: unknown } = { isLoading: false, error: null };

vi.mock("@/hooks/useCurrentUser", () => ({ default: () => ({ name: "users/steven", username: "steven" }) }));
vi.mock("@/hooks/useTaskQueries", () => ({
  useTasks: () => ({ data: tasks, ...queryState }),
  useUpdateTask: () => ({ mutateAsync: updateTask }),
  useDeleteTask: () => ({ mutateAsync: deleteTask }),
}));
vi.mock("@/components/Tasks/TaskEditorDialog", () => ({
  default: (props: { open: boolean; task?: Task }) => {
    editorSpy(props);
    return props.open ? <div data-testid="task-editor">{props.task?.title ?? "create"}</div> : null;
  },
}));

const now = new Date();
const midday = (offsetDays: number) => {
  const date = new Date(now.getFullYear(), now.getMonth(), now.getDate() + offsetDays, 12);
  return date;
};

const task = (title: string, overrides: MessageInitShape<typeof TaskSchema> = {}) =>
  create(TaskSchema, {
    name: `tasks/${title.replace(/\s+/g, "-").toLowerCase()}`,
    title,
    status: TaskStatus.TODO,
    priority: TaskPriority.NONE,
    tags: [],
    ...overrides,
  });

const Tasks = (await import("@/pages/Tasks")).default;

beforeEach(() => {
  vi.clearAllMocks();
  queryState = { isLoading: false, error: null };
  tasks = [
    task("Renew passport", {
      status: TaskStatus.IN_PROGRESS,
      priority: TaskPriority.HIGH,
      dueTime: timestampFromDate(midday(-1)),
      tags: ["admin"],
    }),
    task("Write standup notes", { dueTime: timestampFromDate(midday(0)) }),
    task("Book flights", { dueTime: timestampFromDate(midday(7)), priority: TaskPriority.MEDIUM }),
    task("Read a novel"),
    task("Ship release", { status: TaskStatus.DONE, dueTime: timestampFromDate(midday(-3)) }),
    task("Old idea", { status: TaskStatus.CANCELED }),
  ];
});

describe("tasks page", () => {
  it("groups tasks by urgency and marks finished work", () => {
    render(
      <MemoryRouter>
        <Tasks />
      </MemoryRouter>,
    );

    expect(within(screen.getByRole("region", { name: "Overdue" })).getByText("Renew passport")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Today" })).getByText("Write standup notes")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Upcoming" })).getByText("Book flights")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "No due date" })).getByText("Read a novel")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "No due date" })).getByText("Old idea")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Completed" })).getByText("Ship release")).toBeInTheDocument();

    // Finished work is struck through; a canceled task is not "done".
    const doneTitle = within(screen.getByRole("region", { name: "Completed" })).getByText("Ship release");
    expect(doneTitle).toHaveClass("line-through");
    expect(within(screen.getByRole("region", { name: "No due date" })).getByText("Old idea")).not.toHaveClass("line-through");
  });

  it("filters by status and searches title, notes and tags", () => {
    render(
      <MemoryRouter>
        <Tasks />
      </MemoryRouter>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(screen.getByRole("region", { name: "Completed" })).toBeInTheDocument();
    expect(screen.queryByText("Renew passport")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "All" }));
    fireEvent.change(screen.getByRole("searchbox", { name: "Search tasks" }), { target: { value: "ADMIN" } });
    expect(screen.getByText("Renew passport")).toBeInTheDocument();
    expect(screen.queryByText("Book flights")).not.toBeInTheDocument();

    fireEvent.change(screen.getByRole("searchbox", { name: "Search tasks" }), { target: { value: "novel" } });
    expect(screen.getByText("Read a novel")).toBeInTheDocument();
    expect(screen.queryByText("Renew passport")).not.toBeInTheDocument();
  });

  it("shows an empty state that resets the filters", () => {
    render(
      <MemoryRouter>
        <Tasks />
      </MemoryRouter>,
    );
    fireEvent.change(screen.getByRole("searchbox", { name: "Search tasks" }), { target: { value: "nothing matches" } });

    expect(screen.getByText("No tasks match these filters")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(screen.getByText("Renew passport")).toBeInTheDocument();
  });

  it("toggles a task through the status-only update mask", async () => {
    updateTask.mockResolvedValueOnce({});
    render(
      <MemoryRouter>
        <Tasks />
      </MemoryRouter>,
    );

    const overdueRow = within(screen.getByRole("region", { name: "Overdue" }));
    fireEvent.click(overdueRow.getByRole("button", { name: "Mark as done" }));

    await waitFor(() => expect(updateTask).toHaveBeenCalledTimes(1));
    expect(updateTask).toHaveBeenCalledWith({
      task: { name: "tasks/renew-passport", status: TaskStatus.DONE },
      updateMask: ["status"],
    });
  });

  it("opens the editor with the clicked task and creates a new one", () => {
    render(
      <MemoryRouter>
        <Tasks />
      </MemoryRouter>,
    );

    fireEvent.click(within(screen.getByRole("region", { name: "Today" })).getByText("Write standup notes"));
    expect(screen.getByTestId("task-editor")).toHaveTextContent("Write standup notes");

    fireEvent.click(screen.getByRole("button", { name: "New task" }));
    expect(screen.getByTestId("task-editor")).toHaveTextContent("create");
    expect(editorSpy).toHaveBeenLastCalledWith(expect.objectContaining({ open: true, task: undefined }));
  });

  it("deletes only after the confirmation dialog", async () => {
    deleteTask.mockResolvedValueOnce({});
    render(
      <MemoryRouter>
        <Tasks />
      </MemoryRouter>,
    );

    fireEvent.click(within(screen.getByRole("region", { name: "Today" })).getByRole("button", { name: "Delete" }));
    const dialog = screen.getByRole("alertdialog");
    expect(dialog).toHaveAccessibleDescription("“Write standup notes” will be removed for good.");
    expect(deleteTask).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(deleteTask).toHaveBeenCalledWith("tasks/write-standup-notes"));
  });

  it("narrows to the sidebar's due bucket and tag", () => {
    render(
      <MemoryRouter initialEntries={["/tasks?bucket=overdue"]}>
        <Tasks />
      </MemoryRouter>,
    );
    expect(screen.getByRole("region", { name: "Overdue" })).toHaveTextContent("Renew passport");
    expect(screen.queryByRole("region", { name: "Today" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Filtered by: Overdue" })).toBeInTheDocument();
  });

  it("narrows to one sidebar tag", () => {
    render(
      <MemoryRouter initialEntries={["/tasks?tag=admin"]}>
        <Tasks />
      </MemoryRouter>,
    );
    expect(screen.getByRole("region", { name: "Overdue" })).toHaveTextContent("Renew passport");
    expect(screen.queryByRole("region", { name: "Today" })).not.toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Completed" })).not.toBeInTheDocument();
  });

  it("explains a load failure instead of an empty list", () => {
    queryState = { isLoading: false, error: new Error("Network down") };
    render(
      <MemoryRouter>
        <Tasks />
      </MemoryRouter>,
    );
    expect(screen.getByText("Network down")).toBeInTheDocument();
  });
});
