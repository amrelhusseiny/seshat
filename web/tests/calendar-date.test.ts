import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";
import {
  addDays,
  addMonths,
  endOfDay,
  eventOverlapsDay,
  formatCompactTime,
  formatWeekTitle,
  isSameDay,
  layoutDayEvents,
  minutesIntoDay,
  monthMatrix,
  parseDateInputValue,
  parseDateTimeInputValue,
  startOfDay,
  startOfMonth,
  startOfWeek,
  toDateInputValue,
  toDateTimeInputValue,
  weekdayLabels,
} from "@/components/EventCalendar/date";
import { CalendarEventSchema } from "@/types/proto/api/calendar_service_pb";

const at = (year: number, month: number, day: number, hour = 0, minute = 0, second = 0, ms = 0) =>
  new Date(year, month - 1, day, hour, minute, second, ms);

const eventOn = (uid: string, start: Date, end: Date, allDay = false) =>
  create(CalendarEventSchema, {
    name: `calendar-events/${uid}`,
    title: uid,
    startTime: timestampFromDate(start),
    endTime: timestampFromDate(end),
    allDay,
  });

describe("calendar date math", () => {
  it("starts weeks on Monday and fills a six-week month grid", () => {
    // 2026-11-24 is a Tuesday, so its week starts on the 23rd.
    expect(startOfWeek(at(2026, 11, 24, 15, 30))).toEqual(at(2026, 11, 23));
    expect(startOfMonth(at(2026, 11, 24))).toEqual(at(2026, 11, 1));

    const weeks = monthMatrix(at(2026, 11, 15));
    expect(weeks).toHaveLength(6);
    expect(weeks.every((week) => week.length === 7)).toBe(true);
    // The grid covers November 2026 and starts on the Monday on or before the
    // 1st, which is October 26.
    expect(weeks[0][0]).toEqual(at(2026, 10, 26));
    expect(weeks[5][6]).toEqual(at(2026, 12, 6));
    expect(weeks.flat().some((day) => isSameDay(day, at(2026, 11, 30)))).toBe(true);
  });

  it("adds days and months across boundaries without mutating the input", () => {
    const input = at(2026, 12, 31, 10, 15);
    expect(addDays(input, 1)).toEqual(at(2027, 1, 1, 10, 15));
    expect(addMonths(input, 1)).toEqual(at(2027, 1, 1, 10, 15));
    expect(input).toEqual(at(2026, 12, 31, 10, 15));
  });

  it("clamps and formats local date inputs", () => {
    const date = at(2026, 3, 5, 9, 7);
    expect(toDateInputValue(date)).toBe("2026-03-05");
    expect(toDateTimeInputValue(date)).toBe("2026-03-05T09:07");
    expect(parseDateInputValue("2026-03-05")).toEqual(at(2026, 3, 5));
    expect(parseDateTimeInputValue("2026-03-05T09:07")).toEqual(date);
  });

  it("rejects impossible calendar dates instead of rolling them over", () => {
    expect(parseDateInputValue("2026-02-30")).toBeUndefined();
    expect(parseDateInputValue("2026-13-01")).toBeUndefined();
    expect(parseDateInputValue("2026-2-3")).toBeUndefined();
    expect(parseDateInputValue("")).toBeUndefined();
    expect(parseDateTimeInputValue("not a date")).toBeUndefined();
    expect(parseDateTimeInputValue("")).toBeUndefined();
  });

  it("labels weeks and weekdays starting on Monday", () => {
    expect(weekdayLabels("en-US")).toHaveLength(7);
    const title = formatWeekTitle(at(2026, 11, 23), "en-US");
    expect(title).toContain("Nov 23");
    expect(title).toContain("Nov 29");
    expect(title).toContain("2026");
  });

  it("keeps a month cell's clock short by dropping a zero minutes part", () => {
    const compact = (hour: number, minute: number) => formatCompactTime(at(2026, 11, 24, hour, minute), "en-US").replace(/\s/g, " ");
    expect(compact(14, 0)).toBe("2 PM");
    expect(compact(14, 30)).toBe("2:30 PM");
    // A 24-hour locale writes no AM/PM, so the hour alone is already unambiguous.
    expect(formatCompactTime(at(2026, 11, 24, 14, 0), "de-DE").replace(/\s/g, " ")).toMatch(/^14( Uhr)?$/);
  });
});

describe("event placement", () => {
  it("treats day overlap as half-open so a boundary is not a shared day", () => {
    const day = at(2026, 11, 24);
    const evening = eventOn("evening", at(2026, 11, 24, 22), at(2026, 11, 25, 1));
    expect(eventOverlapsDay(evening, day)).toBe(true);

    // Exactly at midnight: ends when the day starts, starts when it ends.
    const endsAtStart = eventOn("ends-at-start", at(2026, 11, 23, 22), at(2026, 11, 24));
    expect(eventOverlapsDay(endsAtStart, day)).toBe(false);
    const startsAtEnd = eventOn("starts-at-end", at(2026, 11, 25), at(2026, 11, 25, 2));
    expect(eventOverlapsDay(startsAtEnd, day)).toBe(false);
    expect(eventOverlapsDay(endsAtStart, at(2026, 11, 23))).toBe(true);
  });

  it("includes an event that touches the end of a day by a millisecond", () => {
    const day = at(2026, 11, 24);
    const late = eventOn("late", at(2026, 11, 24, 23, 59, 59, 999), at(2026, 11, 25, 1));
    expect(eventOverlapsDay(late, day)).toBe(true);
    expect(endOfDay(day)).toEqual(at(2026, 11, 24, 23, 59, 59, 999));
  });

  it("puts overlapping events in side-by-side lanes and reuses freed lanes", () => {
    const morning = eventOn("morning", at(2026, 11, 24, 9), at(2026, 11, 24, 10));
    const overlapping = eventOn("overlapping", at(2026, 11, 24, 9, 30), at(2026, 11, 24, 10, 30));
    const later = eventOn("later", at(2026, 11, 24, 11), at(2026, 11, 24, 12));
    const allDay = eventOn("all-day", at(2026, 11, 24), at(2026, 11, 25), true);

    const placed = layoutDayEvents([later, overlapping, morning, allDay]);
    expect(placed.map((item) => item.event.title)).toEqual(["morning", "overlapping", "later"]);
    expect(placed[0]).toMatchObject({ lane: 0, lanes: 2 });
    expect(placed[1]).toMatchObject({ lane: 1, lanes: 2 });
    // The lane frees up again once both events end.
    expect(placed[2]).toMatchObject({ lane: 0, lanes: 1 });
  });

  it("clamps a time to minutes inside the day", () => {
    const day = at(2026, 11, 24);
    expect(minutesIntoDay(at(2026, 11, 24, 0, 0), day)).toBe(0);
    expect(minutesIntoDay(at(2026, 11, 24, 9, 30), day)).toBe(570);
    expect(minutesIntoDay(at(2026, 11, 23, 22), day)).toBe(0);
    expect(minutesIntoDay(at(2026, 11, 25, 2), day)).toBe(24 * 60);
  });

  it("ignores events without a complete span", () => {
    const incomplete = create(CalendarEventSchema, { name: "calendar-events/incomplete", title: "No times" });
    expect(eventOverlapsDay(incomplete, at(2026, 11, 24))).toBe(false);
    expect(startOfDay(at(2026, 11, 24, 17, 5))).toEqual(at(2026, 11, 24));
  });
});
