import { describe, expect, it } from "vitest";
import { getRouteActionPolicy, getSidebarRouteKind } from "@/components/AppSidebar/routes";
import { createMemoNavigationState, resolveMemoDetailOrigin, withMemoFilter } from "@/components/MemoView/navigation";
import { isMemoCollectionRoute } from "@/lib/memo-views";
import { getSpaceSwitchPath, resolveCollectionRoute } from "@/router/routes";

describe("map navigation", () => {
  it("recognizes /map as a filterable collection", () => {
    expect(resolveCollectionRoute("/map").isCollection).toBe(true);
    expect(isMemoCollectionRoute("/map")).toBe(true);
    expect(getSidebarRouteKind("/map")).toBe("map");
  });

  it("preserves viewport, selection and filters across memo detail", () => {
    const search = "?lat=35&lng=135&zoom=14&memo=memos%2Fone&filter=tagSearch%3Atravel";
    expect(getSpaceSwitchPath({ pathname: "/map", search })).toBe(`/map${search}`);
    expect(resolveMemoDetailOrigin(createMemoNavigationState(`/map${search}`))).toBe(`/map${search}`);
    expect(withMemoFilter(`/map${search}`, "tagSearch:food")).toContain("lat=35&lng=135&zoom=14&memo=memos%2Fone&filter=tagSearch%3Afood");
  });

  it("sends Quick Find to Home, the one memo feed", () => {
    expect(getRouteActionPolicy("/map")).toEqual({ searchScope: "route-collection", searchDestination: "/" });
  });
});
