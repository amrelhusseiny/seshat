import { Button, Dialog } from "@usememos/ui";
import { Link } from "react-router-dom";
import { useMemorySource, useUpdateSourceControls } from "@/hooks/useMemoryQueries";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast, toast } from "@/lib/toast";
import { ROUTES } from "@/router/routes";
import { MemorySourceKind } from "@/types/proto/api/memory_service_pb";
import { useTranslate } from "@/utils/i18n";

interface Props {
  memoUid: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/**
 * Per-memo controls for the memory subsystem. The memo itself is never touched:
 * these flags live in memory.db and decide whether the projection may be used
 * for retrieval, extraction and dreaming.
 */
const MemoMemoryDialog = ({ memoUid, open, onOpenChange }: Props) => {
  const t = useTranslate();
  const inspection = useMemorySource(MemorySourceKind.MEMO, open ? memoUid : undefined);
  const updateControls = useUpdateSourceControls();

  const source = inspection.data?.source;
  const includeInMemory = source?.includeInMemory ?? true;
  const allowDreaming = source?.allowDreaming ?? true;

  const update = async (next: { includeInMemory?: boolean; allowDreaming?: boolean }) => {
    try {
      await updateControls.mutateAsync({ kind: MemorySourceKind.MEMO, uid: memoUid, ...next });
      toast.add({ title: t("memory.memo-settings-saved"), type: "success" });
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.memo-settings-failed")));
    }
  };

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Popup closeLabel={t("common.close")}>
        <Dialog.Title>{t("memory.memo-settings")}</Dialog.Title>
        {inspection.isLoading ? (
          <p className="mu-body text-mu-text-secondary">{t("memory.loading")}</p>
        ) : inspection.isError || !source ? (
          <div className="flex flex-col gap-2">
            <p className="mu-body text-mu-text-secondary">{t("memory.memo-not-projected")}</p>
            <Link to={ROUTES.MEMORY} className="mu-caption text-mu-text underline">
              {t("memory.open-memory")}
            </Link>
          </div>
        ) : (
          <div className="flex flex-col gap-3">
            <p className="mu-body text-mu-text-secondary">{t("memory.memo-settings-description")}</p>
            <label className="flex items-start gap-2 mu-body text-mu-text">
              <input
                type="checkbox"
                className="mt-1"
                checked={includeInMemory}
                disabled={updateControls.isPending}
                onChange={(event) => void update({ includeInMemory: event.target.checked })}
              />
              <span className="flex flex-col gap-0.5">
                <span>{t("memory.include-in-memory")}</span>
                <span className="mu-caption text-mu-text-secondary">{t("memory.include-in-memory-description")}</span>
              </span>
            </label>
            <label className="flex items-start gap-2 mu-body text-mu-text">
              <input
                type="checkbox"
                className="mt-1"
                checked={allowDreaming}
                disabled={updateControls.isPending || !includeInMemory}
                onChange={(event) => void update({ allowDreaming: event.target.checked })}
              />
              <span className="flex flex-col gap-0.5">
                <span>{t("memory.allow-dreaming")}</span>
                <span className="mu-caption text-mu-text-secondary">{t("memory.allow-dreaming-description")}</span>
              </span>
            </label>
            <Link to={`${ROUTES.MEMORY}?view=sources`} className="mu-caption text-mu-text underline">
              {t("memory.inspect-source")}
            </Link>
          </div>
        )}
        <Dialog.Footer>
          <Button variant="neutral" onClick={() => onOpenChange(false)}>
            {t("common.close")}
          </Button>
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
};

export default MemoMemoryDialog;
