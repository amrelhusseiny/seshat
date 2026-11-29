import { PlusIcon } from "lucide-react";
import { useMemo } from "react";
import { useElementWidth } from "@/hooks/useElementWidth";
import i18n from "@/i18n";
import { cn } from "@/lib/utils";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { useTranslate } from "@/utils/i18n";
import { eventOverlapsDay, eventStart, formatCompactTime, isSameDay, isSameMonth, monthMatrix, weekdayLabels } from "./date";

/** How much a month cell can show at the width it was given. */
export interface MonthCellLayout {
  /** Too narrow for text: the day keeps its number and a dot per event. */
  compact: boolean;
  /** Wide enough for a time beside the title. */
  showTime: boolean;
  /** Titles that fit before the rest fold into a count. */
  maxVisible: number;
}

/**
 * Month cells narrow faster than the viewport: a sidebar, a tablet or a phone all
 * squeeze seven columns. Below roughly 84px a cell holds only dots, between 84 and
 * 148px it holds titles without times, and only a roomy cell spends width on the
 * clock. An unmeasured cell (0, as in jsdom) keeps the widest layout.
 */
export const monthCellLayout = (cellWidth: number): MonthCellLayout => {
  if (cellWidth <= 0) return { compact: false, showTime: true, maxVisible: 3 };
  if (cellWidth < 84) return { compact: true, showTime: false, maxVisible: 0 };
  if (cellWidth < 112) return { compact: false, showTime: false, maxVisible: 2 };
  if (cellWidth < 148) return { compact: false, showTime: false, maxVisible: 3 };
  return { compact: false, showTime: true, maxVisible: 3 };
};

/** Dots shown on a narrow day before the rest become a count. */
const MAX_DOTS = 3;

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
  const [containerRef, containerWidth] = useElementWidth<HTMLDivElement>();
  const weeks = useMemo(() => monthMatrix(anchor), [anchor]);
  const weekdays = useMemo(() => weekdayLabels(i18n.language), []);
  const eventsByDay = useMemo(
    () => weeks.map((week) => week.map((day) => events.filter((event) => eventOverlapsDay(event, day)))),
    [weeks, events],
  );
  const { compact, showTime, maxVisible } = monthCellLayout(containerWidth / 7);

  return (
    <div ref={containerRef} className="overflow-hidden rounded-mu-lg border border-mu-line bg-mu-canvas">
      <div className="grid grid-cols-7 border-b border-mu-line bg-mu-well/40">
        {weekdays.map((label) => (
          <div key={label} className="px-1 py-2 text-center mu-caption text-mu-text-secondary sm:px-2">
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
            const hidden = Math.max(0, dayEvents.length - maxVisible);
            return (
              // The cell background is a pointer shortcut; the day number below is its keyboard twin.
              <div
                key={day.toISOString()}
                onClick={(clickEvent) => {
                  if (clickEvent.target !== clickEvent.currentTarget) return;
                  if (compact) {
                    onOpenDay(day);
                    return;
                  }
                  onCreateAt(new Date(day.getFullYear(), day.getMonth(), day.getDate(), 9, 0));
                }}
                className={cn(
                  "group flex min-h-16 flex-col gap-1 border-b border-e border-mu-line p-1 [&:nth-child(7n)]:border-e-0 sm:min-h-24 sm:p-1.5",
                  !inMonth && "bg-mu-well/20",
                  compact && "cursor-pointer",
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
                  {!compact && (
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
                  )}
                </div>
                {compact ? (
                  dayEvents.length > 0 && (
                    <div className="flex min-w-0 flex-wrap items-center gap-1 px-1" aria-hidden="true">
                      {dayEvents.slice(0, MAX_DOTS).map((event) => (
                        <span
                          key={event.name}
                          className="size-1.5 rounded-mu-full"
                          style={{ backgroundColor: event.color || "var(--mu-accent)" }}
                        />
                      ))}
                      {dayEvents.length > MAX_DOTS && (
                        <span className="mu-caption-xs leading-none text-mu-text-secondary">+{dayEvents.length - MAX_DOTS}</span>
                      )}
                    </div>
                  )
                ) : (
                  <div className="flex min-w-0 flex-col gap-0.5">
                    {dayEvents.slice(0, maxVisible).map((event) => {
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
                          title={event.title}
                          className="mu-focus flex min-w-0 items-center gap-1 truncate rounded-mu-sm border-s-2 px-1.5 py-0.5 text-left mu-caption text-mu-text hover:brightness-95"
                        >
                          {showTime && !event.allDay && start && (
                            <span className="shrink-0 tabular-nums text-mu-text-secondary">{formatCompactTime(start, i18n.language)}</span>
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
                )}
              </div>
            );
          }),
        )}
      </div>
    </div>
  );
};

export default MonthView;
