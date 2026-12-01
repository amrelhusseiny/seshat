/**
 * The browser's IANA time zone, and its offset east of UTC. Activity stats are
 * grouped by local day on the server, which needs both: the zone so daylight
 * saving is respected, and the offset in case the server has no zone database.
 */
export const browserTimeZone = Intl.DateTimeFormat().resolvedOptions().timeZone || "";
export const browserUtcOffsetMinutes = -new Date().getTimezoneOffset();
