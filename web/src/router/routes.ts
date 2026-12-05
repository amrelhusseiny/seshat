import { matchPath } from "react-router-dom";

/**
 * Seshat is a single-user notebook. Home is the one memo collection; the rest are
 * tools that read the same collection. Multi-user places (Explore, Spaces and
 * creator feeds) do not exist, so a collection URL is always a global path.
 */
export const ROUTES = {
  HOME: "/",
  ABOUT: "/about",
  ATTACHMENTS: "/attachments",
  ARCHIVED: "/archived",
  CALENDAR: "/calendar",
  TASKS: "/tasks",
  MEMORY: "/memory",
  SEARCH: "/search",
  MAP: "/map",
  VIEWS: "/views",
  SETTING: "/setting",
  AUTH: "/auth",
  AUTH_SIGNUP: "/auth/signup",
  AUTH_ADMIN: "/auth/admin",
  AUTH_CALLBACK: "/auth/callback",
  SHARED_MEMO: "/memos/shares",
} as const;

/**
 * `/calendar/:year/:month/:day?` names a month or day of the memo activity calendar.
 * The year and month are required so a bare `/calendar` stays the events page.
 */
export const CALENDAR_ROUTE_PATTERN = `${ROUTES.CALENDAR}/:year?/:month?/:day?`;

/** The global memo calendar route: `/calendar` alone belongs to the events page. */
export const MEMO_CALENDAR_ROUTE_PATTERN = `${ROUTES.CALENDAR}/:year/:month/:day?`;

export type RouteKey = keyof typeof ROUTES;
export type RoutePath = (typeof ROUTES)[RouteKey];

/** Collection pages: the same notebook seen as a timeline, a calendar or a map. */
const COLLECTION_ROUTE_PATTERNS = [ROUTES.HOME, ROUTES.ATTACHMENTS, CALENDAR_ROUTE_PATTERN, ROUTES.MAP];

const matchesPathname = (path: string, pathname: string): boolean => matchPath({ path, caseSensitive: false }, pathname) !== null;

const isCollectionPathname = (pathname: string): boolean => COLLECTION_ROUTE_PATTERNS.some((path) => matchesPathname(path, pathname));

/**
 * The bare global `/calendar` is the personal events calendar, so only its month
 * and day pages are memo collections.
 */
const isGlobalCollectionPathname = (pathname: string): boolean => pathname !== ROUTES.CALENDAR && isCollectionPathname(pathname);

export interface CollectionRoute {
  /** The normalized pathname of the collection page. */
  pathname: string;
  isCollection: boolean;
}

/** Normalizes a URL to the collection page it names. */
export const resolveCollectionRoute = (path: string): CollectionRoute => {
  const pathname = (path.split(/[?#]/, 1)[0] || ROUTES.HOME).replace(/\/+$/, "") || ROUTES.HOME;
  return { pathname, isCollection: isGlobalCollectionPathname(pathname) };
};

/** Builds a collection URL. Kept as one helper so callers never assemble calendar paths themselves. */
export const buildCollectionPath = (pathname: string): string => {
  const route = resolveCollectionRoute(pathname);
  return route.isCollection ? route.pathname : pathname;
};

/** Carries the current collection view to another one; all collections are global. */
export const collectionPathForLocation = (pathname: string, _currentPath: string): string => buildCollectionPath(pathname);

/**
 * Creator filters and Space scopes belonged to shared notebooks. A single-user
 * notebook has one author, so these helpers only keep URLs clean of the old
 * query parameter.
 */
export const getCollectionCreator = (_search: string): string | undefined => undefined;

export const withCollectionCreator = (search: string): string => {
  const params = new URLSearchParams(search);
  params.delete("creator");
  const query = params.toString();
  return query ? `?${query}` : "";
};

/** The one author's timeline is Home. */
export const getCreatorHomePath = (_username: string): string => ROUTES.HOME;

/** Every collection belongs to the one notebook, so Home is its landing page. */
export const getCollectionHomePath = (_location: { pathname: string; search: string }): string => ROUTES.HOME;

/** Carries the collection's own filters between views, excluding view-specific query state. */
export const collectionNavigationPath = (pathname: string, location: { pathname: string; search: string }): string => {
  const route = resolveCollectionRoute(location.pathname);
  const filter = route.isCollection ? new URLSearchParams(location.search).get("filter") : null;
  const search = filter ? new URLSearchParams({ filter }).toString() : "";
  return `${buildCollectionPath(pathname)}${search ? `?${search}` : ""}`;
};

/** A creator switch has nowhere else to go in a single-user notebook. */
export const getCreatorSwitchPath = (
  _location: { pathname: string; search: string; hash?: string },
  _username?: string,
  _currentUsername?: string,
): string => ROUTES.HOME;

/** Home is the only place outside a collection. */
export const getPlaceSwitchPath = (_location: { pathname: string; search: string; hash?: string }, _username?: string): string =>
  ROUTES.HOME;

/** Switching places stays on the current page; there are no Space timelines left to enter. */
export const getSpaceSwitchPath = (location: { pathname: string; search: string; hash?: string }): string =>
  `${location.pathname}${location.search}${location.hash || ""}`;
