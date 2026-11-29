import { AlarmClockIcon, CalendarClockIcon, CalendarDaysIcon, CheckCircle2Icon, CircleIcon, HashIcon, type LucideIcon } from "lucide-react";
import { useMemo } from "react";
import { useSearchParams } from "react-router-dom";
import { type TaskGroupKey, taskGroupCounts } from "@/components/Tasks/task-groups";
import { useAppSidebar } from "@/contexts/AppSidebarContext";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useTasks } from "@/hooks/useTaskQueries";
import { useTranslate } from "@/utils/i18n";
import SidebarRow from "./SidebarRow";
import SidebarSection, { SIDEBAR_SECTION_STACK_CLASSES } from "./SidebarSection";

/** The due buckets a task list can be narrowed to, in the order the list shows them. */
const BUCKETS: {
  key: TaskGroupKey;
  labelKey: "tasks.group-overdue" | "tasks.group-today" | "tasks.group-upcoming" | "tasks.group-no-due-date" | "tasks.group-completed";
  icon: LucideIcon;
}[] = [
  { key: "overdue", labelKey: "tasks.group-overdue", icon: AlarmClockIcon },
  { key: "today", labelKey: "tasks.group-today", icon: CalendarClockIcon },
  { key: "upcoming", labelKey: "tasks.group-upcoming", icon: CalendarDaysIcon },
  { key: "no-due-date", labelKey: "tasks.group-no-due-date", icon: CircleIcon },
  { key: "completed", labelKey: "tasks.group-completed", icon: CheckCircle2Icon },
];

/** How many tag rows a busy sidebar shows before it stops being a glance. */
const MAX_TAG_ROWS = 8;

const TasksSidebarContent = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const { setMobileOpen } = useAppSidebar();
  const [searchParams, setSearchParams] = useSearchParams();
  const now = new Date();
  const { data: tasks = [], isLoading } = useTasks(user?.name, { enabled: Boolean(user) });

  const counts = useMemo(() => taskGroupCounts(tasks, now), [tasks, now]);
  const tags = useMemo(() => {
    const byTag = new Map<string, number>();
    for (const task of tasks) {
      for (const tag of task.tags) {
        if (tag) byTag.set(tag, (byTag.get(tag) ?? 0) + 1);
      }
    }
    return [...byTag.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).slice(0, MAX_TAG_ROWS);
  }, [tasks]);

  const bucket = searchParams.get("bucket");
  const tagFilter = searchParams.get("tag") ?? "";

  const setParam = (key: string, value?: string) => {
    setSearchParams(
      (previous) => {
        const params = new URLSearchParams(previous);
        if (value) params.set(key, value);
        else params.delete(key);
        return params;
      },
      { replace: true },
    );
    setMobileOpen(false);
  };

  if (isLoading) return null;

  if (tasks.length === 0) {
    return (
      <SidebarSection label={t("tasks.sidebar-due")}>
        <p className="px-3 py-1 mu-caption text-mu-text-secondary">{t("tasks.sidebar-empty")}</p>
      </SidebarSection>
    );
  }

  return (
    <div className={SIDEBAR_SECTION_STACK_CLASSES}>
      <SidebarSection label={t("tasks.sidebar-due")}>
        {BUCKETS.filter((item) => counts[item.key] > 0).map((item) => (
          <SidebarRow
            key={item.key}
            icon={item.icon}
            label={t(item.labelKey)}
            count={counts[item.key]}
            state={bucket === item.key ? "checked" : "idle"}
            onClick={() => setParam("bucket", bucket === item.key ? undefined : item.key)}
          />
        ))}
      </SidebarSection>
      {tags.length > 0 && (
        <SidebarSection label={t("common.tags")}>
          {tags.map(([tag, count]) => (
            <SidebarRow
              key={tag}
              icon={HashIcon}
              label={tag}
              count={count}
              state={tagFilter === tag ? "checked" : "idle"}
              onClick={() => setParam("tag", tagFilter === tag ? undefined : tag)}
            />
          ))}
        </SidebarSection>
      )}
    </div>
  );
};

export default TasksSidebarContent;
