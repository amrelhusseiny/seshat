import { useSyncExternalStore } from "react";
import i18n from "@/i18n";

type RelativeTimeFormat = "auto" | "relative" | "datetime";

interface RelativeTimeProps {
  date?: Date;
  /** Follow the date's age, or always show the absolute date and time. */
  format?: RelativeTimeFormat;
}

const MINUTE_MS = 60 * 1000;
const ABSOLUTE_THRESHOLD_MS = 30 * 24 * 60 * MINUTE_MS;

/**
 * One timer for every visible relative time. A minute is the finest step the
 * text shows, so they all update together instead of one timer per element.
 */
let currentMinute = Math.floor(Date.now() / MINUTE_MS);
const listeners = new Set<() => void>();
let ticker: ReturnType<typeof setInterval> | undefined;

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  if (!ticker) {
    ticker = setInterval(() => {
      const nextMinute = Math.floor(Date.now() / MINUTE_MS);
      if (nextMinute === currentMinute) return;
      currentMinute = nextMinute;
      for (const notify of listeners) notify();
    }, MINUTE_MS);
  }
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0 && ticker) {
      clearInterval(ticker);
      ticker = undefined;
    }
  };
};

const getSnapshot = () => Math.floor(Date.now() / MINUTE_MS);

const relativeFormats = new Map<string, Intl.RelativeTimeFormat>();
const relativeFormat = (locale: string): Intl.RelativeTimeFormat => {
  let format = relativeFormats.get(locale);
  if (!format) {
    format = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
    relativeFormats.set(locale, format);
  }
  return format;
};

const absoluteFormats = new Map<string, Intl.DateTimeFormat>();
const absoluteFormat = (locale: string, sameYear: boolean): Intl.DateTimeFormat => {
  const key = `${locale}|${sameYear}`;
  let format = absoluteFormats.get(key);
  if (!format) {
    format = new Intl.DateTimeFormat(locale, {
      weekday: "short",
      month: "short",
      day: "numeric",
      year: sameYear ? undefined : "numeric",
    });
    absoluteFormats.set(key, format);
  }
  return format;
};

const titleFormats = new Map<string, Intl.DateTimeFormat>();
const titleFormat = (locale: string): Intl.DateTimeFormat => {
  let format = titleFormats.get(locale);
  if (!format) {
    format = new Intl.DateTimeFormat(locale, {
      day: "numeric",
      month: "short",
      year: "numeric",
      hour: "numeric",
      minute: "2-digit",
      timeZoneName: "short",
    });
    titleFormats.set(locale, format);
  }
  return format;
};

/** The largest unit that reads naturally within the month the absolute date takes over. */
const formatRelative = (date: Date, locale: string, now: number): string => {
  const format = relativeFormat(locale);
  const sign = date.getTime() < now ? -1 : 1;
  const seconds = Math.floor(Math.abs(date.getTime() - now) / 1000);
  if (seconds < 10) return format.format(0, "second");
  if (seconds < 55) return format.format(sign * seconds, "second");

  const minutes = Math.round(seconds / 60);
  if (minutes < 55) return format.format(sign * minutes, "minute");

  const hours = Math.round(minutes / 60);
  const days = Math.floor(hours / 24);
  const hoursInDay = hours % 24;
  let roundedDays = days;
  if (days === 0 && hours >= 21) roundedDays = Math.round(hours / 24);
  else if (days >= 1 && hoursInDay >= 12) roundedDays = days + Math.round(hoursInDay / 24);
  if (roundedDays === 0) return format.format(sign * hours, "hour");
  if (roundedDays < 6 || roundedDays >= 27) return format.format(sign * roundedDays, "day");
  return format.format(sign * Math.round(roundedDays / 7), "week");
};

const formatAbsolute = (date: Date, locale: string, now: number): string =>
  absoluteFormat(locale, new Date(now).getFullYear() === date.getFullYear()).format(date);

const RelativeTime = ({ date, format = "relative" }: RelativeTimeProps) => {
  const minute = useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
  if (!date) return null;
  const now = minute * MINUTE_MS;
  const locale = i18n.language;
  const text =
    format === "datetime" || Math.abs(date.getTime() - now) > ABSOLUTE_THRESHOLD_MS
      ? formatAbsolute(date, locale, now)
      : formatRelative(date, locale, now);
  return (
    <time dateTime={date.toISOString()} title={titleFormat(locale).format(date)}>
      {text}
    </time>
  );
};

export default RelativeTime;
