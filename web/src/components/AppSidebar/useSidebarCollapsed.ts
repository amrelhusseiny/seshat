import { useCallback, useState } from "react";

/**
 * The desktop rail's width when it is minimized: one centered column of 28px rows with a gutter
 * wide enough for the focus ring. The rail keeps the brand, compose and the page destinations
 * within reach; the contextual sections return as soon as it opens.
 */
export const SIDEBAR_MINIMIZED_WIDTH = 72;

export const SIDEBAR_COLLAPSED_STORAGE_KEY = "memos-sidebar-collapsed";

const readStoredCollapsed = (): boolean => {
  try {
    return localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY) === "true";
  } catch (error) {
    console.warn(`Failed to load ${SIDEBAR_COLLAPSED_STORAGE_KEY} from localStorage:`, error);
    return false;
  }
};

/**
 * Whether the desktop sidebar is minimized. The choice is a preference, like the rail's width,
 * so it survives reloads; a narrow window still hides the whole rail behind the mobile header.
 */
export const useSidebarCollapsed = () => {
  const [collapsed, setCollapsedState] = useState(readStoredCollapsed);

  const setCollapsed = useCallback((next: boolean | ((current: boolean) => boolean)) => {
    setCollapsedState((current) => {
      const value = typeof next === "function" ? next(current) : next;
      try {
        localStorage.setItem(SIDEBAR_COLLAPSED_STORAGE_KEY, String(value));
      } catch (error) {
        console.warn(`Failed to persist ${SIDEBAR_COLLAPSED_STORAGE_KEY}:`, error);
      }
      return value;
    });
  }, []);

  const toggle = useCallback(() => setCollapsed((current) => !current), [setCollapsed]);
  const expand = useCallback(() => setCollapsed(false), [setCollapsed]);
  const minimize = useCallback(() => setCollapsed(true), [setCollapsed]);

  return { collapsed, setCollapsed, toggle, expand, minimize };
};

export default useSidebarCollapsed;
