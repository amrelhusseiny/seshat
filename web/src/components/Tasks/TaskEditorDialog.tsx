import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Button, Dialog, Field, Input, Select, Textarea } from "@usememos/ui";
import { useEffect, useState } from "react";
import { useFieldErrors } from "@/hooks/useFieldErrors";
import { useCreateTask, useUpdateTask } from "@/hooks/useTaskQueries";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast, toast } from "@/lib/toast";
import { type Task, TaskPriority, TaskStatus } from "@/types/proto/api/task_service_pb";
import { useTranslate } from "@/utils/i18n";

const STATUS_KEY: Record<TaskStatus, "tasks.status-todo" | "tasks.status-in-progress" | "tasks.status-done" | "tasks.status-canceled"> = {
  [TaskStatus.UNSPECIFIED]: "tasks.status-todo",
  [TaskStatus.TODO]: "tasks.status-todo",
  [TaskStatus.IN_PROGRESS]: "tasks.status-in-progress",
  [TaskStatus.DONE]: "tasks.status-done",
  [TaskStatus.CANCELED]: "tasks.status-canceled",
};

const PRIORITY_KEY: Record<
  TaskPriority,
  "tasks.priority-none" | "tasks.priority-low" | "tasks.priority-medium" | "tasks.priority-high" | "tasks.priority-urgent"
> = {
  [TaskPriority.UNSPECIFIED]: "tasks.priority-none",
  [TaskPriority.NONE]: "tasks.priority-none",
  [TaskPriority.LOW]: "tasks.priority-low",
  [TaskPriority.MEDIUM]: "tasks.priority-medium",
  [TaskPriority.HIGH]: "tasks.priority-high",
  [TaskPriority.URGENT]: "tasks.priority-urgent",
};

const SELECTABLE_STATUSES = [TaskStatus.TODO, TaskStatus.IN_PROGRESS, TaskStatus.DONE, TaskStatus.CANCELED] as const;

const SELECTABLE_PRIORITIES = [TaskPriority.NONE, TaskPriority.LOW, TaskPriority.MEDIUM, TaskPriority.HIGH, TaskPriority.URGENT] as const;

/** `datetime-local` wants `YYYY-MM-DDTHH:mm` in local time, never a UTC string. */
const toDateTimeInputValue = (date: Date): string => {
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
};

const fromDateTimeInputValue = (value: string): Date | undefined => {
  if (!value) return undefined;
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? undefined : parsed;
};

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  viewerName: string | undefined;
  /** Absent when the dialog creates a task. */
  task?: Task;
  /** Seeds the due field of a new task, such as the day whose cell was clicked. */
  defaultDueTime?: Date;
  /** Seeds a new task from what the caller already holds, such as the memo being written. */
  initialTitle?: string;
  initialDescription?: string;
  initialTags?: readonly string[];
  /** Reports the created task, so a caller outside the Tasks page can refer to it. */
  onCreated?: (task: Task) => void;
}

const TaskEditorDialog = ({
  open,
  onOpenChange,
  viewerName,
  task,
  defaultDueTime,
  initialTitle,
  initialDescription,
  initialTags,
  onCreated,
}: Props) => {
  const t = useTranslate();
  const fieldErrors = useFieldErrors<"title">();
  const createTask = useCreateTask(viewerName);
  const updateTask = useUpdateTask(viewerName);
  const isEditing = Boolean(task);
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [status, setStatus] = useState<TaskStatus>(TaskStatus.TODO);
  const [priority, setPriority] = useState<TaskPriority>(TaskPriority.NONE);
  const [due, setDue] = useState("");
  const [tags, setTags] = useState("");
  const saving = createTask.isPending || updateTask.isPending;

  // Every opening starts from the task it edits, never from the last session's leftover text.
  useEffect(() => {
    if (!open) return;
    fieldErrors.clear("title");
    setTitle(task?.title ?? initialTitle ?? "");
    setDescription(task?.description ?? initialDescription ?? "");
    setStatus(task?.status ?? TaskStatus.TODO);
    setPriority(task?.priority ?? TaskPriority.NONE);
    const dueDate = task?.dueTime ? timestampDate(task.dueTime) : defaultDueTime;
    setDue(dueDate ? toDateTimeInputValue(dueDate) : "");
    setTags((task?.tags ?? initialTags ?? []).join(", "));
    // fieldErrors is stable per dialog; re-running on it would reset typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, task, defaultDueTime, initialTitle, initialDescription, initialTags]);

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const trimmed = title.trim();
    if (!trimmed) {
      fieldErrors.set("title", t("tasks.field-title-required"));
      return;
    }
    const dueTime = fromDateTimeInputValue(due);
    const tagList = tags
      .split(",")
      .map((tag) => tag.trim())
      .filter(Boolean);
    try {
      if (task) {
        await updateTask.mutateAsync({
          task: {
            name: task.name,
            title: trimmed,
            description,
            status,
            priority,
            dueTime: dueTime ? timestampFromDate(dueTime) : undefined,
            tags: tagList,
          },
          updateMask: ["title", "description", "status", "priority", "due_time", "tags"],
        });
        toast.add({ title: t("tasks.updated"), type: "success" });
      } else {
        const created = await createTask.mutateAsync({ title: trimmed, description, status, priority, dueTime, tags: tagList });
        onCreated?.(created);
        toast.add({ title: t("tasks.created"), type: "success" });
      }
      onOpenChange(false);
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("tasks.save-failed")));
    }
  };

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Popup closeLabel={t("common.close")} className="sm:[--mu-dialog-width:32.5rem]">
        <form className="flex flex-col gap-4" onSubmit={handleSubmit}>
          <Dialog.Title>{isEditing ? t("tasks.form-edit-title") : t("tasks.form-create-title")}</Dialog.Title>
          <Dialog.Description>{t("tasks.form-description")}</Dialog.Description>
          <Field.Root invalid={Boolean(fieldErrors.errors.title)}>
            <Field.Label>{t("tasks.field-title")}</Field.Label>
            <Input
              autoFocus
              value={title}
              placeholder={t("tasks.field-title-placeholder")}
              onChange={(event) => {
                setTitle(event.target.value);
                fieldErrors.clear("title");
              }}
            />
            {fieldErrors.errors.title && <Field.Error match>{fieldErrors.errors.title}</Field.Error>}
          </Field.Root>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field.Root>
              <Field.Label>{t("tasks.field-status")}</Field.Label>
              <Select.Root
                items={Object.fromEntries(SELECTABLE_STATUSES.map((value) => [String(value), t(STATUS_KEY[value])]))}
                value={String(status)}
                onValueChange={(value) => setStatus(Number(value) as TaskStatus)}
              >
                <Select.Trigger>
                  <Select.Value />
                </Select.Trigger>
                <Select.Popup>
                  {SELECTABLE_STATUSES.map((value) => (
                    <Select.Item key={value} value={String(value)}>
                      {t(STATUS_KEY[value])}
                    </Select.Item>
                  ))}
                </Select.Popup>
              </Select.Root>
            </Field.Root>
            <Field.Root>
              <Field.Label>{t("tasks.field-priority")}</Field.Label>
              <Select.Root
                items={Object.fromEntries(SELECTABLE_PRIORITIES.map((value) => [String(value), t(PRIORITY_KEY[value])]))}
                value={String(priority)}
                onValueChange={(value) => setPriority(Number(value) as TaskPriority)}
              >
                <Select.Trigger>
                  <Select.Value />
                </Select.Trigger>
                <Select.Popup>
                  {SELECTABLE_PRIORITIES.map((value) => (
                    <Select.Item key={value} value={String(value)}>
                      {t(PRIORITY_KEY[value])}
                    </Select.Item>
                  ))}
                </Select.Popup>
              </Select.Root>
            </Field.Root>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field.Root>
              <Field.Label>{t("tasks.field-due")}</Field.Label>
              <Input type="datetime-local" value={due} onChange={(event) => setDue(event.target.value)} />
              <Field.Description>{t("tasks.field-due-description")}</Field.Description>
            </Field.Root>
            <Field.Root>
              <Field.Label>{t("tasks.field-tags")}</Field.Label>
              <Input value={tags} placeholder={t("tasks.field-tags-placeholder")} onChange={(event) => setTags(event.target.value)} />
            </Field.Root>
          </div>
          <Field.Root>
            <Field.Label>{t("tasks.field-description")}</Field.Label>
            <Textarea
              rows={4}
              value={description}
              placeholder={t("tasks.field-description-placeholder")}
              onChange={(event) => setDescription(event.target.value)}
            />
          </Field.Root>
          <Dialog.Footer>
            <Dialog.Close render={<Button variant="ghost" type="button" />}>{t("common.cancel")}</Dialog.Close>
            <Button variant="primary" type="submit" loading={saving} loadingLabel={t("common.save")}>
              {isEditing ? t("common.save") : t("common.create")}
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
};

export default TaskEditorDialog;
