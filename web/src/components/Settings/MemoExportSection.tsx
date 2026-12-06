import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { Button, Checkbox, Field, Fieldset, Input, Radio, RadioGroup } from "@usememos/ui";
import dayjs from "dayjs";
import { DownloadIcon, UploadIcon } from "lucide-react";
import { useRef, useState } from "react";
import useCurrentUser from "@/hooks/useCurrentUser";
import { getErrorMessage } from "@/lib/error";
import { importStagedMemos, type StagedMemoImport, stageMemoImport } from "@/lib/memo-export";
import { showErrorToast, toast } from "@/lib/toast";
import { MemoryRestoreMode } from "@/types/proto/api/memory_service_pb";
import type { ImportMemosIssue, ImportMemosReport } from "@/types/proto/api/user_service_pb";
import { ImportMemosRequest_ConflictPolicy } from "@/types/proto/api/user_service_pb";
import { useTranslate } from "@/utils/i18n";
import SettingGroup from "./SettingGroup";
import { SettingList, SettingListItem, StatRow } from "./SettingList";
import SettingSection from "./SettingSection";
import { useExportMemos } from "./useExportMemos";

const POLICIES = [
  {
    value: ImportMemosRequest_ConflictPolicy.SKIP,
    label: "setting.memo-export.policy-skip",
    description: "setting.memo-export.policy-skip-description",
  },
  {
    value: ImportMemosRequest_ConflictPolicy.REPLACE,
    label: "setting.memo-export.policy-replace",
    description: "setting.memo-export.policy-replace-description",
  },
  {
    value: ImportMemosRequest_ConflictPolicy.DUPLICATE,
    label: "setting.memo-export.policy-duplicate",
    description: "setting.memo-export.policy-duplicate-description",
  },
] as const;

const MEMORY_MODES = [
  {
    value: MemoryRestoreMode.IMPORTANT,
    label: "setting.memo-export.memory-restore-important",
    description: "setting.memo-export.memory-restore-important-description",
  },
  {
    value: MemoryRestoreMode.FULL,
    label: "setting.memo-export.memory-restore-full",
    description: "setting.memo-export.memory-restore-full-description",
  },
  {
    value: MemoryRestoreMode.NONE,
    label: "setting.memo-export.memory-restore-none",
    description: "setting.memo-export.memory-restore-none-description",
  },
] as const;

// The import walks through three stages: pick a file, review what the server
// says the archive would do, then read the report. The conflict policy is only
// asked for in the review stage, and only when some memos already exist.
type ImportStage =
  | { kind: "idle" }
  | { kind: "review"; file: File; staged: StagedMemoImport; policy: ImportMemosRequest_ConflictPolicy; memoryMode: MemoryRestoreMode }
  | { kind: "done"; report: ImportMemosReport };

const IssueList = ({ issues, tone }: { issues: ImportMemosIssue[]; tone: "warning" | "failure" }) => {
  if (issues.length === 0) return null;
  return (
    <ul className={`flex flex-col gap-1 mu-caption ${tone === "failure" ? "text-mu-danger" : "text-mu-text-secondary"}`}>
      {issues.map((issue, index) => (
        <li key={`${tone}-${index}`}>{issue.memoUid ? `${issue.memoUid}: ${issue.message}` : issue.message}</li>
      ))}
    </ul>
  );
};

const MemoExportSection = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const fileInputRef = useRef<HTMLInputElement>(null);
  const { exportMemos, exporting } = useExportMemos();
  const [busy, setBusy] = useState(false);
  const [stage, setStage] = useState<ImportStage>({ kind: "idle" });
  const [exportFilter, setExportFilter] = useState("");
  const [includeAttachments, setIncludeAttachments] = useState(true);

  const handleFileChosen = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file || !user) return;
    setBusy(true);
    try {
      const staged = await stageMemoImport(user.name, file);
      setStage({ kind: "review", file, staged, policy: ImportMemosRequest_ConflictPolicy.SKIP, memoryMode: MemoryRestoreMode.IMPORTANT });
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("setting.memo-export.import-failed")));
    } finally {
      setBusy(false);
    }
  };

  const handleImport = async () => {
    if (stage.kind !== "review" || !user) return;
    setBusy(true);
    try {
      const report = await importStagedMemos(user.name, stage.staged, stage.policy, stage.memoryMode);
      setStage({ kind: "done", report });
      toast.add({ title: t("setting.memo-export.import-success", { created: report.created, updated: report.updated }), type: "success" });
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("setting.memo-export.import-failed")));
      if (ConnectError.from(error).code === Code.NotFound) {
        // The staged upload expired; start over from the file picker.
        setStage({ kind: "idle" });
      }
    } finally {
      setBusy(false);
    }
  };

  if (!user) return null;

  return (
    <SettingSection title={t("setting.memo-export.label")} description={t("setting.memo-export.description")}>
      <SettingGroup title={t("setting.memo-export.export-title")} description={t("setting.memo-export.export-description")}>
        <SettingList>
          <SettingListItem label={t("setting.memo-export.export-label")} description={t("setting.memo-export.export-detail")}>
            <Button
              variant="neutral"
              disabled={exporting}
              onClick={() =>
                exportMemos(user.username, {
                  filter: exportFilter.trim() || undefined,
                  attachments: includeAttachments,
                })
              }
              icon={<DownloadIcon />}
            >
              {exporting ? t("setting.memo-export.exporting") : t("setting.memo-export.export-action")}
            </Button>
          </SettingListItem>
          <SettingListItem label={t("setting.memo-export.export-filter-label")} description={t("setting.memo-export.export-filter-detail")}>
            <Input
              className="w-full max-w-full sm:w-96 font-mono"
              value={exportFilter}
              placeholder={t("setting.memo-export.export-filter-placeholder")}
              onChange={(event) => setExportFilter(event.target.value)}
            />
          </SettingListItem>
          <SettingListItem
            label={t("setting.memo-export.export-attachments-label")}
            description={t("setting.memo-export.export-attachments-detail")}
          >
            <Checkbox checked={includeAttachments} onCheckedChange={(checked) => setIncludeAttachments(checked === true)} />
          </SettingListItem>
        </SettingList>
      </SettingGroup>

      <SettingGroup showSeparator title={t("setting.memo-export.import-title")} description={t("setting.memo-export.import-description")}>
        <input
          ref={fileInputRef}
          type="file"
          accept=".zip,application/zip,application/vnd.usememos.export+zip,application/vnd.usememos.archive+zip"
          className="hidden"
          onChange={handleFileChosen}
        />

        {stage.kind === "idle" && (
          <SettingList>
            <SettingListItem label={t("setting.memo-export.import-label")} description={t("setting.memo-export.import-detail")}>
              <Button variant="neutral" disabled={busy} onClick={() => fileInputRef.current?.click()} icon={<UploadIcon />}>
                {busy ? t("setting.memo-export.reading") : t("setting.memo-export.import-action")}
              </Button>
            </SettingListItem>
          </SettingList>
        )}

        {stage.kind === "review" && (
          <div className="flex flex-col gap-3">
            <SettingList>
              <StatRow label={t("setting.memo-export.review-file")} value={stage.file.name} />
              <StatRow
                label={t("setting.memo-export.review-exported")}
                value={`${stage.staged.plan.exporter} · ${
                  stage.staged.plan.exportTime ? dayjs(timestampDate(stage.staged.plan.exportTime)).format("YYYY-MM-DD HH:mm") : ""
                }`}
              />
              <StatRow label={t("setting.memo-export.review-memos")} value={String(stage.staged.plan.memoCount)} />
              {stage.staged.plan.taskCount > 0 && (
                <StatRow label={t("setting.memo-export.review-tasks")} value={String(stage.staged.plan.taskCount)} />
              )}
              {stage.staged.plan.calendarEventCount > 0 && (
                <StatRow label={t("setting.memo-export.review-calendar-events")} value={String(stage.staged.plan.calendarEventCount)} />
              )}
              <StatRow label={t("setting.memo-export.review-attachments")} value={String(stage.staged.plan.attachmentCount)} />
              <StatRow label={t("setting.memo-export.review-new")} value={String(stage.staged.plan.new + stage.staged.plan.renamed)} />
              <StatRow label={t("setting.memo-export.review-existing")} value={String(stage.staged.plan.existing)} />
              {stage.staged.plan.hasMemory && stage.staged.plan.memory && (
                <>
                  <StatRow label={t("setting.memo-export.memory-in-archive")} value={String(stage.staged.plan.memory.memories)} />
                  <StatRow label={t("setting.memo-export.memory-provenance")} value={String(stage.staged.plan.memory.provenance)} />
                  <StatRow label={t("setting.memo-export.memory-observations")} value={String(stage.staged.plan.memory.observations)} />
                  <StatRow label={t("setting.memo-export.memory-proposals")} value={String(stage.staged.plan.memory.proposals)} />
                  <StatRow
                    label={t("setting.memo-export.memory-vectors")}
                    value={stage.staged.plan.memory.hasVectors ? t("memory.yes") : t("memory.no")}
                  />
                </>
              )}
            </SettingList>

            {stage.staged.plan.hasMemory && (
              <Field.Root>
                <Fieldset.Root
                  render={
                    <RadioGroup
                      value={String(stage.memoryMode)}
                      onValueChange={(value) => setStage({ ...stage, memoryMode: Number(value) as MemoryRestoreMode })}
                    />
                  }
                >
                  <Fieldset.Legend>{t("setting.memo-export.memory-restore")}</Fieldset.Legend>
                  {MEMORY_MODES.map((option) => (
                    <Field.Item key={option.value}>
                      <Field.Label className="items-start">
                        <Radio value={String(option.value)} className="mt-0.5" />
                        <span className="flex flex-col gap-1 leading-5">
                          <span className="mu-body text-mu-text">{t(option.label)}</span>
                          <span className="mu-caption text-mu-text-secondary">{t(option.description)}</span>
                        </span>
                      </Field.Label>
                    </Field.Item>
                  ))}
                </Fieldset.Root>
              </Field.Root>
            )}

            {stage.staged.plan.existing > 0 && (
              <Field.Root>
                <Fieldset.Root
                  render={
                    <RadioGroup
                      value={String(stage.policy)}
                      onValueChange={(value) => setStage({ ...stage, policy: Number(value) as ImportMemosRequest_ConflictPolicy })}
                    />
                  }
                >
                  <Fieldset.Legend>{t("setting.memo-export.policy-question", { count: stage.staged.plan.existing })}</Fieldset.Legend>
                  {POLICIES.map((option) => (
                    <Field.Item key={option.value}>
                      <Field.Label className="items-start">
                        <Radio value={String(option.value)} className="mt-0.5" />
                        <span className="flex flex-col gap-1 leading-5">
                          <span className="mu-body text-mu-text">{t(option.label)}</span>
                          <span className="mu-caption text-mu-text-secondary">{t(option.description)}</span>
                        </span>
                      </Field.Label>
                    </Field.Item>
                  ))}
                </Fieldset.Root>
              </Field.Root>
            )}

            <IssueList issues={stage.staged.plan.warnings} tone="warning" />

            <div className="flex items-center justify-end gap-2">
              <Button variant="ghost" disabled={busy} onClick={() => setStage({ kind: "idle" })}>
                {t("common.cancel")}
              </Button>
              <Button variant="primary" disabled={busy} onClick={handleImport}>
                {busy
                  ? t("setting.memo-export.importing")
                  : t("setting.memo-export.import-confirm", { count: stage.staged.plan.memoCount })}
              </Button>
            </div>
          </div>
        )}

        {stage.kind === "done" && (
          <div className="flex flex-col gap-3">
            <SettingList>
              <StatRow label={t("setting.memo-export.report-created")} value={String(stage.report.created)} />
              <StatRow label={t("setting.memo-export.report-updated")} value={String(stage.report.updated)} />
              <StatRow label={t("setting.memo-export.report-skipped")} value={String(stage.report.skipped)} />
              <StatRow label={t("setting.memo-export.report-failed")} value={String(stage.report.failed)} />
              {stage.report.tasksCreated + stage.report.tasksUpdated + stage.report.tasksSkipped + stage.report.tasksFailed > 0 && (
                <>
                  <StatRow
                    label={t("setting.memo-export.report-tasks-created")}
                    value={`${stage.report.tasksCreated} · ${t("setting.memo-export.report-tasks-updated")} ${stage.report.tasksUpdated}`}
                  />
                  <StatRow
                    label={t("setting.memo-export.report-tasks-skipped")}
                    value={`${stage.report.tasksSkipped} · ${t("setting.memo-export.report-tasks-failed")} ${stage.report.tasksFailed}`}
                  />
                </>
              )}
              {stage.report.calendarEventsCreated +
                stage.report.calendarEventsUpdated +
                stage.report.calendarEventsSkipped +
                stage.report.calendarEventsFailed >
                0 && (
                <>
                  <StatRow
                    label={t("setting.memo-export.report-calendar-events-created")}
                    value={`${stage.report.calendarEventsCreated} · ${t("setting.memo-export.report-calendar-events-updated")} ${stage.report.calendarEventsUpdated}`}
                  />
                  <StatRow
                    label={t("setting.memo-export.report-calendar-events-skipped")}
                    value={`${stage.report.calendarEventsSkipped} · ${t("setting.memo-export.report-calendar-events-failed")} ${stage.report.calendarEventsFailed}`}
                  />
                </>
              )}
              {stage.report.memoryReport && (
                <StatRow
                  label={t("setting.memo-export.memory-report")}
                  value={t("setting.memo-export.memory-report-detail", {
                    memories: stage.report.memoryReport.memories,
                    observations: stage.report.memoryReport.observations,
                    proposals: stage.report.memoryReport.proposals,
                  })}
                />
              )}
            </SettingList>
            <IssueList issues={stage.report.failures} tone="failure" />
            <IssueList issues={stage.report.warnings} tone="warning" />
            <div className="flex items-center justify-end">
              <Button variant="neutral" onClick={() => setStage({ kind: "idle" })}>
                {t("setting.memo-export.import-another")}
              </Button>
            </div>
          </div>
        )}
      </SettingGroup>
    </SettingSection>
  );
};

export default MemoExportSection;
