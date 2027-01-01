import { describe, expect, it } from "vitest";
import { browserTimeZone, isValidTimeZone, timeZoneMatchesSearch, timeZoneOptions } from "@/components/EventCalendar/timezones";

describe("calendar time zones", () => {
  it("accepts IANA zones and rejects unknown names", () => {
    expect(isValidTimeZone("Europe/Berlin")).toBe(true);
    expect(isValidTimeZone("UTC")).toBe(true);
    expect(isValidTimeZone("Mars/Olympus")).toBe(false);
    expect(isValidTimeZone("")).toBe(false);
  });

  it("lists UTC, the browser zone and the current value without duplicates", () => {
    const options = timeZoneOptions("Europe/Berlin");
    expect(options[0]).toBe("UTC");
    expect(options).toContain("Europe/Berlin");
    expect(options).toContain(browserTimeZone());
    expect(new Set(options).size).toBe(options.length);
  });

  it("filters zone names ignoring case and separators", () => {
    expect(timeZoneMatchesSearch("America/New_York", "new york")).toBe(true);
    expect(timeZoneMatchesSearch("Europe/Berlin", "berlin")).toBe(true);
    expect(timeZoneMatchesSearch("Europe/Berlin", "europe/berlin")).toBe(true);
    expect(timeZoneMatchesSearch("Europe/Berlin", "tokyo")).toBe(false);
    expect(timeZoneMatchesSearch("Europe/Berlin", "  ")).toBe(true);
  });
});
