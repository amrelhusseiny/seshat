import { act, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { beforeEach, describe, expect, it } from "vitest";
import { TimelineViewProvider, useView } from "@/contexts/ViewContext";

const storageKey = "memos-view-setting";
const saved = { timeBasis: "update_time", orderByTimeAsc: true, maxColumns: 3 };
const defaults = { timeBasis: "create_time", orderByTimeAsc: false, maxColumns: 1 };

function Probe() {
  const { timeBasis, orderByTimeAsc, maxColumns } = useView();
  return <output>{JSON.stringify({ timeBasis, orderByTimeAsc, maxColumns })}</output>;
}

function renderRoute(path: string) {
  const router = createMemoryRouter(
    [
      {
        path: "*",
        element: (
          <TimelineViewProvider>
            <Probe />
          </TimelineViewProvider>
        ),
      },
    ],
    { initialEntries: [path] },
  );
  render(<RouterProvider router={router} />);
  return router;
}

const settings = () => JSON.parse(screen.getByRole("status").textContent ?? "{}");

describe("Timeline display settings scope", () => {
  beforeEach(() => localStorage.setItem(storageKey, JSON.stringify(saved)));

  it.each(["/", "/?creator=alice"])("applies saved preferences to %s", (path) => {
    renderRoute(path);
    expect(settings()).toEqual(saved);
  });

  it.each(["/calendar", "/map", "/archived", "/attachments", "/memos/example", "/memos/shares/example", "/setting", "/views"])(
    "keeps %s independent of Timeline preferences",
    (path) => {
      renderRoute(path);
      expect(settings()).toEqual(defaults);
    },
  );

  it("restores Timeline preferences after visiting another view without overwriting storage", async () => {
    const router = renderRoute("/?creator=alice");
    expect(settings()).toEqual(saved);
    await act(() => router.navigate("/calendar?filter=tagSearch%3Awork"));
    expect(settings()).toEqual(defaults);
    await act(() => router.navigate("/?creator=alice"));
    expect(settings()).toEqual(saved);
    expect(JSON.parse(localStorage.getItem(storageKey) ?? "{}")).toEqual(saved);
  });
});
