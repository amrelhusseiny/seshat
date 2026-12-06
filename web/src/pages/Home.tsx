import { useMemo } from "react";
import { MemoEditor } from "@/components/MemoEditor";
import { deriveDefaultCreateTimeFromFilters } from "@/components/MemoEditor/edit/utils/deriveDefaultCreateTime";
import MemoView from "@/components/MemoView";
import PagedMemoList, { EmptyLine, getMemoKey } from "@/components/PagedMemoList";
import { useWelcomeGuide, WelcomeGuideDialog } from "@/components/WelcomeGuide";
import { useAuth } from "@/contexts/AuthContext";
import { useGlobalMemoEditor } from "@/contexts/GlobalMemoEditorContext";
import { useMemoFilterContext } from "@/contexts/MemoFilterContext";
import { NewMemoProvider } from "@/contexts/NewMemoContext";
import { useMemoFilters, useMemoSorting } from "@/hooks";
import useCurrentUser from "@/hooks/useCurrentUser";
import { State } from "@/types/proto/api/common_pb";
import { Memo } from "@/types/proto/api/memo_service_pb";
import { useTranslate } from "@/utils/i18n";

const Home = () => {
  const user = useCurrentUser();
  const t = useTranslate();
  const { isUserSettingsInitialized } = useAuth();
  const { claimHomeAutoFocus } = useGlobalMemoEditor();
  const { filters } = useMemoFilterContext();
  const defaultCreateTime = useMemo(() => deriveDefaultCreateTimeFromFilters(filters), [filters]);

  const memoFilter = useMemoFilters({
    includeMemoViews: true,
    includePinned: true,
  });
  // There is one author and one timeline, so Home is always the owner's home.
  const welcomeGuide = useWelcomeGuide(Boolean(user));

  const { listSort, orderBy } = useMemoSorting({
    pinnedFirst: true,
    state: State.NORMAL,
  });

  return (
    <div className="w-full min-h-full bg-mu-canvas text-mu-text">
      <WelcomeGuideDialog open={welcomeGuide.open} onOpenChange={welcomeGuide.onOpenChange} />
      <NewMemoProvider>
        <PagedMemoList
          renderer={(memo: Memo, { compact }) => <MemoView key={getMemoKey(memo)} memo={memo} showPinned compact={compact} />}
          listSort={listSort}
          orderBy={orderBy}
          filter={memoFilter}
          emptyState={
            <EmptyLine
              message={t("memo.no-memos-yet")}
              action={user ? t("welcome.reopen") : undefined}
              onAction={user ? welcomeGuide.show : undefined}
            />
          }
          renderLeading={({ useGrid }) => {
            if (!isUserSettingsInitialized || !user) return null;

            return (
              <MemoEditor
                draft={{ scope: "home", createTime: defaultCreateTime }}
                autoFocus={claimHomeAutoFocus}
                className={useGrid ? undefined : "mb-2"}
                placeholder={t("editor.any-thoughts")}
              />
            );
          }}
        />
      </NewMemoProvider>
    </div>
  );
};

export default Home;
