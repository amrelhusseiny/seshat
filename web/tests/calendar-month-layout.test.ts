import { describe, expect, it } from "vitest";
import { monthCellLayout } from "@/components/EventCalendar/MonthView";

describe("month cell layout", () => {
  it("keeps the widest layout before the cell has been measured", () => {
    expect(monthCellLayout(0)).toEqual({ compact: false, showTime: true, maxVisible: 3 });
  });

  it("falls back to a dot per event on a phone", () => {
    expect(monthCellLayout(51)).toEqual({ compact: true, showTime: false, maxVisible: 0 });
    expect(monthCellLayout(83)).toEqual({ compact: true, showTime: false, maxVisible: 0 });
  });

  it("drops the clock before it drops the titles", () => {
    expect(monthCellLayout(84).compact).toBe(false);
    expect(monthCellLayout(84).showTime).toBe(false);
    expect(monthCellLayout(100).maxVisible).toBe(2);
    expect(monthCellLayout(130).maxVisible).toBe(3);
  });

  it("spends a roomy cell's width on the time", () => {
    expect(monthCellLayout(148)).toEqual({ compact: false, showTime: true, maxVisible: 3 });
    expect(monthCellLayout(220)).toEqual({ compact: false, showTime: true, maxVisible: 3 });
  });
});
