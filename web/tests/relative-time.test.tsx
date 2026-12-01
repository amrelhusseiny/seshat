import { render, screen } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import RelativeTime from "@/components/RelativeTime";
import i18n from "@/i18n";

const now = new Date("2026-12-01T12:00:00Z");
const minutesBefore = (minutes: number) => new Date(now.getTime() - minutes * 60 * 1000);
const daysBefore = (days: number) => new Date(now.getTime() - days * 24 * 60 * 60 * 1000);

beforeAll(async () => {
  await i18n.changeLanguage("en");
});

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(now);
});

afterEach(() => {
  vi.useRealTimers();
});

describe("relative time", () => {
  it.each([
    [minutesBefore(5), "5 minutes ago"],
    [minutesBefore(2), "2 minutes ago"],
    [minutesBefore(180), "3 hours ago"],
    [new Date(now.getTime() - 26 * 60 * 60 * 1000), "yesterday"],
    [daysBefore(10), "last week"],
    [daysBefore(20), "3 weeks ago"],
    [daysBefore(28), "28 days ago"],
    [new Date(now.getTime() + 5 * 60 * 1000), "in 5 minutes"],
  ])("describes %s as %s", (date, expected) => {
    render(<RelativeTime date={date} />);
    expect(screen.getByText(expected)).toBeInTheDocument();
  });

  it.each([daysBefore(31), daysBefore(90)])("shows the absolute date instead of %s", (date) => {
    const { container } = render(<RelativeTime date={date} />);

    expect(screen.queryByText(/ago/)).not.toBeInTheDocument();
    expect(container.querySelector("time")?.textContent).toMatch(/^[A-Z][a-z]{2}, [A-Z][a-z]{2} \d{1,2}$/);
  });

  it("adds the year once the date is not in the current year", () => {
    render(<RelativeTime date={daysBefore(730)} />);

    expect(screen.queryByText(/ago/)).not.toBeInTheDocument();
    expect(screen.getByText(/2024/)).toBeInTheDocument();
  });

  it("can always show the absolute date, without the current year", () => {
    render(<RelativeTime date={new Date("2026-03-05T09:30:00Z")} format="datetime" />);

    expect(screen.getByText("Thu, Mar 5")).toBeInTheDocument();
  });

  it("carries the full date and time as a tooltip and a machine-readable value", () => {
    render(<RelativeTime date={new Date("2020-02-01T09:30:00Z")} />);

    const time = screen.getByText(/2020/);
    expect(time).toHaveAttribute("datetime", "2020-02-01T09:30:00.000Z");
    expect(time).toHaveAttribute("title", expect.stringContaining("Feb 1, 2020"));
  });

  it("renders nothing without a date", () => {
    const { container } = render(<RelativeTime />);
    expect(container).toBeEmptyDOMElement();
  });
});
