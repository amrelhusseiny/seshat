import { describe, expect, it } from "vitest";
import { getRouteActionPolicy, getSidebarRouteKind } from "@/components/AppSidebar/routes";

describe("sidebar route content", () => {
  it.each([
    ["/", "home"],
    ["/archived", "archived"],
    ["/ARCHIVED/", "archived"],
    ["/u/steven", "common"],
    ["/U/Steven/", "common"],
    ["/views", "views"],
    ["/Views/", "views"],
    ["/calendar", "calendar-events"],
    ["/tasks", "tasks"],
    ["/calendar/2026/08", "calendar"],
    ["/Calendar/2026/08/02/", "calendar"],
    ["/attachments", "attachments"],
    ["/Attachments/", "attachments"],
    ["/setting", "settings"],
    ["/Setting/", "settings"],
    ["/memos/abc", "memo"],
    ["/Memos/ABC/", "memo"],
    ["/memos/shares/token", "memo"],
    ["/Memos/Shares/token/", "memo"],
    ["/about", "common"],
    ["/explore", "common"],
    ["/403", "common"],
    ["/404", "common"],
    ["/unknown", "common"],
  ])("maps %s to %s content", (path, kind) => {
    expect(getSidebarRouteKind(path)).toBe(kind);
  });

  it("keeps search in the route collection on Home", () => {
    expect(getRouteActionPolicy("/")).toEqual({
      searchScope: "route-collection",
    });
  });

  it.each(["/archived", "/ARCHIVED/"])("keeps %s in the user archive", (path) => {
    expect(getRouteActionPolicy(path)).toEqual({
      searchScope: "user-collection",
    });
  });

  it.each(["/attachments", "/calendar/2026/08/02"])("keeps the All scope when %s sends search to Home", (path) => {
    expect(getRouteActionPolicy(path)).toEqual({
      searchScope: "route-collection",
      searchDestination: "/",
    });
  });

  it.each(["/setting", "/views", "/about", "/memos/abc", "/memos/shares/token", "/403", "/404", "/unknown", "/calendar", "/tasks"])(
    "sends search to Home on %s",
    (path) => {
      expect(getRouteActionPolicy(path)).toEqual({
        searchScope: "all",
        searchDestination: "/",
      });
    },
  );
});
