import { Button } from "@usememos/ui";
import { CalendarClockIcon, ChevronLeftIcon, ChevronRightIcon } from "lucide-react";
import { useMemo } from "react";
import { useSearchParams } from "react-router-dom";
import {
  addDays,
  addMonths,
  endOfMonth,
  eventOverlapsDay,
  eventStart,
  formatCompactTime,
  formatMonthTitle,
  isSameDay,
  isSameMonth,
  monthMatrix,
  parseDateInputValue,
  startOfDay,
  startOfMonth,
  toDateInputValue,
  weekdayLabels,
} from "@/components/EventCalendar/date";
import { useAppSidebar } from "@/contexts/AppSidebarContext";
import { useCalendarEvents } from "@/hooks/useCalendarEventQueries";
import useCurrentUser from "@/hooks/useCurrentUser";
import i18n from "@/i18n";
import { cn } from "@/lib/utils";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { useTranslate } from "@/utils/i18n";
import SidebarRow from "./SidebarRow";
import SidebarSection, { SIDEBAR_SECTION_STACK_CLASSES } from "./SidebarSection";

/** How many events from the next seven days the sidebar lists before it gets long. */
const MAX_UPCOMING_ROWS = 6;

const eventTimeLabel = (event: CalendarEvent): string => {
  if (event.allDay) return i18n.t("calendar-events.all-day");
  const start = eventStart(event);
  return start ? formatCompactTime(start, i18n.language) : "";
};

const CalendarSidebarContent = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const { setMobileOpen } = useAppSidebar();
  const [searchParams, setSearchParams] = useSearchParams();
  const today = useMemo(() => startOfDay(new Date()), []);
  const anchor = useMemo(() => parseDateInputValue(searchParams.get("date") ?? "") ?? today, [searchParams, today]);
  const month = startOfMonth(anchor);

  const { data: monthEvents = [] } = useCalendarEvents(user?.name, month, endOfMonth(month), { enabled: Boolean(user) });
  const { data: upcomingEvents = [] } = useCalendarEvents(user?.name, today, addDays(today, 7), {
    enabled: Boolean(user),
  });

  const upcoming = useMemo(
    () => [...upcomingEvents].sort((a, b) => (eventStart(a)?.getTime() ?? 0) - (eventStart(b)?.getTime() ?? 0)).slice(0, MAX_UPCOMING_ROWS),
    [upcomingEvents],
  );

  const weeks = useMemo(() => monthMatrix(startOfMonth(anchor)), [anchor]);
  const weekdays = useMemo(() => weekdayLabels(i18n.language), [i18n.language]);

  const selectDate = (date: Date) => {
    setSearchParams(
      (previous) => {
        const params = new URLSearchParams(previous);
        params.set("date", toDateInputValue(date));
        return params;
      },
      { replace: true },
    );
    setMobileOpen(false);
  };

  const showMonth = (date: Date) => {
    setSearchParams(
      (previous) => {
        const params = new URLSearchParams(previous);
        params.set("date", toDateInputValue(startOfMonth(date)));
        return params;
      },
      { replace: true },
    );
  };

  const hasEvents = (day: Date) => monthEvents.some((event) => eventOverlapsDay(event, day));

  return (
    <div className={SIDEBAR_SECTION_STACK_CLASSES}>
      <SidebarSection
        label={t("calendar-events.sidebar-month")}
        action={
          <Button variant="ghost" size="xs" onClick={() => showMonth(today)}>
            {t("calendar-events.sidebar-today")}
          </Button>
        }
      >
        <div className="flex flex-col gap-1 px-1">
          <div className="flex items-center justify-between">
            <Button
              variant="ghost"
              size="xs"
              icon={<ChevronLeftIcon />}
              aria-label={t("calendar-events.previous")}
              onClick={() => showMonth(addMonths(month, -1))}
            />
            <span className="mu-caption font-medium text-mu-text">{formatMonthTitle(month, i18n.language)}</span>
            <Button
              variant="ghost"
              size="xs"
              icon={<ChevronRightIcon />}
              aria-label={t("calendar-events.next")}
              onClick={() => showMonth(addMonths(month, 1))}
            />
          </div>
          <div className="grid grid-cols-7" aria-hidden="true">
            {weekdays.map((weekday) => (
              <span key={weekday} className="flex h-6 items-center justify-center truncate mu-caption text-mu-text-secondary/70">
                {weekday}
              </span>
            ))}
          </div>
          <div className="grid grid-cols-7 gap-y-0.5">
            {weeks.flat().map((day) => {
              const selected = isSameDay(day, anchor);
              const currentMonth = isSameMonth(day, month);
              return (
                <button
                  key={toDateInputValue(day)}
                  type="button"
                  onClick={() => selectDate(day)}
                  aria-label={day.toLocaleDateString(i18n.language, { month: "long", day: "numeric", year: "numeric" })}
                  aria-current={isSameDay(day, today) ? "date" : undefined}
                  aria-pressed={selected}
                  className={cn(
                    "relative flex h-7 items-center justify-center rounded-mu-sm mu-caption tabular-nums mu-focus",
                    selected ? "bg-mu-hover font-medium text-mu-text" : "text-mu-text-secondary hover:bg-mu-hover/60 hover:text-mu-text",
                    !currentMonth && "text-mu-text-secondary/35",
                    isSameDay(day, today) && "font-semibold",
                  )}
                >
                  {day.getDate()}
                  {hasEvents(day) && (
                    <span
                      aria-hidden="true"
                      className={cn(
                        "absolute bottom-0.5 h-1 w-1 rounded-mu-full",
                        selected ? "bg-mu-primary" : currentMonth ? "bg-mu-primary/55" : "bg-mu-primary/25",
                      )}
                    />
                  )}
                </button>
              );
            })}
          </div>
        </div>
      </SidebarSection>
      <SidebarSection label={t("calendar-events.sidebar-upcoming")}>
        {upcoming.length === 0 ? (
          <p className="px-3 py-1 mu-caption text-mu-text-secondary">{t("calendar-events.sidebar-empty")}</p>
        ) : (
          upcoming.map((event) => {
            const start = eventStart(event);
            return (
              <SidebarRow
                key={event.name}
                icon={CalendarClockIcon}
                label={event.title}
                trailing={<span className="shrink-0 mu-caption tabular-nums text-mu-text-secondary">{eventTimeLabel(event)}</span>}
                onClick={() => start && selectDate(start)}
              />
            );
          })
        )}
      </SidebarSection>
    </div>
  );
};

export default CalendarSidebarContent;
