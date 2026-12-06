import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import MemoHeader from "@/components/MemoView/components/MemoHeader";

const state = vi.hoisted(() => ({
  creator: undefined as { username: string; displayName: string; avatarUrl: string } | undefined,
  currentUser: undefined as { name: string } | undefined,
  isEditing: false,
  readonly: false,
  openEditor: vi.fn(),
}));

vi.mock("@/components/RelativeTime", () => ({
  default: () => <>time</>,
}));

// The menu owns its trigger's look now (see memo-action-menu.test.tsx); the header only places it.
vi.mock("@/components/MemoActionMenu", () => ({
  default: () => (
    <button type="button" aria-label="memo-actions">
      Memo actions
    </button>
  ),
}));

vi.mock("@/components/UserAvatar", () => ({
  default: () => <span>avatar</span>,
}));

vi.mock("@/contexts/NewMemoContext", () => ({
  useNewMemo: () => ({ newMemoName: undefined }),
}));

vi.mock("@/i18n", () => ({
  default: { language: "en" },
}));

vi.mock("@/components/MemoView/MemoViewContext", () => ({
  useMemoViewContext: () => ({
    memo: { name: "memos/123", visibility: 1, pinned: false, space: "spaces/product" },
    creator: state.creator,
    currentUser: state.currentUser,
    parentPage: "/?filter=tagSearch%3Awork",
    isArchived: false,
    readonly: state.readonly,
    isEditing: state.isEditing,
    editorFocusMode: false,
    openEditor: state.openEditor,
  }),
  useMemoViewDerived: () => ({
    createTime: new Date("2026-08-26T00:00:00Z"),
    updateTime: undefined,
    displayTime: new Date("2026-08-26T00:00:00Z"),
    isDisplayingUpdatedTime: false,
    relativeTimeFormat: "auto",
  }),
}));

vi.mock("@/utils/i18n", () => ({
  useTranslate: () => (key: string) => key,
}));

const LocationProbe = () => {
  const location = useLocation();
  return (
    <output data-testid="location">
      {location.pathname}|{JSON.stringify(location.state)}
    </output>
  );
};

describe("MemoHeader navigation", () => {
  beforeEach(() => {
    state.creator = undefined;
    state.currentUser = undefined;
    state.isEditing = false;
    state.readonly = false;
    state.openEditor.mockReset();
  });

  it("steps aside while the card edits in place", () => {
    state.currentUser = { name: "users/alice" };
    state.creator = { username: "alice", displayName: "Alice", avatarUrl: "" };
    state.isEditing = true;

    const { container } = render(
      <MemoryRouter>
        <MemoHeader />
      </MemoryRouter>,
    );

    // The session's timestamp row is the header now; reacting and the menu wait.
    expect(container).toBeEmptyDOMElement();
  });

  it("puts Edit and Focus Mode on the card for a memo its viewer can manage", () => {
    state.currentUser = { name: "users/alice" };
    render(
      <MemoryRouter>
        <MemoHeader />
      </MemoryRouter>,
    );

    const edit = screen.getByRole("button", { name: "common.edit" });
    const focus = screen.getByRole("button", { name: "editor.focus-mode" });
    const actionRail = screen.getByRole("button", { name: "memo-actions" }).closest('[data-slot="memo-header-actions"]');

    expect(actionRail).toContainElement(edit);
    expect(actionRail).toContainElement(focus);
    expect(edit).toHaveClass("mu-button", "mu-button-ghost", "mu-button-icon", "mu-s-sm");

    fireEvent.click(edit);
    expect(state.openEditor).toHaveBeenLastCalledWith();
    // The same session, opened already expanded over the page.
    fireEvent.click(focus);
    expect(state.openEditor).toHaveBeenLastCalledWith({ focusMode: true });
  });

  it("keeps those actions off a memo the viewer cannot manage", () => {
    state.currentUser = { name: "users/alice" };
    state.readonly = true;
    render(
      <MemoryRouter>
        <MemoHeader />
      </MemoryRouter>,
    );

    expect(screen.queryByRole("button", { name: "common.edit" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "editor.focus-mode" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "memo-actions" })).toBeInTheDocument();
  });

  it("keeps the memo actions in one compact rail", () => {
    render(
      <MemoryRouter>
        <MemoHeader />
      </MemoryRouter>,
    );

    const actions = screen.getByRole("button", { name: "memo-actions" });
    const actionRail = actions.closest('[data-slot="memo-header-actions"]');

    expect(actionRail).toHaveClass("items-center", "gap-1");
    expect(actionRail).toContainElement(actions);
  });

  it("links the timestamp to the memo and preserves origin", () => {
    render(
      <MemoryRouter initialEntries={["/?filter=tagSearch%3Awork"]}>
        <MemoHeader />
        <LocationProbe />
      </MemoryRouter>,
    );

    const timestamp = screen.getByRole("link", { name: "time" });
    expect(timestamp).toHaveAttribute("href", "/memos/123");
    timestamp.focus();
    expect(timestamp).toHaveFocus();

    fireEvent.click(timestamp);
    expect(screen.getByTestId("location")).toHaveTextContent('/memos/123|{"from":"/?filter=tagSearch%3Awork"}');
  });

  it("shows the time as plain text on the memo's own page", () => {
    render(
      <MemoryRouter initialEntries={["/memos/123"]}>
        <MemoHeader />
      </MemoryRouter>,
    );

    expect(screen.queryByRole("link", { name: "time" })).not.toBeInTheDocument();
    expect(screen.getByText("time").closest("a, button")).toBeNull();
  });
});
