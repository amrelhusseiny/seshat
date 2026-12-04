import { useState } from "react";
import { getErrorMessage } from "@/lib/error";
import { exportMemos, MemoExportError, type MemoExportOptions } from "@/lib/memo-export";
import { showErrorToast, toast } from "@/lib/toast";
import { useTranslate } from "@/utils/i18n";

// useExportMemos starts a memo export download for a username and reports the
// outcome with a toast. A user may export their own account; an administrator
// may also export a member's archive.
export const useExportMemos = () => {
  const t = useTranslate();
  const [exporting, setExporting] = useState(false);

  const run = async (username: string, options?: MemoExportOptions) => {
    setExporting(true);
    try {
      await exportMemos(username, options);
      toast.add({ title: t("setting.memo-export.export-success"), type: "success" });
    } catch (error) {
      if (error instanceof MemoExportError && error.status === 429) {
        showErrorToast(t("setting.memo-export.export-busy"));
      } else if (error instanceof MemoExportError && error.status === 400) {
        showErrorToast(error.message);
      } else {
        showErrorToast(getErrorMessage(error, t("setting.memo-export.export-failed")));
      }
    } finally {
      setExporting(false);
    }
  };

  return { exportMemos: run, exporting };
};
