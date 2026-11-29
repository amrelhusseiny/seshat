import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import CalendarSidebarContent from "@/components/AppSidebar/CalendarSidebarContent";
import TasksSidebarContent from "@/components/AppSidebar/TasksSidebarContent";
import { CalendarEventSchema } from "@/types/proto/api/calendar_service_pb";
import { TaskPriority, TaskSchema, TaskStatus } from "@/types/proto/api/task_service_pb";

const now = new Date();
const at = (offsetDays: number) => {
  const date = new Date(now.getFullYear(), now.getMonth(), now.getDate() + offsetDays, 12);
  return date;
};

const tasks = [
  create(TaskSchema, {
    name: "tasks/overdue",
    title: "Renew passport",
    status: TaskStatus.TODO,
    priority: TaskPriority.NONE,
    tags: ["admin"],
    dueTime: timestampFromDate(at(-1)),
  }),
  create(TaskSchema, {
    name: "tasks/today",
    title: "Write standup notes",
    status: TaskStatus.TODO,
    priority: TaskPriority.NONE,
    tags: ["admin", "work/deep"],
    dueTime: timestampFromDate(at(0)),
  }),
  create(TaskSchema, {
    name: "tasks/done",
    title: "Ship release",
    status: TaskStatus.DONE,
    priority: TaskPriority.NONE,
    tags: [],
  }),
];

const eventDay = new Date(now.getFullYear(), now.getMonth(), 15, 10);
const pad = (value: number) => String(value).padStart(2, "0");
const monthValue = (date: Date) => `${date.getFullYear()}-${pad(date.getMonth() + 1)}`;
const dayValue = (date: Date) => `${monthValue(date)}-${pad(date.getDate())}`;
const events = [
  create(CalendarEventSchema, {
    name: "calendar-events/review",
    title: "Design review",
    startTime: timestampFromDate(eventDay),
    endTime: timestampFromDate(new Date(eventDay.getTime() + 3_600_000)),
  }),
];

vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key }));
vi.mock("@/i18n", () => ({ default: { language: "en" } }));
vi.mock("@/hooks/useCurrentUser", () => ({ default: () => ({ name: "users/steven", username: "steven" }) }));
vi.mock("@/contexts/AppSidebarContext", () => ({ useAppSidebar: () => ({ setMobileOpen: vi.fn() }) }));
vi.mock("@/hooks/useTaskQueries", () => ({
  useTasks: () => ({ data: tasks, isLoading: false }),
}));
vi.mock("@/hooks/useCalendarEventQueries", () => ({
  useCalendarEvents: () => ({ data: events }),
}));

const LocationProbe = () => {
  const location = useLocation();
  return <output data-testid="search">{location.search}</output>;
};

describe("task and calendar sidebars", () => {
  it("narrows the task list by due bucket and tag", () => {
    render(
      <MemoryRouter initialEntries={["/tasks"]}>
        <TasksSidebarContent />
        <LocationProbe />
      </MemoryRouter>,
    );

    expect(screen.getByRole("button", { name: /admin/ })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /tasks.group-overdue/ }));
    expect(screen.getByTestId("search")).toHaveTextContent("?bucket=overdue");

    fireEvent.click(screen.getByRole("button", { name: /tasks.group-overdue/ }));
    expect(screen.getByTestId("search")).toHaveTextContent("");

    fireEvent.click(screen.getByRole("button", { name: /admin/ }));
    expect(screen.getByTestId("search")).toHaveTextContent("?tag=admin");
  });

  it("moves the calendar month and day from the mini navigator", () => {
    render(
      <MemoryRouter initialEntries={[`/calendar?date=${dayValue(eventDay)}`]}>
        <CalendarSidebarContent />
        <LocationProbe />
      </MemoryRouter>,
    );

    expect(screen.getByText("Design review")).toBeInTheDocument();

    const nextMonth = new Date(now.getFullYear(), now.getMonth() + 1, 1);
    fireEvent.click(screen.getByRole("button", { name: "calendar-events.next" }));
    expect(screen.getByTestId("search")).toHaveTextContent(`date=${dayValue(nextMonth)}`);

    fireEvent.click(screen.getByRole("button", { name: "calendar-events.sidebar-today" }));
    expect(screen.getByTestId("search")).toHaveTextContent(`date=${monthValue(now)}-01`);

    const targetDay = new Date(now.getFullYear(), now.getMonth(), 20);
    fireEvent.click(
      screen.getByRole("button", { name: targetDay.toLocaleDateString("en", { month: "long", day: "numeric", year: "numeric" }) }),
    );
    expect(screen.getByTestId("search")).toHaveTextContent(`date=${dayValue(targetDay)}`);
  });
});
