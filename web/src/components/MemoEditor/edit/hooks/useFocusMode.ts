import { useCallback, useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { FOCUS_MODE_STYLES } from "../constants";

/**
 * Manages the DOM-only parts of focus mode: body scroll locking, a measured
 * placeholder height that keeps masonry/grid layouts stable while the editor
 * itself is fixed above the page, and the view transition that grows the frame
 * out of its place on the page and back.
 */
export function useFocusMode(isFocusMode: boolean) {
  const containerRef = useRef<HTMLDivElement>(null);
  // Only read while the frame is out of the page, and only known when it leaves:
  // measuring on mount would force a layout of the whole page on every inline
  // editor, to remember a height that most sessions never use.
  const [placeholderHeight, setPlaceholderHeight] = useState(0);

  useEffect(() => {
    if (!isFocusMode) return;

    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = previousOverflow;
    };
  }, [isFocusMode]);

  const transitionRef = useRef<ViewTransition | null>(null);
  /**
   * Runs `toggle` as a view transition: the frame alone carries a transition name,
   * so it morphs between its place on the page and the focus sheet while the page
   * cross-fades under the backdrop. Without view transitions it simply toggles.
   */
  const animateFocusMode = useCallback((toggle: () => void) => {
    const container = containerRef.current;
    // The frame is still in its place here, so this is the height to hold.
    const height = container?.getBoundingClientRect().height ?? 0;
    const apply = () => {
      if (height > 0) setPlaceholderHeight(height);
      flushSync(toggle);
    };
    if (!container || !document.startViewTransition) {
      apply();
      return;
    }
    container.style.viewTransitionName = FOCUS_MODE_STYLES.transitionName;
    const transition = document.startViewTransition(apply);
    transitionRef.current = transition;
    // A second toggle mid-flight skips this transition and rejects `ready`.
    transition.ready.catch(() => {});
    void transition.finished.finally(() => {
      // A skipped transition finishes while the next one still needs the name.
      if (transitionRef.current !== transition) return;
      transitionRef.current = null;
      container.style.viewTransitionName = "";
    });
  }, []);

  return {
    containerRef,
    placeholderHeight,
    animateFocusMode,
  };
}
