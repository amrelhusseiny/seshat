import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import TimezonePicker from "@/components/EventCalendar/TimezonePicker";

describe("<TimezonePicker>", () => {
  it("filters time zones and picks one", async () => {
    const picked: string[] = [];
    render(<TimezonePicker value="UTC" onChange={(zone) => picked.push(zone)} />);

    const input = await screen.findByRole("combobox", { name: "Time zone" });
    fireEvent.click(screen.getByRole("button", { name: "Time zone" }));
    fireEvent.change(input, { target: { value: "berlin" } });
    fireEvent.click(await screen.findByRole("option", { name: "Europe/Berlin" }));

    expect(picked).toEqual(["Europe/Berlin"]);
  });
});
