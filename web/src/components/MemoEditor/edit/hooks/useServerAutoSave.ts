import { useCallback, useEffect, useRef, useState } from "react";
import { flushMemoContent } from "@/connect";
import { useUpdateMemo } from "@/hooks/useMemoQueries";
import { pendingEditService, validationService } from "../services";
import { useEditorStore } from "../state";

/** How long the editor waits after the last keystroke before it writes to the server. */
export const AUTO_SAVE_DELAY = 1000;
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
 * Writes an existing memo's text to the server while it is being written, so leaving
 * the editor - clicking another memo, opening a dialog, closing the tab - does not throw
 * away what was typed. A manual save keeps owning everything else (attachments,
 * audience, Space); this only follows the text.
 *
 * Nothing the writer types waits for that idle to be safe: every change is mirrored to
 * local storage, a reload restores it and sends it, and a page that goes away mid-idle
 * finishes the write with a request the browser keeps alive. It keeps one snapshot per
 * save so Undo can walk back through the session's changes.
 */
export const useServerAutoSave = (options: {
  memoName?: string;
  initialContent: string;
  /** When the server last wrote the memo, to tell text this editor lost from text someone else wrote. */
  memoUpdatedAt?: Date;
}): ServerAutoSave => {
  const { memoName, initialContent, memoUpdatedAt } = options;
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
  const restoredRef = useRef(false);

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
        // The server has this text now; nothing is left to recover.
        if (store.getState().content === content) pendingEditService.clear(memoName);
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
    [memoName, updateMemo, store],
  );

  // Text a reload, a closed tab or a lost connection kept from the server is put back
  // into the editor and sent before anything else, so opening the memo shows the work
  // and the server catches up.
  useEffect(() => {
    if (restoredRef.current || !memoName) return;
    restoredRef.current = true;
    const pending = pendingEditService.load(memoName, memoUpdatedAt);
    if (!pending || pending.content.trim() === "") return;
    if (pending.content === savedContentRef.current) {
      pendingEditService.clear(memoName);
      return;
    }
    store.dispatch(store.actions.updateContent(pending.content));
    void persist(pending.content);
  }, [store, memoName, memoUpdatedAt, persist]);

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
      if (!state.content.trim()) {
        // Nothing worth recovering, and a blank memo cannot be written.
        pendingEditService.clear(memoName);
        return;
      }
      if (state.content === savedContentRef.current) {
        pendingEditService.clear(memoName);
        return;
      }
      // Mirror the text before any of the below can skip the write: this is what
      // makes a reload harmless even when the server write never starts.
      pendingEditService.save(memoName, state.content);
      if (state.ui.isLoading.saving) return;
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

  // A page that goes away - a reload, a closed tab, a phone switching apps - has no
  // time for the queued idle, and an ordinary request is cancelled with it. The text
  // is already safe in local storage; this is the attempt to also land it now, with a
  // request the browser finishes on its own.
  useEffect(() => {
    if (!memoName) return;
    const flush = () => {
      const state = store.getState();
      if (state.ui.isLoading.saving) return;
      if (state.content === savedContentRef.current) return;
      if (!validationService.canSave(state).valid) return;
      void flushMemoContent(memoName, state.content).catch(() => undefined);
    };
    const flushIfHidden = () => {
      if (document.visibilityState === "hidden") flush();
    };
    window.addEventListener("pagehide", flush);
    document.addEventListener("visibilitychange", flushIfHidden);
    return () => {
      window.removeEventListener("pagehide", flush);
      document.removeEventListener("visibilitychange", flushIfHidden);
    };
  }, [store, memoName]);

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
