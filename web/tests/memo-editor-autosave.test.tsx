import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AUTO_SAVE_DELAY, useServerAutoSave } from "@/components/MemoEditor/edit/hooks/useServerAutoSave";
import { pendingEditService } from "@/components/MemoEditor/edit/services/pendingEdit";
import { createInitialState, EditorProvider, useEditorContext, useEditorSelector } from "@/components/MemoEditor/edit/state";

const { updateMemo, flushMemoContent } = vi.hoisted(() => ({ updateMemo: vi.fn(), flushMemoContent: vi.fn() }));
vi.mock("@/hooks/useMemoQueries", () => ({ useUpdateMemo: () => ({ mutateAsync: updateMemo }) }));
vi.mock("@/connect", () => ({ flushMemoContent }));

const Probe = ({ memoName, initialContent, memoUpdatedAt }: { memoName?: string; initialContent: string; memoUpdatedAt?: Date }) => {
  const autoSave = useServerAutoSave({ memoName, initialContent, memoUpdatedAt });
  const content = useEditorSelector((state) => state.content);
  const { actions, dispatch } = useEditorContext();
  return (
    <div>
      <button type="button" onClick={() => dispatch(actions.updateContent("changed"))}>
        change
      </button>
      <button type="button" onClick={() => dispatch(actions.updateContent("changed twice"))}>
        change again
      </button>
      <button type="button" onClick={autoSave.undo}>
        undo
      </button>
      <output data-testid="content">{content}</output>
      <output data-testid="status">{autoSave.status}</output>
      <output data-testid="can-undo">{String(autoSave.canUndo)}</output>
    </div>
  );
};

const renderProbe = (initialContent: string, memoName: string | null = "memos/one", memoUpdatedAt?: Date) =>
  render(
    <EditorProvider initialEditorState={{ ...createInitialState(), content: initialContent }}>
      <Probe memoName={memoName ?? undefined} initialContent={initialContent} memoUpdatedAt={memoUpdatedAt} />
    </EditorProvider>,
  );

const settle = () => act(async () => {});

describe("memo server auto-save", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    localStorage.clear();
    updateMemo.mockReset();
    updateMemo.mockImplementation(async ({ update }: { update: { content?: string } }) => update);
    flushMemoContent.mockReset();
    flushMemoContent.mockImplementation(async () => undefined);
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("writes the text after an idle instead of on every keystroke", async () => {
    renderProbe("original");

    fireEvent.click(screen.getByRole("button", { name: "change" }));
    expect(updateMemo).not.toHaveBeenCalled();

    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY);
    });
    await settle();

    expect(updateMemo).toHaveBeenCalledTimes(1);
    expect(updateMemo).toHaveBeenCalledWith({
      update: { name: "memos/one", content: "changed" },
      updateMask: ["content", "update_time"],
    });
    expect(screen.getByTestId("status")).toHaveTextContent("saved");
  });

  it("restarts the idle on every change and writes only the latest text", async () => {
    renderProbe("original");

    fireEvent.click(screen.getByRole("button", { name: "change" }));
    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY - 100);
    });
    fireEvent.click(screen.getByRole("button", { name: "change again" }));
    await act(async () => {
      vi.advanceTimersByTime(100);
    });
    expect(updateMemo).not.toHaveBeenCalled();

    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY);
    });
    await settle();
    expect(updateMemo).toHaveBeenCalledTimes(1);
    expect(updateMemo).toHaveBeenCalledWith({
      update: { name: "memos/one", content: "changed twice" },
      updateMask: ["content", "update_time"],
    });
  });

  it("undoes the last auto-save in the editor and on the server", async () => {
    renderProbe("original");

    fireEvent.click(screen.getByRole("button", { name: "change" }));
    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY);
    });
    await settle();
    expect(screen.getByTestId("can-undo")).toHaveTextContent("true");

    fireEvent.click(screen.getByRole("button", { name: "undo" }));
    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY);
    });
    await settle();

    expect(updateMemo).toHaveBeenLastCalledWith({
      update: { name: "memos/one", content: "original" },
      updateMask: ["content", "update_time"],
    });
    expect(screen.getByTestId("can-undo")).toHaveTextContent("false");
  });

  it("flushes an unsaved change when the editor closes", async () => {
    const { unmount } = renderProbe("original");

    fireEvent.click(screen.getByRole("button", { name: "change" }));
    act(() => unmount());
    await settle();

    expect(updateMemo).toHaveBeenCalledWith({
      update: { name: "memos/one", content: "changed" },
      updateMask: ["content", "update_time"],
    });
  });

  it("keeps its hands off a memo that does not exist yet", async () => {
    renderProbe("", null);

    fireEvent.click(screen.getByRole("button", { name: "change" }));
    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY * 2);
    });
    await settle();

    expect(updateMemo).not.toHaveBeenCalled();
  });

  it("reports a failed write instead of claiming it saved", async () => {
    updateMemo.mockRejectedValueOnce(new Error("offline"));
    renderProbe("original");

    fireEvent.click(screen.getByRole("button", { name: "change" }));
    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY);
    });
    await settle();

    expect(screen.getByTestId("status")).toHaveTextContent("error");
  });

  it("keeps the text where a reload can find it until the server has it", async () => {
    updateMemo.mockRejectedValueOnce(new Error("offline"));
    renderProbe("original");

    fireEvent.click(screen.getByRole("button", { name: "change" }));
    expect(pendingEditService.load("memos/one")?.content).toBe("changed");

    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY);
    });
    await settle();
    // The write failed, so the text is still waiting to be recovered.
    expect(pendingEditService.load("memos/one")?.content).toBe("changed");

    fireEvent.click(screen.getByRole("button", { name: "change again" }));
    await act(async () => {
      vi.advanceTimersByTime(AUTO_SAVE_DELAY);
    });
    await settle();
    expect(pendingEditService.load("memos/one")).toBeUndefined();
  });

  it("puts back text a reload kept, and writes it", async () => {
    pendingEditService.save("memos/one", "typed before the reload");
    renderProbe("original");
    await settle();

    expect(screen.getByTestId("content")).toHaveTextContent("typed before the reload");
    expect(updateMemo).toHaveBeenCalledWith({
      update: { name: "memos/one", content: "typed before the reload" },
      updateMask: ["content", "update_time"],
    });
    expect(pendingEditService.load("memos/one")).toBeUndefined();
  });

  it("drops kept text when the memo was written after it", async () => {
    pendingEditService.save("memos/one", "typed before the reload");
    renderProbe("original", "memos/one", new Date(Date.now() + 5 * 60_000));
    await settle();

    expect(screen.getByTestId("content")).toHaveTextContent("original");
    expect(updateMemo).not.toHaveBeenCalled();
    expect(pendingEditService.load("memos/one")).toBeUndefined();
  });

  it("finishes the write when the page goes away", async () => {
    renderProbe("original");

    fireEvent.click(screen.getByRole("button", { name: "change" }));
    act(() => {
      window.dispatchEvent(new Event("pagehide"));
    });
    await settle();

    expect(flushMemoContent).toHaveBeenCalledWith("memos/one", "changed");
  });
});
