import { useEffect, useMemo, useRef } from "react";
import i18n from "@/i18n";
import { cn } from "@/lib/utils";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { useTranslate } from "@/utils/i18n";
import { eventEnd, eventStart, formatTime, isSameDay, layoutDayEvents, minutesIntoDay, startOfDay } from "./date";
import { useSlotPress } from "./useSlotPress";

const HOURS = 24;
const HOUR_LABELS = Array.from({ length: HOURS }, (_, hour) => hour);

const eventStyle = (color: string) => ({
  borderColor: color || "var(--mu-line)",
  backgroundColor: color ? `color-mix(in oklab, ${color} 16%, transparent)` : "var(--mu-well)",
});

interface Props {
  days: Date[];
  today: Date;
  events: CalendarEvent[];
  onCreateAt: (start: Date, end: Date) => void;
  onEditEvent: (event: CalendarEvent) => void;
  hourHeight: number;
  showHoldHint?: boolean;
}

const TimeSlot = ({
  day,
  hour,
  hourHeight,
  onCreateAt,
}: {
  day: Date;
  hour: number;
  hourHeight: number;
  onCreateAt: (start: Date, end: Date) => void;
}) => {
  const t = useTranslate();
  const start = new Date(day.getFullYear(), day.getMonth(), day.getDate(), hour);
  const end = new Date(day.getFullYear(), day.getMonth(), day.getDate(), hour + 1);
  const handlers = useSlotPress(() => onCreateAt(start, end));
  return (
    <button
      type="button"
      aria-label={t("calendar-events.add-at", {
        date: day.toLocaleDateString(i18n.language, { weekday: "long", month: "long", day: "numeric" }),
        time: new Date(2024, 0, 1, hour).toLocaleTimeString(i18n.language, { hour: "numeric" }),
      })}
      {...handlers}
      className="mu-focus block w-full touch-pan-y select-none border-t border-mu-line/70 hover:bg-mu-well/40"
      style={{ height: hourHeight }}
    />
  );
};

/** Hourly grid shared by the day and week views. */
const TimeGridView = ({ days, today, events, onCreateAt, onEditEvent, hourHeight, showHoldHint = false }: Props) => {
  const t = useTranslate();
  const scroller = useRef<HTMLDivElement>(null);
  const firstDay = days[0]?.getTime() ?? 0;

  // A full day starts before sunrise; opening on 07:00 keeps the working hours visible.
  // Stop a little above the hour so its label, drawn on the border, is not clipped.
  useEffect(() => {
    if (scroller.current) scroller.current.scrollTop = 7 * hourHeight - 16;
  }, [firstDay, hourHeight]);

  const placedByDay = useMemo(
    () => days.map((day) => layoutDayEvents(events.filter((event) => !event.allDay && overlapsDay(event, day)))),
    [days, events],
  );

  return (
    <div className="overflow-hidden rounded-mu-lg border border-mu-line bg-mu-canvas">
      <div className="flex border-b border-mu-line bg-mu-well/30">
        <div className="w-14 shrink-0" aria-hidden="true" />
        {days.map((day) => {
          const isToday = isSameDay(day, today);
          return (
            <div key={day.toISOString()} className="flex min-w-0 flex-1 flex-col items-center gap-0.5 border-s border-mu-line py-2">
              <span className="seshat-micro">{day.toLocaleDateString(i18n.language, { weekday: "short" })}</span>
              <span
                className={cn(
                  "inline-flex size-7 items-center justify-center rounded-mu-full mu-body",
                  isToday ? "bg-mu-primary text-mu-on-primary" : "text-mu-text",
                )}
              >
                {day.getDate()}
              </span>
            </div>
          );
        })}
      </div>

      {showHoldHint && (
        <p className="border-b border-mu-line px-3 py-1.5 mu-caption text-mu-text-secondary">{t("calendar-events.hold-hint")}</p>
      )}

      <div className="flex border-b border-mu-line">
        <div className="flex w-14 shrink-0 items-start justify-end pe-2 pt-1.5">
          <span className="mu-caption text-mu-text-secondary">{t("calendar-events.all-day")}</span>
        </div>
        {days.map((day) => {
          const allDayEvents = events.filter((event) => event.allDay && eventStart(event) && eventEnd(event) && overlapsDay(event, day));
          return (
            <div key={day.toISOString()} className="flex min-h-10 min-w-0 flex-1 flex-col gap-0.5 border-s border-mu-line p-1">
              {allDayEvents.map((event) => (
                <button
                  key={event.name}
                  type="button"
                  onClick={() => onEditEvent(event)}
                  style={eventStyle(event.color)}
                  className="mu-focus truncate rounded-mu-sm border-s-2 px-1.5 py-0.5 text-left mu-caption text-mu-text hover:brightness-95"
                >
                  {event.title}
                </button>
              ))}
            </div>
          );
        })}
      </div>

      <div ref={scroller} className="max-h-[68vh] overflow-y-auto">
        <div className="flex">
          <div className="w-14 shrink-0">
            {HOUR_LABELS.map((hour) => (
              <div key={hour} className="relative border-e border-transparent" style={{ height: hourHeight }}>
                {/* An hour alone reads faster in the narrow gutter: 7 AM, or 7 Uhr where the locale says so. */}
                <span className="absolute end-2 -top-2 mu-caption tabular-nums text-mu-text-secondary">
                  {hour === 0 ? "" : new Date(2024, 0, 1, hour).toLocaleTimeString(i18n.language, { hour: "numeric" })}
                </span>
              </div>
            ))}
          </div>
          {days.map((day, dayIndex) => {
            const isToday = isSameDay(day, today);
            return (
              <div key={day.toISOString()} className="relative min-w-0 flex-1 border-s border-mu-line">
                {HOUR_LABELS.map((hour) => (
                  <TimeSlot key={hour} day={day} hour={hour} hourHeight={hourHeight} onCreateAt={onCreateAt} />
                ))}
                {isToday && <NowLine day={day} hourHeight={hourHeight} />}
                {placedByDay[dayIndex].map(({ event, lane, lanes }) => {
                  const start = eventStart(event);
                  const end = eventEnd(event);
                  if (!start || !end) return null;
                  const startMinutes = minutesIntoDay(start, day);
                  const endMinutes = Math.max(startMinutes + 15, minutesIntoDay(end, day));
                  return (
                    <button
                      key={event.name}
                      type="button"
                      onClick={() => onEditEvent(event)}
                      style={{
                        ...eventStyle(event.color),
                        top: (startMinutes / 60) * hourHeight,
                        height: Math.max(22, ((endMinutes - startMinutes) / 60) * hourHeight - 2),
                        left: `${(lane / lanes) * 100}%`,
                        width: `${100 / lanes}%`,
                      }}
                      className="mu-focus absolute z-10 ms-0.5 overflow-hidden rounded-mu-sm border-s-2 px-1.5 py-0.5 text-left text-mu-text hover:z-20 hover:brightness-95"
                    >
                      <span className="block truncate mu-caption font-medium">{event.title}</span>
                      <span className="block truncate mu-caption text-mu-text-secondary">
                        {formatTime(start, i18n.language)}
                        {event.location ? ` · ${event.location}` : ""}
                      </span>
                    </button>
                  );
                })}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
};

/** A one-day slice counts when the event overlaps it, regardless of the week's edges. */
const overlapsDay = (event: CalendarEvent, day: Date): boolean => {
  const start = eventStart(event);
  const end = eventEnd(event);
  if (!start || !end) return false;
  const dayStart = startOfDay(day).getTime();
  const dayEnd = dayStart + 24 * 60 * 60 * 1000;
  return start.getTime() < dayEnd && end.getTime() > dayStart;
};

const NowLine = ({ day, hourHeight }: { day: Date; hourHeight: number }) => {
  const now = new Date();
  if (!isSameDay(day, now)) return null;
  const minutes = now.getHours() * 60 + now.getMinutes();
  return (
    <div className="pointer-events-none absolute inset-x-0 z-20" style={{ top: (minutes / 60) * hourHeight }} aria-hidden="true">
      <div className="relative h-px bg-mu-danger">
        {/* The dot anchors the line to the column it belongs to, the way calendar apps mark the current time. */}
        <span className="absolute -start-1 -top-1 size-2 rounded-mu-full bg-mu-danger" />
      </div>
    </div>
  );
};

export default TimeGridView;
