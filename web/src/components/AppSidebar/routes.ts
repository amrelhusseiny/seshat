import { matchPath } from "react-router-dom";
import { isCalendarRoute, isMemoScopeRoute, type MemoScope, resolveMemoScope } from "@/lib/memo-views";
import { getCollectionHomePath, ROUTES, resolveCollectionRoute } from "@/router/routes";

export type SidebarRouteKind =
  | MemoScope
  | "views"
  | "calendar"
  | "calendar-events"
  | "tasks"
  | "search"
  | "map"
  | "attachments"
  | "settings"
  | "memo"
  | "common";

export type RouteSearchScope = "route-collection" | "user-collection" | "all";

export interface RouteActionPolicy {
  searchScope: RouteSearchScope;
  /** When absent, Quick Find stays on the current route. */
  searchDestination?: string;
}

export const getSidebarRouteKind = (path: string): SidebarRouteKind => {
  const route = resolveCollectionRoute(path);
  const normalizedPath = route.pathname;
  if (isMemoScopeRoute(normalizedPath)) return resolveMemoScope(normalizedPath);
  if (normalizedPath === ROUTES.CALENDAR) return "calendar-events";
  if (normalizedPath === ROUTES.TASKS) return "tasks";
  if (normalizedPath === ROUTES.SEARCH) return "search";
  if (matchPath(ROUTES.VIEWS, normalizedPath)) return "views";
  if (isCalendarRoute(normalizedPath)) return "calendar";
  if (matchPath(ROUTES.MAP, normalizedPath)) return "map";
  if (matchPath(ROUTES.ATTACHMENTS, normalizedPath)) return "attachments";
  if (matchPath(ROUTES.SETTING, normalizedPath)) return "settings";
  if (matchPath("/memos/:uid", normalizedPath) || matchPath(`${ROUTES.SHARED_MEMO}/:token`, normalizedPath)) return "memo";
  return "common";
};

/**
 * Keeps read/search scope explicit at route boundaries. Compose placement needs no
 * policy: there is one notebook and one collection.
 */
export const getRouteActionPolicy = (path: string, search = ""): RouteActionPolicy => {
  const kind = getSidebarRouteKind(path);

  if (kind === "home") return { searchScope: "route-collection" };
  if (kind === "archived") return { searchScope: "user-collection" };

  // Calendar and attachments browse the route collection but are not memo lists
  // themselves, so a search leaves for the collection's Home.
  if (kind === "calendar" || kind === "map" || kind === "attachments") {
    return { searchScope: "route-collection", searchDestination: getCollectionHomePath({ pathname: path, search }) };
  }

  return { searchScope: "all", searchDestination: ROUTES.HOME };
};
