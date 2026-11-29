import { PlusIcon } from "lucide-react";
import { useMemo } from "react";
import i18n from "@/i18n";
import { cn } from "@/lib/utils";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { useTranslate } from "@/utils/i18n";
import { eventOverlapsDay, eventStart, formatTime, isSameDay, isSameMonth, monthMatrix, weekdayLabels } from "./date";

/** Month cells show this many events before folding the rest into one count. */
const MAX_VISIBLE_EVENTS = 3;

const chipStyle = (color: string) => ({
  borderColor: color || "var(--mu-line)",
  backgroundColor: color ? `color-mix(in oklab, ${color} 14%, transparent)` : "var(--mu-well)",
});

interface Props {
  anchor: Date;
  today: Date;
  events: CalendarEvent[];
  onCreateAt: (start: Date) => void;
  onEditEvent: (event: CalendarEvent) => void;
  onOpenDay: (day: Date) => void;
}

const MonthView = ({ anchor, today, events, onCreateAt, onEditEvent, onOpenDay }: Props) => {
  const t = useTranslate();
  const weeks = useMemo(() => monthMatrix(anchor), [anchor]);
  const weekdays = useMemo(() => weekdayLabels(i18n.language), []);
  const eventsByDay = useMemo(
    () => weeks.map((week) => week.map((day) => events.filter((event) => eventOverlapsDay(event, day)))),
    [weeks, events],
  );

  return (
    <div className="overflow-hidden rounded-mu-lg border border-mu-line bg-mu-canvas">
      <div className="grid grid-cols-7 border-b border-mu-line bg-mu-well/40">
        {weekdays.map((label) => (
          <div key={label} className="px-2 py-2 text-center mu-caption text-mu-text-secondary">
            {label}
          </div>
        ))}
      </div>
      <div className="grid grid-cols-7">
        {weeks.map((week, weekIndex) =>
          week.map((day, dayIndex) => {
            const dayEvents = eventsByDay[weekIndex][dayIndex];
            const inMonth = isSameMonth(day, anchor);
            const isToday = isSameDay(day, today);
            const hidden = Math.max(0, dayEvents.length - MAX_VISIBLE_EVENTS);
            return (
              // The cell background is a pointer shortcut; the day number below is its keyboard twin.
              <div
                key={day.toISOString()}
                onClick={(clickEvent) => {
                  if (clickEvent.target !== clickEvent.currentTarget) return;
                  onCreateAt(new Date(day.getFullYear(), day.getMonth(), day.getDate(), 9, 0));
                }}
                className={cn(
                  "group flex min-h-24 flex-col gap-1 border-b border-e border-mu-line p-1.5 [&:nth-child(7n)]:border-e-0",
                  !inMonth && "bg-mu-well/20",
                )}
              >
                <div className="flex items-center justify-between">
                  <button
                    type="button"
                    onClick={() => onOpenDay(day)}
                    aria-label={t("calendar-events.open-day", {
                      date: day.toLocaleDateString(i18n.language, { month: "long", day: "numeric" }),
                    })}
                    className={cn(
                      "mu-focus inline-flex size-6 items-center justify-center rounded-mu-full mu-caption",
                      isToday ? "bg-mu-primary text-mu-on-primary" : inMonth ? "text-mu-text" : "text-mu-text-secondary",
                      !isToday && "hover:bg-mu-well",
                    )}
                  >
                    {day.getDate()}
                  </button>
                  <button
                    type="button"
                    aria-label={t("calendar-events.add-on-day", {
                      date: day.toLocaleDateString(i18n.language, { month: "long", day: "numeric" }),
                    })}
                    onClick={() => onCreateAt(new Date(day.getFullYear(), day.getMonth(), day.getDate(), 9))}
                    className="mu-focus rounded-mu-sm p-0.5 text-mu-text-secondary opacity-0 hover:text-mu-text focus-visible:opacity-100 group-hover:opacity-100 max-sm:opacity-100"
                  >
                    <PlusIcon className="mu-icon-xs" />
                  </button>
                </div>
                <div className="flex min-w-0 flex-col gap-0.5">
                  {dayEvents.slice(0, MAX_VISIBLE_EVENTS).map((event) => {
                    const start = eventStart(event);
                    return (
                      <button
                        key={event.name}
                        type="button"
                        onClick={(clickEvent) => {
                          clickEvent.stopPropagation();
                          onEditEvent(event);
                        }}
                        style={chipStyle(event.color)}
                        className="mu-focus flex min-w-0 items-center gap-1 truncate rounded-mu-sm border-s-2 px-1.5 py-0.5 text-left mu-caption text-mu-text hover:brightness-95"
                      >
                        {!event.allDay && start && (
                          <span className="shrink-0 tabular-nums text-mu-text-secondary">{formatTime(start, i18n.language)}</span>
                        )}
                        <span className="truncate">{event.title}</span>
                      </button>
                    );
                  })}
                  {hidden > 0 && (
                    <button
                      type="button"
                      onClick={(clickEvent) => {
                        clickEvent.stopPropagation();
                        onOpenDay(day);
                      }}
                      className="mu-focus rounded-mu-sm px-1.5 py-0.5 text-left mu-caption text-mu-text-secondary hover:text-mu-text"
                    >
                      {t("calendar-events.more", { count: hidden })}
                    </button>
                  )}
                </div>
              </div>
            );
          }),
        )}
      </div>
    </div>
  );
};

export default MonthView;
