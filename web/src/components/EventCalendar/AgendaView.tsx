import { CalendarPlusIcon } from "lucide-react";
import { useMemo } from "react";
import i18n from "@/i18n";
import { cn } from "@/lib/utils";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { type Translations, useTranslate } from "@/utils/i18n";
import {
  addDays,
  endOfDay,
  endOfMonth,
  eventEnd,
  eventOverlapsDay,
  eventStart,
  formatTime,
  isSameDay,
  startOfDay,
  startOfMonth,
} from "./date";

interface Props {
  anchor: Date;
  today: Date;
  events: CalendarEvent[];
  onCreateAt: (start: Date) => void;
  onEditEvent: (event: CalendarEvent) => void;
  /** The days this list covers; defaults to every day of the anchor's month. */
  days?: Date[];
  emptyTitleKey?: Translations;
  emptyDescriptionKey?: Translations;
}

const AgendaView = ({
  anchor,
  today,
  events,
  onCreateAt,
  onEditEvent,
  days: range,
  emptyTitleKey = "calendar-events.empty-title",
  emptyDescriptionKey = "calendar-events.empty-description",
}: Props) => {
  const t = useTranslate();
  const monthDays = useMemo(() => {
    const days: Date[] = [];
    let cursor = startOfDay(startOfMonth(anchor));
    const last = startOfDay(endOfMonth(anchor));
    while (cursor.getTime() <= last.getTime()) {
      days.push(cursor);
      cursor = addDays(cursor, 1);
    }
    return days;
  }, [anchor]);

  const days = range ?? monthDays;
  const sections = days
    .map((day) => ({ day, events: events.filter((event) => eventOverlapsDay(event, day)) }))
    .filter((section) => section.events.length > 0);

  if (sections.length === 0) {
    const firstDay = days[0] ?? today;
    return (
      <div className="flex flex-col items-center gap-2 rounded-mu-lg border border-dashed border-mu-line px-6 py-14 text-center">
        <CalendarPlusIcon className="mu-icon text-mu-text-secondary" />
        <h2 className="mu-title text-mu-text">{t(emptyTitleKey)}</h2>
        <p className="max-w-sm mu-body text-mu-text-secondary">{t(emptyDescriptionKey)}</p>
        <button
          type="button"
          onClick={() => onCreateAt(new Date(firstDay.getFullYear(), firstDay.getMonth(), firstDay.getDate(), 9))}
          className="mu-focus mt-2 rounded-mu-md border border-mu-line px-3 py-1.5 mu-label text-mu-text hover:bg-mu-well"
        >
          {t("calendar-events.new")}
        </button>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-3">
      {sections.map(({ day, events: dayEvents }) => {
        const isToday = isSameDay(day, today);
        const dayStart = startOfDay(day);
        const dayEndTime = endOfDay(day).getTime() + 1;
        return (
          <section key={day.toISOString()} className="flex flex-col gap-1.5">
            <div className="flex items-baseline gap-2">
              <h2 className={cn("mu-label", isToday ? "text-mu-primary" : "text-mu-text-secondary")}>
                {day.toLocaleDateString(i18n.language, { weekday: "long", month: "long", day: "numeric" })}
              </h2>
              {isToday && <span className="mu-caption text-mu-text-secondary">{t("common.today")}</span>}
            </div>
            <ul className="divide-y divide-mu-line overflow-hidden rounded-mu-lg border border-mu-line bg-mu-canvas">
              {dayEvents.map((event) => {
                const start = eventStart(event);
                const end = eventEnd(event);
                // A multi-day event shows its own clock only on the first day.
                const startsHere = start ? start.getTime() >= dayStart.getTime() && start.getTime() < dayEndTime : false;
                return (
                  <li key={event.name}>
                    <button
                      type="button"
                      onClick={() => onEditEvent(event)}
                      className="mu-focus flex w-full items-start gap-3 px-3 py-2.5 text-left transition-colors hover:bg-mu-well/60 sm:px-4"
                    >
                      <span className="mt-0.5 w-16 shrink-0 mu-caption tabular-nums text-mu-text-secondary">
                        {event.allDay ? t("calendar-events.all-day") : start && startsHere ? formatTime(start, i18n.language) : ""}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="flex items-center gap-2">
                          <span
                            aria-hidden="true"
                            className="size-2 shrink-0 rounded-mu-full"
                            style={{ backgroundColor: event.color || "var(--mu-accent)" }}
                          />
                          <span className="truncate mu-body text-mu-text">{event.title}</span>
                        </span>
                        {(event.location || event.description) && (
                          <span className="mt-0.5 block truncate mu-caption text-mu-text-secondary">
                            {event.location || event.description}
                          </span>
                        )}
                      </span>
                      {start && end && !event.allDay && (
                        <span className="shrink-0 mu-caption tabular-nums text-mu-text-secondary">{formatTime(end, i18n.language)}</span>
                      )}
                    </button>
                  </li>
                );
              })}
            </ul>
          </section>
        );
      })}
    </div>
  );
};

export default AgendaView;
