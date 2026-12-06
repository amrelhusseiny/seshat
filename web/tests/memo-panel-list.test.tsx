import { create } from "@bufbuild/protobuf";
import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { MemoPanelList } from "@/components/MemoPanel/MemoPanelList";
import type { MemoViewProps } from "@/components/MemoView/types";
import { MemoSchema } from "@/types/proto/api/memo_service_pb";

const mocks = vi.hoisted(() => ({
  cards: [] as MemoViewProps[],
  userNames: [] as string[],
}));
vi.mock("@/components/MemoView", () => ({
  default: (props: MemoViewProps) => {
    mocks.cards.push(props);
    return <p>{props.memo.name}</p>;
  },
}));
vi.mock("@/contexts/MentionResolutionContext", () => ({
  MentionResolutionProvider: ({ userNames, children }: { userNames: string[]; children: ReactNode }) => {
    mocks.userNames = userNames;
    return children;
  },
}));
vi.mock("@/components/MemoEditor", () => ({ MemoEditor: () => <div data-testid="editor" /> }));
vi.mock("@/contexts/NewMemoContext", () => ({ NewMemoProvider: ({ children }: { children: ReactNode }) => children }));
vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ isUserSettingsInitialized: true }) }));
vi.mock("@/hooks/useDevicePreferences", () => ({ useDevicePreferences: () => ({ compactMode: false }) }));
vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key }));

const memos = [
  create(MemoSchema, { name: "memos/a", creator: "users/alice", pinned: true }),
  create(MemoSchema, { name: "memos/b", creator: "users/bob" }),
];

beforeEach(() => {
  mocks.cards = [];
  mocks.userNames = [];
});

describe("memo panel list", () => {
  it("resolves every author in the selection in one batch", () => {
    render(<MemoPanelList memos={memos} selectionKey="2026-09-24" />);
    expect(mocks.userNames).toEqual(["users/alice", "users/bob"]);
    expect(mocks.cards.map((card) => card.showCreator)).toEqual([undefined, undefined]);
  });

  it("shows the owner's pins in the selection", () => {
    render(<MemoPanelList memos={memos} selectionKey="2026-09-24" />);
    expect(mocks.cards.map((card) => card.showPinned)).toEqual([true, true]);
  });

  it("says the selection is empty instead of showing a blank panel", () => {
    render(<MemoPanelList memos={[]} selectionKey="2026-09-13" emptyText="No memos on this day" />);
    expect(screen.getByText("No memos on this day")).toBeInTheDocument();
  });
});
