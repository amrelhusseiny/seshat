import { Button, Toggle, ToggleGroup } from "@usememos/ui";
import { CalendarDaysIcon, ChevronLeftIcon, ChevronRightIcon, PlusIcon } from "lucide-react";
import { useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import ConfirmDialog from "@/components/ConfirmDialog";
import AgendaView from "@/components/EventCalendar/AgendaView";
import DayView from "@/components/EventCalendar/DayView";
import {
  addDays,
  addMonths,
  formatDayTitle,
  formatMonthTitle,
  formatWeekTitle,
  parseDateInputValue,
  startOfDay,
  startOfMonth,
  startOfWeek,
  toDateInputValue,
} from "@/components/EventCalendar/date";
import EventEditorDialog from "@/components/EventCalendar/EventEditorDialog";
import MonthView from "@/components/EventCalendar/MonthView";
import WeekView from "@/components/EventCalendar/WeekView";
import { useCalendarEvents, useDeleteCalendarEvent } from "@/hooks/useCalendarEventQueries";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useElementWidth } from "@/hooks/useElementWidth";
import i18n from "@/i18n";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast, toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { type Translations, useTranslate } from "@/utils/i18n";

type CalendarViewMode = "day" | "week" | "month" | "agenda";

const VIEWS: { value: CalendarViewMode; labelKey: Translations }[] = [
  { value: "day", labelKey: "calendar-events.view-day" },
  { value: "week", labelKey: "calendar-events.view-week" },
  { value: "month", labelKey: "calendar-events.view-month" },
  { value: "agenda", labelKey: "calendar-events.view-agenda" },
];

const parseView = (value: string | null): CalendarViewMode => (value === "day" || value === "week" || value === "agenda" ? value : "month");

interface EditorState {
  open: boolean;
  event?: CalendarEvent;
  defaultStart?: Date;
  defaultEnd?: Date;
}

/** The hour a new event from a button or a day cell starts on. */
const defaultHourOn = (day: Date): Date => new Date(day.getFullYear(), day.getMonth(), day.getDate(), 9);

const CalendarEvents = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const [pageRef, pageWidth] = useElementWidth<HTMLElement>();
  const [searchParams, setSearchParams] = useSearchParams();
  const view = parseView(searchParams.get("view"));
  const dateParam = searchParams.get("date");
  const anchor = useMemo(() => parseDateInputValue(dateParam ?? "") ?? startOfDay(new Date()), [dateParam]);
  const today = useMemo(() => startOfDay(new Date()), []);
  // A week squeezed into a phone's width reads as a list of days, the way Google
  // Calendar and FullCalendar's list week do. A sidebar leaves even a tablet narrow.
  const narrow = pageWidth > 0 && pageWidth < 600;
  const weekDays = useMemo(() => {
    const start = startOfWeek(anchor);
    return Array.from({ length: 7 }, (_, index) => addDays(start, index));
  }, [anchor]);

  const { rangeStart, rangeEnd } = useMemo(() => {
    if (view === "day") {
      const start = startOfDay(anchor);
      return { rangeStart: start, rangeEnd: addDays(start, 1) };
    }
    if (view === "week") {
      const start = startOfWeek(anchor);
      return { rangeStart: start, rangeEnd: addDays(start, 7) };
    }
    if (view === "agenda") {
      const start = startOfMonth(anchor);
      return { rangeStart: start, rangeEnd: addMonths(start, 1) };
    }
    const start = startOfWeek(startOfMonth(anchor));
    return { rangeStart: start, rangeEnd: addDays(start, 42) };
  }, [view, anchor]);

  const { data: events = [], isLoading, error } = useCalendarEvents(user?.name, rangeStart, rangeEnd);
  const deleteEvent = useDeleteCalendarEvent(user?.name, rangeStart, rangeEnd);
  const [editor, setEditor] = useState<EditorState>({ open: false });
  const [deleteTarget, setDeleteTarget] = useState<CalendarEvent | undefined>(undefined);

  const updateParams = (nextView: CalendarViewMode, nextDate: Date) => {
    setSearchParams(
      (previous) => {
        const params = new URLSearchParams(previous);
        params.set("view", nextView);
        params.set("date", toDateInputValue(nextDate));
        return params;
      },
      { replace: true },
    );
  };

  const shift = (direction: 1 | -1) => {
    const nextDate =
      view === "day" ? addDays(anchor, direction) : view === "week" ? addDays(anchor, direction * 7) : addMonths(anchor, direction);
    updateParams(view, nextDate);
  };

  const title =
    view === "day"
      ? formatDayTitle(anchor, i18n.language)
      : view === "week"
        ? formatWeekTitle(startOfWeek(anchor), i18n.language)
        : formatMonthTitle(anchor, i18n.language);

  const openCreate = (start: Date, end?: Date) => {
    setEditor({ open: true, defaultStart: start, defaultEnd: end });
  };

  const openEdit = (event: CalendarEvent) => {
    setEditor({ open: true, event });
  };

  const confirmDelete = async () => {
    if (!deleteTarget) return;
    try {
      await deleteEvent.mutateAsync(deleteTarget.name);
      toast.add({ title: t("calendar-events.deleted"), type: "success" });
    } catch (deleteError) {
      showErrorToast(getErrorMessage(deleteError, t("calendar-events.delete-failed")));
    } finally {
      setDeleteTarget(undefined);
    }
  };

  return (
    <section ref={pageRef} className="mx-auto flex w-full max-w-7xl flex-col gap-4 pb-10">
      <div className="flex flex-col gap-3 border-b border-mu-line pb-4 lg:flex-row lg:items-end lg:justify-between">
        <div className="min-w-0 space-y-1">
          <div className="flex items-center gap-2 text-mu-text-secondary">
            <CalendarDaysIcon className="mu-icon" />
            <span className="mu-label">{t("calendar-events.title")}</span>
          </div>
          <div className="flex min-w-0 flex-wrap items-center gap-1">
            <Button
              variant="ghost"
              size="sm"
              icon={<ChevronLeftIcon />}
              aria-label={t("calendar-events.previous")}
              onClick={() => shift(-1)}
            />
            <h1 className="truncate mu-heading tracking-normal text-mu-text" aria-live="polite">
              {title}
            </h1>
            <Button variant="ghost" size="sm" icon={<ChevronRightIcon />} aria-label={t("calendar-events.next")} onClick={() => shift(1)} />
            <Button variant="neutral" size="sm" className="ms-1" onClick={() => updateParams(view, today)}>
              {t("common.today")}
            </Button>
          </div>
          <p className="max-w-2xl mu-body text-mu-text-secondary">{t("calendar-events.subtitle")}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <ToggleGroup
            value={[view]}
            onValueChange={([next]) => next && updateParams(next as CalendarViewMode, anchor)}
            aria-label={t("calendar-events.view")}
          >
            {VIEWS.map((option) => (
              <Toggle key={option.value} value={option.value}>
                {t(option.labelKey)}
              </Toggle>
            ))}
          </ToggleGroup>
          <Button variant="primary" icon={<PlusIcon />} onClick={() => openCreate(defaultHourOn(anchor))}>
            {t("calendar-events.new")}
          </Button>
        </div>
      </div>

      {error ? (
        <p className="rounded-mu-lg border border-mu-line bg-mu-canvas p-6 mu-body text-mu-danger">
          {getErrorMessage(error, t("calendar-events.load-failed"))}
        </p>
      ) : isLoading ? (
        <div
          className={cn(
            "grid gap-px overflow-hidden rounded-mu-lg border border-mu-line bg-mu-line",
            view === "day" ? "grid-cols-1" : "grid-cols-7",
          )}
          aria-hidden="true"
        >
          {Array.from({ length: view === "day" ? 1 : 35 }, (_, index) => (
            <div key={index} className="h-16 animate-pulse bg-mu-well/40 sm:h-24" />
          ))}
        </div>
      ) : view === "day" ? (
        <DayView anchor={anchor} today={today} events={events} onCreateAt={openCreate} onEditEvent={openEdit} />
      ) : view === "week" ? (
        narrow ? (
          <AgendaView
            anchor={anchor}
            today={today}
            days={weekDays}
            events={events}
            onCreateAt={openCreate}
            onEditEvent={openEdit}
            emptyTitleKey="calendar-events.empty-week-title"
            emptyDescriptionKey="calendar-events.empty-week-description"
          />
        ) : (
          <WeekView anchor={anchor} today={today} events={events} onCreateAt={openCreate} onEditEvent={openEdit} />
        )
      ) : view === "agenda" ? (
        <AgendaView anchor={anchor} today={today} events={events} onCreateAt={openCreate} onEditEvent={openEdit} />
      ) : (
        <MonthView
          anchor={anchor}
          today={today}
          events={events}
          onCreateAt={openCreate}
          onEditEvent={openEdit}
          onOpenDay={(day) => updateParams("agenda", day)}
        />
      )}

      <EventEditorDialog
        open={editor.open}
        onOpenChange={(open) => setEditor((previous) => ({ ...previous, open }))}
        viewerName={user?.name}
        event={editor.event}
        defaultStart={editor.defaultStart}
        defaultEnd={editor.defaultEnd}
        rangeStart={rangeStart}
        rangeEnd={rangeEnd}
        onDelete={
          editor.event
            ? () => {
                setDeleteTarget(editor.event);
                setEditor({ open: false });
              }
            : undefined
        }
      />
      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => !open && setDeleteTarget(undefined)}
        title={t("calendar-events.delete-title")}
        description={deleteTarget ? t("calendar-events.delete-description", { title: deleteTarget.title }) : undefined}
        confirmLabel={t("common.delete")}
        cancelLabel={t("common.cancel")}
        confirmVariant="danger"
        onConfirm={confirmDelete}
      />
    </section>
  );
};

export default CalendarEvents;
