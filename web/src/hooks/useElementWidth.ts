import { useLayoutEffect, useRef, useState } from "react";

/**
 * Tracks an element's content width. It starts at 0 until the first layout pass,
 * and stays there where ResizeObserver is unavailable (such as jsdom), so callers
 * can treat 0 as "unknown" and fall back to their widest layout.
 */
export const useElementWidth = <T extends HTMLElement>() => {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(0);

  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    const apply = () => setWidth(element.clientWidth);
    apply();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(apply);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  return [ref, width] as const;
};
