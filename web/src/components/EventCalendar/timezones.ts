/** Time zone helpers shared by the event editor and its picker. */

// A compact fallback for runtimes without Intl.supportedValuesOf (older Safari,
// some WebViews). Modern browsers return the full IANA list.
const FALLBACK_TIME_ZONES = [
  "Africa/Cairo",
  "Africa/Johannesburg",
  "Africa/Lagos",
  "Africa/Nairobi",
  "America/Anchorage",
  "America/Argentina/Buenos_Aires",
  "America/Bogota",
  "America/Chicago",
  "America/Denver",
  "America/Los_Angeles",
  "America/Mexico_City",
  "America/New_York",
  "America/Phoenix",
  "America/Sao_Paulo",
  "America/Toronto",
  "America/Vancouver",
  "Asia/Bangkok",
  "Asia/Dhaka",
  "Asia/Dubai",
  "Asia/Hong_Kong",
  "Asia/Jakarta",
  "Asia/Jerusalem",
  "Asia/Karachi",
  "Asia/Kolkata",
  "Asia/Manila",
  "Asia/Riyadh",
  "Asia/Seoul",
  "Asia/Shanghai",
  "Asia/Singapore",
  "Asia/Taipei",
  "Asia/Tehran",
  "Asia/Tokyo",
  "Atlantic/Azores",
  "Australia/Adelaide",
  "Australia/Brisbane",
  "Australia/Melbourne",
  "Australia/Perth",
  "Australia/Sydney",
  "Europe/Amsterdam",
  "Europe/Athens",
  "Europe/Berlin",
  "Europe/Brussels",
  "Europe/Bucharest",
  "Europe/Budapest",
  "Europe/Copenhagen",
  "Europe/Dublin",
  "Europe/Helsinki",
  "Europe/Istanbul",
  "Europe/Lisbon",
  "Europe/London",
  "Europe/Madrid",
  "Europe/Moscow",
  "Europe/Oslo",
  "Europe/Paris",
  "Europe/Prague",
  "Europe/Rome",
  "Europe/Stockholm",
  "Europe/Vienna",
  "Europe/Warsaw",
  "Europe/Zurich",
  "Pacific/Auckland",
  "Pacific/Honolulu",
  "UTC",
];

/** The IANA zone the browser reports, or UTC when it cannot be determined. */
export const browserTimeZone = (): string => {
  try {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    return zone && isValidTimeZone(zone) ? zone : "UTC";
  } catch {
    return "UTC";
  }
};

/** Reports whether the runtime accepts zone as an IANA time zone. */
export const isValidTimeZone = (zone: string): boolean => {
  if (!zone.trim()) return false;
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: zone }).format(new Date());
    return true;
  } catch {
    return false;
  }
};

const supportedTimeZones = (): string[] => {
  const intl = Intl as typeof Intl & { supportedValuesOf?: (key: "timeZone") => string[] };
  try {
    const supported = intl.supportedValuesOf?.("timeZone");
    if (supported && supported.length > 0) return supported;
  } catch {
    // Fall through to the curated list.
  }
  return FALLBACK_TIME_ZONES;
};

/** All selectable time zones, always including UTC, the browser's zone and the current value. */
export const timeZoneOptions = (include?: string): string[] => {
  const zones = new Set<string>(supportedTimeZones());
  zones.add("UTC");
  zones.add(browserTimeZone());
  if (include && isValidTimeZone(include)) zones.add(include);
  return [...zones].sort((a, b) => {
    if (a === "UTC") return -1;
    if (b === "UTC") return 1;
    return a.localeCompare(b);
  });
};

/** Matches "Europe/Berlin" for queries such as "berlin", "europe berlin" or "europe/berlin". */
export const timeZoneMatchesSearch = (zone: string, query: string): boolean => {
  const normalize = (value: string) => value.trim().toLowerCase().replace(/[/_]+/g, " ");
  const needle = normalize(query);
  if (!needle) return true;
  return normalize(zone).includes(needle);
};
