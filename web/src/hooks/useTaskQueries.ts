import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { taskServiceClient } from "@/connect";
import { ListTasksRequestSchema, type Task, TaskPriority, TaskSchema, TaskStatus } from "@/types/proto/api/task_service_pb";

const TASK_PAGE_SIZE = 500;
/** A hard ceiling so a broken page token cannot make the client loop forever. */
const MAX_TASK_PAGES = 20;

export const taskKeys = {
  all: ["tasks"] as const,
  lists: () => [...taskKeys.all, "list"] as const,
  list: (viewerName: string) => [...taskKeys.lists(), viewerName] as const,
};

export type TaskDraft = {
  title: string;
  description?: string;
  status?: TaskStatus;
  priority?: TaskPriority;
  dueTime?: Date;
  tags?: string[];
};

export type UpdateTaskVariables = {
  task: Partial<Task> & Pick<Task, "name">;
  updateMask: string[];
};

const upsertTask = (tasks: Task[] | undefined, task: Task): Task[] => {
  if (!tasks) return [task];
  const index = tasks.findIndex((candidate) => candidate.name === task.name);
  if (index === -1) return [task, ...tasks];
  const next = [...tasks];
  next[index] = task;
  return next;
};

/** Lists every task of the signed-in user, draining the pages the server returns. */
export function useTasks(viewerName: string | undefined, options?: { enabled?: boolean }) {
  return useQuery({
    queryKey: taskKeys.list(viewerName ?? ""),
    queryFn: async () => {
      const tasks: Task[] = [];
      let pageToken = "";
      for (let page = 0; page < MAX_TASK_PAGES; page++) {
        const response = await taskServiceClient.listTasks(
          create(ListTasksRequestSchema, {
            pageSize: TASK_PAGE_SIZE,
            pageToken,
          }),
        );
        tasks.push(...response.tasks);
        pageToken = response.nextPageToken;
        if (!pageToken) break;
      }
      return tasks;
    },
    enabled: Boolean(viewerName) && (options?.enabled ?? true),
  });
}

export function useCreateTask(viewerName: string | undefined) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (draft: TaskDraft) => {
      return await taskServiceClient.createTask({
        task: create(TaskSchema, {
          title: draft.title,
          description: draft.description ?? "",
          status: draft.status ?? TaskStatus.TODO,
          priority: draft.priority ?? TaskPriority.NONE,
          dueTime: draft.dueTime ? timestampFromDate(draft.dueTime) : undefined,
          tags: draft.tags ?? [],
        }),
      });
    },
    onSuccess: (task) => {
      queryClient.setQueryData<Task[]>(taskKeys.list(viewerName ?? ""), (tasks) => upsertTask(tasks, task));
    },
  });
}

export function useUpdateTask(viewerName: string | undefined) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ task, updateMask }: UpdateTaskVariables) => {
      return await taskServiceClient.updateTask({
        task: create(TaskSchema, task as Record<string, unknown>),
        updateMask: create(FieldMaskSchema, { paths: updateMask }),
      });
    },
    onSuccess: (task) => {
      queryClient.setQueryData<Task[]>(taskKeys.list(viewerName ?? ""), (tasks) => upsertTask(tasks, task));
    },
  });
}

export function useDeleteTask(viewerName: string | undefined) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (name: string) => {
      await taskServiceClient.deleteTask({ name });
      return name;
    },
    onSuccess: (name) => {
      queryClient.setQueryData<Task[]>(taskKeys.list(viewerName ?? ""), (tasks) => (tasks ?? []).filter((task) => task.name !== name));
    },
  });
}
