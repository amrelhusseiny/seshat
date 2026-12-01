/**
 * The text of an edit that has not reached the server yet.
 *
 * A writer who reloads, closes the tab, or loses the connection a moment after typing
 * would otherwise lose the line: the editor writes to the server on an idle, and the
 * browser does not wait for that write. Every change is therefore also kept here, in
 * local storage, synchronously; the record is removed as soon as the server has the
 * same text, and the next session restores it when the memo on the server is still the
 * one the writer saw.
 */
export interface PendingEdit {
  content: string;
  /** When the text was last typed, on this machine's clock. */
  savedAt: number;
}

const STORAGE_PREFIX = "memos-pending-edit:";

/**
 * How far the server's clock may run ahead of this browser's before a pending record
 * is called older than the memo. Without it, a server a few seconds fast would throw
 * away text that was never written.
 */
const CLOCK_SKEW = 60_000;

const keyFor = (memoName: string) => `${STORAGE_PREFIX}${memoName}`;

export const pendingEditService = {
  save(memoName: string, content: string): void {
    try {
      localStorage.setItem(keyFor(memoName), JSON.stringify({ content, savedAt: Date.now() }));
    } catch {
      // Storage is unavailable or full: the server write is still the one that matters.
    }
  },

  /**
   * The pending text for `memoName`, unless the memo was written after it — by another
   * device, or by a flush that did land — in which case the older record is dropped
   * rather than replayed over newer text.
   */
  load(memoName: string, memoUpdatedAt?: Date): PendingEdit | undefined {
    try {
      const raw = localStorage.getItem(keyFor(memoName));
      if (!raw) return undefined;
      const parsed = JSON.parse(raw) as Partial<PendingEdit>;
      if (typeof parsed.content !== "string" || typeof parsed.savedAt !== "number") {
        localStorage.removeItem(keyFor(memoName));
        return undefined;
      }
      if (memoUpdatedAt && memoUpdatedAt.getTime() > parsed.savedAt + CLOCK_SKEW) {
        localStorage.removeItem(keyFor(memoName));
        return undefined;
      }
      return { content: parsed.content, savedAt: parsed.savedAt };
    } catch {
      return undefined;
    }
  },

  clear(memoName: string): void {
    try {
      localStorage.removeItem(keyFor(memoName));
    } catch {
      // Nothing to clear.
    }
  },
};
