import { createBrowserRouter, Navigate, type RouteObject } from "react-router-dom";
import App from "@/App";
import { ChunkLoadErrorFallback } from "@/components/ErrorBoundary";
import { preloadMemoEditing } from "@/components/MemoEditor/preload";
import MainLayout from "@/layouts/MainLayout";
import RootLayout from "@/layouts/RootLayout";
import { lazyWithReload } from "@/utils/lazy";
import { RequireAuthRoute, RequireFullInitializationRoute, RequireGuestRoute, RequireInstanceInitializationRoute } from "./guards";
import { LegacyProfileRedirect } from "./LegacyProfileRedirect";
import { MEMO_CALENDAR_ROUTE_PATTERN, ROUTES } from "./routes";

const AdminSignIn = lazyWithReload(() => import("@/pages/AdminSignIn"));
const About = lazyWithReload(() => import("@/pages/About"));
const Archived = lazyWithReload(() => import("@/pages/Archived"));
const AuthCallback = lazyWithReload(() => import("@/pages/AuthCallback"));
const MemoMap = lazyWithReload(() => import("@/pages/Map"));
const Calendar = lazyWithReload(() => import("@/pages/Calendar"));
const CalendarEvents = lazyWithReload(() => import("@/pages/CalendarEvents"));
const Tasks = lazyWithReload(() => import("@/pages/Tasks"));
const Memory = lazyWithReload(() => import("@/pages/Memory"));
// Home composes at once for the owner, so the page's code arrives together with the
// editing session's and the composer renders with the page, never after it.
const ComposingHome = lazyWithReload(() => Promise.all([import("@/pages/Home"), preloadMemoEditing()]).then(([page]) => page));
const MemoDetail = lazyWithReload(() => import("@/pages/MemoDetail"));
const NotFound = lazyWithReload(() => import("@/pages/NotFound"));
const PermissionDenied = lazyWithReload(() => import("@/pages/PermissionDenied"));
const Attachments = lazyWithReload(() => import("@/pages/Attachments"));
const Setting = lazyWithReload(() => import("@/pages/Setting"));
const MemoViews = lazyWithReload(() => import("@/pages/MemoViews"));
const SignIn = lazyWithReload(() => import("@/pages/SignIn"));
const SignUp = lazyWithReload(() => import("@/pages/SignUp"));
const Search = lazyWithReload(() => import("@/pages/Search"));

// Backward compatibility alias.
export const Routes = ROUTES;
export { ROUTES };

/**
 * Static route configuration. Exported so tests can assert on the tree shape
 * (e.g. that `/auth/callback` stays outside the guest-only guard subtree) and
 * so integration tests can drive a `createMemoryRouter` over the same tree.
 */
export const routeConfig: RouteObject[] = [
  {
    path: "/",
    element: <App />,
    errorElement: <ChunkLoadErrorFallback />,
    children: [
      {
        path: Routes.AUTH,
        children: [
          // The OAuth callback must run regardless of the current session — an
          // authenticated tab elsewhere must not block it from consuming its
          // one-time OAuth state. Keep it outside the guest-only subtree.
          { path: "callback", element: <AuthCallback /> },
          {
            element: <RequireInstanceInitializationRoute />,
            children: [
              {
                element: <RequireGuestRoute />,
                children: [
                  { path: "", element: <SignIn /> },
                  { path: "admin", element: <AdminSignIn /> },
                  { path: "signup", element: <SignUp /> },
                ],
              },
            ],
          },
        ],
      },
      // Backward compatibility: the old `/home` URL now lives at `/`.
      { path: "home", element: <Navigate to={Routes.HOME} replace /> },
      // Explore was the shared, all-creators feed. A single-user notebook has one
      // feed, so old links land on Home.
      { path: "explore", element: <Navigate to={Routes.HOME} replace /> },
      {
        element: <RootLayout />,
        children: [
          {
            element: <MainLayout />,
            children: [
              { index: true, element: <ComposingHome /> },
              {
                element: <RequireInstanceInitializationRoute />,
                children: [{ path: Routes.ABOUT, element: <About /> }],
              },
              // Search reads the notebook's memos; tasks and events join it once signed in.
              { path: Routes.SEARCH, element: <Search /> },
              { path: "memos/:uid", element: <MemoDetail /> },
              { path: "memos/shares/:token", element: <MemoDetail /> },
              // Old author links now belong to the one notebook's Home.
              { path: "u/:username", element: <LegacyProfileRedirect /> },
              // The memo activity calendar stays public. A year and month are required
              // so the bare `/calendar` below is the personal events calendar.
              { path: MEMO_CALENDAR_ROUTE_PATTERN, element: <Calendar /> },
              {
                element: <RequireAuthRoute />,
                children: [
                  { path: Routes.ARCHIVED, element: <Archived /> },
                  // Personal plans: tasks and the events calendar need a signed-in caller.
                  { path: Routes.TASKS, element: <Tasks /> },
                  { path: Routes.MEMORY, element: <Memory /> },
                  { path: Routes.CALENDAR, element: <CalendarEvents /> },
                  {
                    element: <RequireFullInitializationRoute />,
                    children: [{ path: Routes.VIEWS, element: <MemoViews /> }],
                  },
                ],
              },
            ],
          },
          {
            element: <RequireFullInitializationRoute />,
            children: [{ path: Routes.MAP, element: <MemoMap /> }],
          },
          {
            element: <RequireAuthRoute />,
            children: [
              {
                element: <RequireFullInitializationRoute />,
                children: [
                  { path: Routes.ATTACHMENTS, element: <Attachments /> },
                  { path: Routes.SETTING, element: <Setting /> },
                ],
              },
            ],
          },
          { path: "403", element: <PermissionDenied /> },
          { path: "404", element: <NotFound /> },
          { path: "*", element: <NotFound /> },
        ],
      },
    ],
  },
];

const router = createBrowserRouter(routeConfig);

export default router;
