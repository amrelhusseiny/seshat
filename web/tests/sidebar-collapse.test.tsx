import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import useSidebarCollapsed, { SIDEBAR_COLLAPSED_STORAGE_KEY } from "@/components/AppSidebar/useSidebarCollapsed";

// The minimized rail is a preference, not a transient toggle: a reload must not reopen a rail
// the user folded away, and the stored value is the only thing that survives the session.

describe("useSidebarCollapsed", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("starts open when nothing is stored", () => {
    const { result } = renderHook(() => useSidebarCollapsed());
    expect(result.current.collapsed).toBe(false);
  });

  it("toggles, persists and restores the minimized rail", () => {
    const { result, unmount } = renderHook(() => useSidebarCollapsed());

    act(() => result.current.toggle());

    expect(result.current.collapsed).toBe(true);
    expect(localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY)).toBe("true");

    unmount();
    const restored = renderHook(() => useSidebarCollapsed());
    expect(restored.result.current.collapsed).toBe(true);
  });

  it("expands explicitly and writes the open state back", () => {
    localStorage.setItem(SIDEBAR_COLLAPSED_STORAGE_KEY, "true");
    const { result } = renderHook(() => useSidebarCollapsed());
    expect(result.current.collapsed).toBe(true);

    act(() => result.current.expand());

    expect(result.current.collapsed).toBe(false);
    expect(localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY)).toBe("false");
  });

  it("falls back to open when the stored value is unreadable", () => {
    localStorage.setItem(SIDEBAR_COLLAPSED_STORAGE_KEY, "not-a-boolean");
    const { result } = renderHook(() => useSidebarCollapsed());
    expect(result.current.collapsed).toBe(false);
  });
});
