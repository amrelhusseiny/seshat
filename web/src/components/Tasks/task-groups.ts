import { timestampDate } from "@bufbuild/protobuf/wkt";
import dayjs from "dayjs";
import { type Task, TaskStatus } from "@/types/proto/api/task_service_pb";
import type { Translations } from "@/utils/i18n";

/** The list's due buckets, in the order a day is planned. */
export type TaskGroupKey = "overdue" | "today" | "upcoming" | "no-due-date" | "completed";

export interface TaskGroup {
  key: TaskGroupKey;
  titleKey: Translations;
  tasks: Task[];
}

export const dueDateOf = (task: Task): Date | undefined => (task.dueTime ? timestampDate(task.dueTime) : undefined);

/** A task is finished only when its status is DONE; CANCELED stays visible as closed. */
export const isTaskDone = (task: Task): boolean => task.status === TaskStatus.DONE;

export const isOverdue = (task: Task, now: Date): boolean => {
  const due = dueDateOf(task);
  return Boolean(due) && !isTaskDone(task) && due!.getTime() < now.getTime();
};

/** The bucket a task falls in, or undefined when the grouping would drop it. */
export const taskGroupKey = (task: Task, now: Date): TaskGroupKey => {
  if (isTaskDone(task)) return "completed";
  const due = dueDateOf(task);
  if (!due) return "no-due-date";
  const todayStart = dayjs(now).startOf("day");
  if (dayjs(due).isBefore(todayStart)) return "overdue";
  if (dayjs(due).isBefore(todayStart.add(1, "day"))) return "today";
  return "upcoming";
};

export const groupTasks = (tasks: Task[], now: Date): TaskGroup[] => {
  const groups: TaskGroup[] = [
    { key: "overdue", titleKey: "tasks.group-overdue", tasks: [] },
    { key: "today", titleKey: "tasks.group-today", tasks: [] },
    { key: "upcoming", titleKey: "tasks.group-upcoming", tasks: [] },
    { key: "no-due-date", titleKey: "tasks.group-no-due-date", tasks: [] },
    { key: "completed", titleKey: "tasks.group-completed", tasks: [] },
  ];
  const byKey = new Map(groups.map((group) => [group.key, group]));
  for (const task of tasks) {
    byKey.get(taskGroupKey(task, now))?.tasks.push(task);
  }
  return groups.filter((group) => group.tasks.length > 0);
};

/** Counts per bucket, including the empty ones, for a sidebar summary. */
export const taskGroupCounts = (tasks: Task[], now: Date): Record<TaskGroupKey, number> => {
  const counts: Record<TaskGroupKey, number> = { overdue: 0, today: 0, upcoming: 0, "no-due-date": 0, completed: 0 };
  for (const task of tasks) counts[taskGroupKey(task, now)] += 1;
  return counts;
};
