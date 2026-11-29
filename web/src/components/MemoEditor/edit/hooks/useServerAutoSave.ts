import { useCallback, useEffect, useRef, useState } from "react";
import { useUpdateMemo } from "@/hooks/useMemoQueries";
import { validationService } from "../services";
import { useEditorStore } from "../state";

/** How long the editor waits after the last keystroke before it writes to the server. */
export const AUTO_SAVE_DELAY = 1500;
/** How long "Saved" stays in the toolbar before the indicator disappears. */
const SAVED_NOTICE_DURATION = 2500;
/** Snapshots kept for Undo, oldest first; one per successful auto-save. */
const MAX_HISTORY = 20;

export type AutoSaveStatus = "idle" | "saving" | "saved" | "error";

export interface ServerAutoSave {
  status: AutoSaveStatus;
  canUndo: boolean;
  /** Restores the content before the last auto-save and writes it back. */
  undo: () => void;
}

/**
 * Writes an existing memo's text to the server after a short idle, so leaving the
 * editor - clicking another memo, opening a dialog, closing the tab - does not throw
 * away what was typed. A manual save keeps owning everything else (attachments,
 * audience, Space); this only follows the text. It keeps one snapshot per save so
 * Undo can walk back through the session's changes.
 */
export const useServerAutoSave = (options: { memoName?: string; initialContent: string }): ServerAutoSave => {
  const { memoName, initialContent } = options;
  const store = useEditorStore();
  const { mutateAsync: updateMemo } = useUpdateMemo(memoName);
  const [status, setStatus] = useState<AutoSaveStatus>("idle");
  const [canUndo, setCanUndo] = useState(false);

  // The content the server holds, and the contents it held before each auto-save.
  const savedContentRef = useRef(initialContent);
  const historyRef = useRef<string[]>([]);
  const timerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const noticeTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const inFlightRef = useRef(false);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const persist = useCallback(
    async (content: string, { recordHistory = true }: { recordHistory?: boolean } = {}) => {
      if (!memoName || content === savedContentRef.current) return;
      clearTimeout(noticeTimerRef.current);
      inFlightRef.current = true;
      if (mountedRef.current) setStatus("saving");
      try {
        await updateMemo({
          update: { name: memoName, content },
          updateMask: ["content", "update_time"],
        });
        if (recordHistory && savedContentRef.current !== content) {
          historyRef.current = [...historyRef.current, savedContentRef.current].slice(-MAX_HISTORY);
          if (mountedRef.current) setCanUndo(true);
        }
        savedContentRef.current = content;
        if (!mountedRef.current) return;
        setStatus("saved");
        noticeTimerRef.current = setTimeout(() => {
          if (mountedRef.current) setStatus("idle");
        }, SAVED_NOTICE_DURATION);
      } catch {
        if (mountedRef.current) setStatus("error");
      } finally {
        inFlightRef.current = false;
      }
    },
    [memoName, updateMemo],
  );

  // Follow the store and reset the idle timer on every text change. The other
  // draft fields are ignored: a manual save owns them.
  useEffect(() => {
    if (!memoName) return;
    const run = () => {
      const state = store.getState();
      if (state.ui.isLoading.saving) return;
      if (state.content === savedContentRef.current) return;
      if (!validationService.canSave(state).valid) return;
      // A write is in flight: try again after another idle instead of dropping
      // the keystrokes that arrived while it ran.
      if (inFlightRef.current) {
        timerRef.current = setTimeout(run, AUTO_SAVE_DELAY);
        return;
      }
      void persist(state.content);
    };
    return store.subscribe(() => {
      const state = store.getState();
      if (state.ui.isLoading.saving || state.content === savedContentRef.current) return;
      if (!validationService.canSave(state).valid) return;
      clearTimeout(timerRef.current);
      timerRef.current = setTimeout(run, AUTO_SAVE_DELAY);
    });
  }, [store, memoName, persist]);

  // Leaving the editor (closing it, switching memo, navigating away) flushes the
  // last keystrokes instead of waiting out the timer that will never fire.
  useEffect(() => {
    if (!memoName) return;
    return () => {
      clearTimeout(timerRef.current);
      clearTimeout(noticeTimerRef.current);
      const state = store.getState();
      if (state.ui.isLoading.saving) return;
      if (state.content === savedContentRef.current) return;
      if (!validationService.canSave(state).valid) return;
      void persist(state.content, { recordHistory: false });
    };
  }, [store, memoName, persist]);

  const undo = useCallback(() => {
    const previous = historyRef.current.pop();
    if (previous === undefined) return;
    setCanUndo(historyRef.current.length > 0);
    // Put the old text back into the editor and write it at once; this step is
    // itself not undoable, or Undo would bounce between the same two versions.
    store.dispatch(store.actions.updateContent(previous));
    void persist(previous, { recordHistory: false });
  }, [persist, store]);

  return { status, canUndo, undo };
};
