import { timestampDate } from "@bufbuild/protobuf/wkt";
import { CalendarEvent } from "@/types/proto/api/calendar_service_pb";

/** Calendar math in the viewer's local zone: every helper returns a new Date. */

export const startOfDay = (date: Date): Date => new Date(date.getFullYear(), date.getMonth(), date.getDate());

export const endOfDay = (date: Date): Date => new Date(date.getFullYear(), date.getMonth(), date.getDate(), 23, 59, 59, 999);

export const addDays = (date: Date, days: number): Date =>
  new Date(
    date.getFullYear(),
    date.getMonth(),
    date.getDate() + days,
    date.getHours(),
    date.getMinutes(),
    date.getSeconds(),
    date.getMilliseconds(),
  );

export const addMonths = (date: Date, months: number): Date =>
  new Date(date.getFullYear(), date.getMonth() + months, 1, date.getHours(), date.getMinutes());

/** Weeks start on Monday, the ISO convention most calendars use outside the US. */
export const startOfWeek = (date: Date): Date => addDays(startOfDay(date), -((date.getDay() + 6) % 7));

export const startOfMonth = (date: Date): Date => new Date(date.getFullYear(), date.getMonth(), 1);

export const endOfMonth = (date: Date): Date => new Date(date.getFullYear(), date.getMonth() + 1, 1);

export const isSameDay = (a: Date, b: Date): boolean =>
  a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();

export const isSameMonth = (a: Date, b: Date): boolean => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth();

/** Six weeks of days covering the month of `anchor`, ready for a month grid. */
export const monthMatrix = (anchor: Date): Date[][] => {
  const first = startOfWeek(startOfMonth(anchor));
  return Array.from({ length: 6 }, (_, week) => Array.from({ length: 7 }, (_, day) => addDays(first, week * 7 + day)));
};

export const formatTime = (date: Date, locale: string): string => date.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });

/**
 * A month cell is narrow, and its chip spends most of its width on the title, so
 * the clock there keeps only what the event needs: `2 PM` on the hour, `2:30 PM`
 * otherwise, and `14` / `14:30` in locales that write 24 hours.
 */
export const formatCompactTime = (date: Date, locale: string): string =>
  date.toLocaleTimeString(locale, date.getMinutes() === 0 ? { hour: "numeric" } : { hour: "numeric", minute: "2-digit" });

export const formatMonthTitle = (date: Date, locale: string): string => date.toLocaleDateString(locale, { month: "long", year: "numeric" });

export const formatDayTitle = (date: Date, locale: string): string =>
  date.toLocaleDateString(locale, { weekday: "long", month: "long", day: "numeric", year: "numeric" });

export const formatWeekTitle = (weekStart: Date, locale: string): string => {
  const weekEnd = addDays(weekStart, 6);
  const startLabel = weekStart.toLocaleDateString(locale, { month: "short", day: "numeric" });
  const endLabel = weekEnd.toLocaleDateString(locale, { month: "short", day: "numeric", year: "numeric" });
  return `${startLabel} – ${endLabel}`;
};

/** Monday-first weekday headings, localized and starting on the week's first day. */
export const weekdayLabels = (locale: string): string[] => {
  const formatter = new Intl.DateTimeFormat(locale, { weekday: "short" });
  // 2024-01-01 was a Monday, so day offsets 0..6 name Monday through Sunday.
  return Array.from({ length: 7 }, (_, day) => formatter.format(new Date(2024, 0, 1 + day)));
};

/** `YYYY-MM-DD` in local time, for URL parameters and date inputs. */
export const toDateInputValue = (date: Date): string => {
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
};

/** `YYYY-MM-DDTHH:mm` in local time, for datetime-local inputs. */
export const toDateTimeInputValue = (date: Date): string =>
  `${toDateInputValue(date)}T${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;

/** The local date named by `YYYY-MM-DD`, or undefined when the string is not one. */
export const parseDateInputValue = (value: string): Date | undefined => {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) return undefined;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const date = new Date(year, month - 1, day);
  return date.getFullYear() === year && date.getMonth() === month - 1 && date.getDate() === day ? date : undefined;
};

export const parseDateTimeInputValue = (value: string): Date | undefined => {
  if (!value) return undefined;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? undefined : date;
};

export const eventStart = (event: CalendarEvent): Date | undefined => (event.startTime ? timestampDate(event.startTime) : undefined);

export const eventEnd = (event: CalendarEvent): Date | undefined => (event.endTime ? timestampDate(event.endTime) : undefined);

/** An event belongs to a day when its half-open span overlaps that day. */
export const eventOverlapsDay = (event: CalendarEvent, day: Date): boolean => {
  const start = eventStart(event);
  const end = eventEnd(event);
  if (!start || !end) return false;
  return start.getTime() < endOfDay(day).getTime() + 1 && end.getTime() > startOfDay(day).getTime();
};

export interface PlacedEvent {
  event: CalendarEvent;
  /** 0-based column inside the day, and how many columns the day needs. */
  lane: number;
  lanes: number;
}

/**
 * Assigns overlapping events to side-by-side lanes so a busy day stays legible.
 * Events are laid out earliest first; a lane reopens once an earlier event ends.
 */
export const layoutDayEvents = (events: CalendarEvent[]): PlacedEvent[] => {
  const sorted = events.filter((event) => !event.allDay).sort((a, b) => (eventStart(a)?.getTime() ?? 0) - (eventStart(b)?.getTime() ?? 0));
  const placed: PlacedEvent[] = [];
  let cluster: PlacedEvent[] = [];
  let clusterEnd = 0;

  const flush = () => {
    const lanes = cluster.reduce((max, item) => Math.max(max, item.lane + 1), 0);
    for (const item of cluster) item.lanes = lanes;
    placed.push(...cluster);
    cluster = [];
  };

  for (const event of sorted) {
    const start = eventStart(event)?.getTime() ?? 0;
    const end = eventEnd(event)?.getTime() ?? start;
    if (cluster.length > 0 && start >= clusterEnd) {
      flush();
      clusterEnd = 0;
    }
    const used = new Set(cluster.map((item) => item.lane));
    let lane = 0;
    while (used.has(lane)) lane++;
    cluster.push({ event, lane, lanes: 1 });
    clusterEnd = Math.max(clusterEnd, end);
  }
  if (cluster.length > 0) flush();
  return placed;
};

/** Minutes since local midnight, clamped to the day. */
export const minutesIntoDay = (date: Date, day: Date): number => {
  const dayStart = startOfDay(day).getTime();
  return Math.min(24 * 60, Math.max(0, Math.round((date.getTime() - dayStart) / 60_000)));
};
