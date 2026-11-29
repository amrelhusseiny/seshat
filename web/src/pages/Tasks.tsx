import { Badge, Button, Input, Toggle, ToggleGroup } from "@usememos/ui";
import {
  CalendarClockIcon,
  CheckCircle2Icon,
  CircleIcon,
  ClipboardCheckIcon,
  ListChecksIcon,
  PencilIcon,
  PlusIcon,
  RotateCcwIcon,
  SearchIcon,
  Trash2Icon,
  XIcon,
} from "lucide-react";
import { useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import ConfirmDialog from "@/components/ConfirmDialog";
import TaskEditorDialog from "@/components/Tasks/TaskEditorDialog";
import { dueDateOf, groupTasks, isOverdue, isTaskDone, type TaskGroupKey, taskGroupKey } from "@/components/Tasks/task-groups";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useDeleteTask, useTasks, useUpdateTask } from "@/hooks/useTaskQueries";
import i18n from "@/i18n";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { type Task, TaskPriority, TaskStatus } from "@/types/proto/api/task_service_pb";
import { type Translations, useTranslate } from "@/utils/i18n";

type StatusFilter = "all" | "open" | "done" | "canceled";

const STATUS_FILTERS: { value: StatusFilter; labelKey: Translations }[] = [
  { value: "all", labelKey: "tasks.filter-all" },
  { value: "open", labelKey: "tasks.filter-open" },
  { value: "done", labelKey: "tasks.filter-done" },
  { value: "canceled", labelKey: "tasks.filter-canceled" },
];

const PRIORITY_LABEL: Record<TaskPriority, Translations> = {
  [TaskPriority.UNSPECIFIED]: "tasks.priority-none",
  [TaskPriority.NONE]: "tasks.priority-none",
  [TaskPriority.LOW]: "tasks.priority-low",
  [TaskPriority.MEDIUM]: "tasks.priority-medium",
  [TaskPriority.HIGH]: "tasks.priority-high",
  [TaskPriority.URGENT]: "tasks.priority-urgent",
};

const PRIORITY_TONE: Record<TaskPriority, "neutral" | "warning" | "danger" | "primary"> = {
  [TaskPriority.UNSPECIFIED]: "neutral",
  [TaskPriority.NONE]: "neutral",
  [TaskPriority.LOW]: "neutral",
  [TaskPriority.MEDIUM]: "primary",
  [TaskPriority.HIGH]: "warning",
  [TaskPriority.URGENT]: "danger",
};

const TASK_BUCKETS: TaskGroupKey[] = ["overdue", "today", "upcoming", "no-due-date", "completed"];

const parseBucket = (value: string | null): TaskGroupKey | undefined =>
  TASK_BUCKETS.includes(value as TaskGroupKey) ? (value as TaskGroupKey) : undefined;

const BUCKET_LABEL: Record<TaskGroupKey, Translations> = {
  overdue: "tasks.group-overdue",
  today: "tasks.group-today",
  upcoming: "tasks.group-upcoming",
  "no-due-date": "tasks.group-no-due-date",
  completed: "tasks.group-completed",
};

const formatDue = (task: Task, locale: string): string => {
  const due = dueDateOf(task);
  if (!due) return "";
  const sameYear = due.getFullYear() === new Date().getFullYear();
  return due.toLocaleString(locale, {
    month: "short",
    day: "numeric",
    year: sameYear ? undefined : "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
};

const TaskRow = ({
  task,
  now,
  onEdit,
  onToggle,
  onDelete,
}: {
  task: Task;
  now: Date;
  onEdit: () => void;
  onToggle: () => void;
  onDelete: () => void;
}) => {
  const t = useTranslate();
  const done = isTaskDone(task);
  const overdue = isOverdue(task, now);
  const priority = task.priority === TaskPriority.UNSPECIFIED ? TaskPriority.NONE : task.priority;
  const showPriority = priority !== TaskPriority.NONE;
  return (
    <li className="group flex items-start gap-3 px-3 py-2.5 transition-colors hover:bg-mu-well/60 sm:px-4">
      <button
        type="button"
        onClick={onToggle}
        aria-label={done ? t("tasks.mark-todo") : t("tasks.mark-done")}
        aria-pressed={done}
        className="mu-focus mt-0.5 -m-1 shrink-0 rounded-mu-full border border-transparent p-1 text-mu-text-secondary hover:text-mu-text"
      >
        {done ? <CheckCircle2Icon className="mu-icon text-mu-success" /> : <CircleIcon className="mu-icon" />}
      </button>
      <button type="button" onClick={onEdit} className="mu-focus min-w-0 flex-1 rounded-mu-sm text-left">
        <span className={cn("block truncate mu-body text-mu-text", done && "text-mu-text-secondary line-through")}>{task.title}</span>
        {task.description && <span className="mt-0.5 block truncate mu-caption text-mu-text-secondary">{task.description}</span>}
        <span className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1">
          {task.dueTime && (
            <span
              className={cn(
                "inline-flex items-center gap-1 mu-caption",
                overdue ? "text-mu-danger" : done ? "text-mu-text-secondary" : "text-mu-text-secondary",
              )}
            >
              <CalendarClockIcon className="mu-icon-xs" />
              {formatDue(task, i18n.language)}
            </span>
          )}
          {showPriority && (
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
      <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity focus-within:opacity-100 group-hover:opacity-100 max-sm:opacity-100">
        <Button variant="ghost" size="sm" icon={<PencilIcon />} aria-label={t("common.edit")} onClick={onEdit} />
        <Button variant="ghost" size="sm" icon={<Trash2Icon />} aria-label={t("common.delete")} onClick={onDelete} />
      </div>
    </li>
  );
};

const Tasks = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const { data: tasks = [], isLoading, error } = useTasks(user?.name);
  const updateTask = useUpdateTask(user?.name);
  const deleteTask = useDeleteTask(user?.name);
  const [searchParams, setSearchParams] = useSearchParams();
  const bucket = parseBucket(searchParams.get("bucket"));
  const tagFilter = searchParams.get("tag") ?? "";
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<Task | undefined>(undefined);
  const [editorOpen, setEditorOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<Task | undefined>(undefined);
  const now = new Date();

  // A sidebar bucket is a whole filter of its own, so it overrides the status
  // toggle; picking a status toggle again drops the bucket.
  const effectiveStatus = bucket ? "all" : statusFilter;
  const visibleTasks = useMemo(() => {
    const needle = query.trim().toLocaleLowerCase();
    return tasks.filter((task) => {
      if (bucket) {
        if (taskGroupKey(task, now) !== bucket) return false;
      } else {
        const done = isTaskDone(task);
        if (statusFilter === "open" && (done || task.status === TaskStatus.CANCELED)) return false;
        if (statusFilter === "done" && !done) return false;
        if (statusFilter === "canceled" && task.status !== TaskStatus.CANCELED) return false;
      }
      if (tagFilter && !task.tags.includes(tagFilter)) return false;
      if (!needle) return true;
      return [task.title, task.description, ...task.tags].some((value) => value.toLocaleLowerCase().includes(needle));
    });
  }, [tasks, bucket, tagFilter, statusFilter, query, now]);

  const updateParam = (key: string, value?: string) => {
    setSearchParams(
      (previous) => {
        const params = new URLSearchParams(previous);
        if (value) params.set(key, value);
        else params.delete(key);
        return params;
      },
      { replace: true },
    );
  };

  const clearSidebarFilters = () => {
    setStatusFilter("all");
    setQuery("");
    setSearchParams(
      (previous) => {
        const params = new URLSearchParams(previous);
        params.delete("bucket");
        params.delete("tag");
        return params;
      },
      { replace: true },
    );
  };

  const groups = groupTasks(visibleTasks, now);

  const openCreate = () => {
    setEditing(undefined);
    setEditorOpen(true);
  };

  const openEdit = (task: Task) => {
    setEditing(task);
    setEditorOpen(true);
  };

  const toggleTask = async (task: Task) => {
    const next = isTaskDone(task) ? TaskStatus.TODO : TaskStatus.DONE;
    try {
      await updateTask.mutateAsync({ task: { name: task.name, status: next }, updateMask: ["status"] });
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("tasks.save-failed")));
    }
  };

  const confirmDelete = async () => {
    if (!deleteTarget) return;
    try {
      await deleteTask.mutateAsync(deleteTarget.name);
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("tasks.delete-failed")));
    } finally {
      setDeleteTarget(undefined);
    }
  };

  const filtersActive = effectiveStatus !== "all" || Boolean(bucket) || Boolean(tagFilter) || query.trim() !== "";

  return (
    <section className="mx-auto flex w-full max-w-4xl flex-col gap-6 pb-10">
      <div className="flex flex-col gap-3 border-b border-mu-line pb-5 sm:flex-row sm:items-end sm:justify-between">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <ClipboardCheckIcon className="mu-icon text-mu-text-secondary" />
            <h1 className="mu-heading tracking-normal text-mu-text">{t("tasks.title")}</h1>
          </div>
          <p className="max-w-2xl mu-body text-mu-text-secondary">{t("tasks.subtitle")}</p>
        </div>
        <Button variant="primary" icon={<PlusIcon />} onClick={openCreate}>
          {t("tasks.new")}
        </Button>
      </div>

      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <ToggleGroup
          value={[effectiveStatus]}
          onValueChange={([next]) => {
            if (!next) return;
            setStatusFilter(next as StatusFilter);
            updateParam("bucket");
          }}
          aria-label={t("tasks.filter-label")}
        >
          {STATUS_FILTERS.map((filter) => (
            <Toggle key={filter.value} value={filter.value}>
              {t(filter.labelKey)}
            </Toggle>
          ))}
        </ToggleGroup>
        <div className="sm:w-64">
          <Input
            size="sm"
            type="search"
            value={query}
            placeholder={t("tasks.search-placeholder")}
            aria-label={t("tasks.search-placeholder")}
            prefix={<SearchIcon />}
            onChange={(event) => setQuery(event.target.value)}
          />
        </div>
      </div>

      {(bucket || tagFilter) && (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="mu-caption text-mu-text-secondary">{t("tasks.filtered-by")}</span>
          {bucket && (
            <button
              type="button"
              onClick={() => updateParam("bucket")}
              aria-label={`${t("tasks.filtered-by")}: ${t(BUCKET_LABEL[bucket])}`}
              className="mu-focus inline-flex items-center gap-1 rounded-mu-full border border-mu-line bg-mu-well px-2 py-0.5 mu-caption text-mu-text-secondary hover:text-mu-text"
            >
              {t(BUCKET_LABEL[bucket])}
              <XIcon className="mu-icon-xs" />
            </button>
          )}
          {tagFilter && (
            <button
              type="button"
              onClick={() => updateParam("tag")}
              aria-label={`${t("tasks.filtered-by")}: #${tagFilter}`}
              className="mu-focus inline-flex items-center gap-1 rounded-mu-full border border-mu-line bg-mu-well px-2 py-0.5 mu-caption text-mu-text-secondary hover:text-mu-text"
            >
              #{tagFilter}
              <XIcon className="mu-icon-xs" />
            </button>
          )}
        </div>
      )}

      {error ? (
        <p className="rounded-mu-lg border border-mu-line bg-mu-canvas p-6 mu-body text-mu-danger">
          {getErrorMessage(error, t("tasks.load-failed"))}
        </p>
      ) : isLoading ? (
        <div className="flex flex-col gap-2" aria-hidden="true">
          {[0, 1, 2].map((row) => (
            <div key={row} className="h-14 animate-pulse rounded-mu-lg border border-mu-line bg-mu-well/40" />
          ))}
        </div>
      ) : groups.length === 0 ? (
        <div className="flex flex-col items-center gap-2 rounded-mu-lg border border-dashed border-mu-line px-6 py-14 text-center">
          <ListChecksIcon className="mu-icon text-mu-text-secondary" />
          <h2 className="mu-title text-mu-text">{filtersActive ? t("tasks.empty-filtered-title") : t("tasks.empty-title")}</h2>
          <p className="max-w-sm mu-body text-mu-text-secondary">
            {filtersActive ? t("tasks.empty-filtered-description") : t("tasks.empty-description")}
          </p>
          {filtersActive ? (
            <Button variant="neutral" icon={<RotateCcwIcon />} className="mt-2" onClick={clearSidebarFilters}>
              {t("tasks.clear-filters")}
            </Button>
          ) : (
            <Button variant="primary" icon={<PlusIcon />} className="mt-2" onClick={openCreate}>
              {t("tasks.new")}
            </Button>
          )}
        </div>
      ) : (
        <div className="flex flex-col gap-6">
          {groups.map((group) => (
            <section key={group.key} className="flex flex-col gap-2" aria-label={t(group.titleKey)}>
              <div className="flex items-center gap-2">
                <h2 className="seshat-micro">{t(group.titleKey)}</h2>
                <span className="seshat-micro tabular-nums">{group.tasks.length}</span>
              </div>
              <ul className="seshat-card divide-y divide-mu-line overflow-hidden rounded-mu-lg border border-mu-line bg-mu-canvas">
                {group.tasks.map((task) => (
                  <TaskRow
                    key={task.name}
                    task={task}
                    now={now}
                    onEdit={() => openEdit(task)}
                    onToggle={() => void toggleTask(task)}
                    onDelete={() => setDeleteTarget(task)}
                  />
                ))}
              </ul>
            </section>
          ))}
        </div>
      )}

      <TaskEditorDialog open={editorOpen} onOpenChange={setEditorOpen} viewerName={user?.name} task={editing} />
      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => !open && setDeleteTarget(undefined)}
        title={t("tasks.delete-title")}
        description={deleteTarget ? t("tasks.delete-description", { title: deleteTarget.title }) : undefined}
        confirmLabel={t("common.delete")}
        cancelLabel={t("common.cancel")}
        confirmVariant="danger"
        onConfirm={confirmDelete}
      />
    </section>
  );
};

export default Tasks;
