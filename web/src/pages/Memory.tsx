import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Badge, Button, Input } from "@usememos/ui";
import {
  ActivityIcon,
  AlertTriangleIcon,
  BookMarkedIcon,
  BrainIcon,
  DatabaseIcon,
  DownloadIcon,
  FileTextIcon,
  HistoryIcon,
  LanguagesIcon,
  LayoutDashboardIcon,
  type LucideIcon,
  MoonIcon,
  RefreshCwIcon,
  SearchIcon,
  SettingsIcon,
  ShieldCheckIcon,
  SparklesIcon,
  UploadIcon,
} from "lucide-react";
import { type ChangeEvent, type ReactNode, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import useCurrentUser from "@/hooks/useCurrentUser";
import {
  exportMemory,
  type MemoryFilters,
  useCreateMemory,
  useDeleteMemory,
  useDreamConfig,
  useDreamProposals,
  useDreams,
  useImportMemory,
  useMemories,
  useMemoryAudit,
  useMemoryConflicts,
  useMemoryDetail,
  useMemoryJobs,
  useMemoryMentalModels,
  useMemoryObservations,
  useMemoryOverview,
  useMemoryProviderConfigs,
  useMemorySource,
  useMemorySources,
  useMemorySpaces,
  useMemoryTimeline,
  useResolveConflict,
  useRetryMemoryJob,
  useReviewMemory,
  useReviewProposal,
  useRunDream,
  useTestMemoryProvider,
  useUpdateDreamConfig,
  useUpdateProviderConfig,
  useUpdateSourceControls,
} from "@/hooks/useMemoryQueries";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast, toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { ROUTES } from "@/router/routes";
import {
  type DreamConfig,
  type DreamProposal,
  DreamProposalKind,
  DreamProposalState,
  MemoryKind,
  type MemoryProviderConfig,
  type MemoryProviderTestResult,
  MemoryRestoreMode,
  MemoryReviewState,
  type MemorySource,
  MemorySourceKind,
  MemoryStatus,
} from "@/types/proto/api/memory_service_pb";
import { User_Role } from "@/types/proto/api/user_service_pb";
import type { Translations } from "@/utils/i18n";
import { useTranslate } from "@/utils/i18n";

type TabKey =
  | "overview"
  | "search"
  | "memories"
  | "timeline"
  | "sources"
  | "dreams"
  | "conflicts"
  | "cognition"
  | "processing"
  | "audit"
  | "settings"
  | "portability";

const TABS: { key: TabKey; labelKey: Translations; icon: LucideIcon }[] = [
  { key: "overview", labelKey: "memory.tab-overview", icon: LayoutDashboardIcon },
  { key: "search", labelKey: "memory.tab-search", icon: SearchIcon },
  { key: "memories", labelKey: "memory.tab-memories", icon: BookMarkedIcon },
  { key: "timeline", labelKey: "memory.tab-timeline", icon: HistoryIcon },
  { key: "sources", labelKey: "memory.tab-sources", icon: FileTextIcon },
  { key: "dreams", labelKey: "memory.tab-dreams", icon: MoonIcon },
  { key: "conflicts", labelKey: "memory.tab-conflicts", icon: AlertTriangleIcon },
  { key: "cognition", labelKey: "memory.tab-cognition", icon: BrainIcon },
  { key: "processing", labelKey: "memory.tab-processing", icon: ActivityIcon },
  { key: "audit", labelKey: "memory.tab-audit", icon: ShieldCheckIcon },
  { key: "settings", labelKey: "memory.tab-settings", icon: SettingsIcon },
  { key: "portability", labelKey: "memory.tab-portability", icon: DownloadIcon },
];

const STATUS_LABEL: Record<number, Translations> = {
  [MemoryStatus.PROPOSED]: "memory.status-proposed",
  [MemoryStatus.ACTIVE]: "memory.status-active",
  [MemoryStatus.STALE]: "memory.status-stale",
  [MemoryStatus.OBSOLETE]: "memory.status-obsolete",
  [MemoryStatus.REMOVED]: "memory.status-removed",
  [MemoryStatus.REJECTED]: "memory.status-rejected",
};

const KIND_LABEL: Record<number, Translations> = {
  [MemoryKind.FACT]: "memory.kind-fact",
  [MemoryKind.PREFERENCE]: "memory.kind-preference",
  [MemoryKind.EVENT]: "memory.kind-event",
  [MemoryKind.RELATIONSHIP]: "memory.kind-relationship",
  [MemoryKind.PROFILE]: "memory.kind-profile",
  [MemoryKind.NOTE]: "memory.kind-note",
};

const SOURCE_KIND_LABEL: Record<number, Translations> = {
  [MemorySourceKind.MEMO]: "memory.source-memo",
  [MemorySourceKind.TASK]: "memory.source-task",
  [MemorySourceKind.CALENDAR]: "memory.source-calendar",
  [MemorySourceKind.EXTERNAL]: "memory.source-external",
};

const notifySuccess = (title: string) => toast.add({ title, type: "success" });

const formatTime = (value?: Parameters<typeof timestampDate>[0]): string => {
  if (!value) return "";
  return timestampDate(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
};

const Panel = ({ title, children, actions }: { title: string; children: ReactNode; actions?: ReactNode }) => (
  <section className="flex flex-col gap-3 border-t border-mu-line pt-5 first:border-0 first:pt-0">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="mu-subheading text-mu-text">{title}</h2>
      {actions}
    </div>
    {children}
  </section>
);

const Empty = ({ text }: { text: string }) => <p className="mu-body text-mu-text-secondary">{text}</p>;

const Stat = ({ label, value, tone }: { label: string; value: number; tone?: "warning" | "danger" }) => (
  <div className="rounded-mu-md border border-mu-line bg-mu-surface p-3">
    <div className="mu-caption text-mu-text-secondary">{label}</div>
    <div
      className={cn(
        "mt-1 mu-heading tracking-normal",
        tone === "danger" ? "text-mu-danger" : tone === "warning" ? "text-mu-warning" : "text-mu-text",
      )}
    >
      {value}
    </div>
  </div>
);

const sourceHref = (kind: MemorySourceKind, uid: string): string => {
  if (kind === MemorySourceKind.MEMO) return `/memos/${uid}`;
  if (kind === MemorySourceKind.TASK) return ROUTES.TASKS;
  if (kind === MemorySourceKind.CALENDAR) return ROUTES.CALENDAR;
  return "";
};

const OverviewSection = ({ space }: { space: string }) => {
  const t = useTranslate();
  const overview = useMemoryOverview();
  const dreams = useDreams();
  const proposals = useDreamProposals();
  const runDream = useRunDream();
  const stats = overview.data;

  const pendingProposals = (proposals.data?.dreamProposals ?? []).filter((entry) => entry.state === DreamProposalState.PROPOSED);

  return (
    <div className="flex flex-col gap-6">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label={t("memory.stat-sources")} value={stats?.sourceCount ?? 0} />
        <Stat label={t("memory.stat-memories")} value={stats?.memoryCount ?? 0} />
        <Stat
          label={t("memory.stat-proposed")}
          value={stats?.proposedMemoryCount ?? 0}
          tone={(stats?.proposedMemoryCount ?? 0) > 0 ? "warning" : undefined}
        />
        <Stat label={t("memory.stat-embeddings")} value={stats?.embeddingCount ?? 0} />
        <Stat label={t("memory.stat-pending-jobs")} value={stats?.pendingJobCount ?? 0} />
        <Stat
          label={t("memory.stat-failed-jobs")}
          value={stats?.failedJobCount ?? 0}
          tone={(stats?.failedJobCount ?? 0) > 0 ? "danger" : undefined}
        />
        <Stat label={t("memory.stat-excluded")} value={stats?.excludedCount ?? 0} />
        <Stat label={t("memory.stat-spaces")} value={stats?.spaceCount ?? 0} />
      </div>

      <Panel
        title={t("memory.dreams-title")}
        actions={
          <Button
            variant="neutral"
            icon={<SparklesIcon />}
            disabled={runDream.isPending}
            onClick={async () => {
              try {
                await runDream.mutateAsync({ space });
                notifySuccess(t("memory.dream-started"));
              } catch (error) {
                showErrorToast(getErrorMessage(error, t("memory.dream-failed")));
              }
            }}
          >
            {t("memory.run-dream")}
          </Button>
        }
      >
        <p className="mu-body text-mu-text-secondary">{t("memory.overview-dreams")}</p>
        <p className="mu-caption text-mu-text-secondary">
          {t("memory.pending-proposals", { count: pendingProposals.length })} ·{" "}
          {t("memory.dream-runs", { count: dreams.data?.dreams.length ?? 0 })}
        </p>
      </Panel>
    </div>
  );
};

const SearchSection = ({ space }: { space: string }) => {
  const t = useTranslate();
  const [query, setQuery] = useState("");
  const [submitted, setSubmitted] = useState("");
  const [results, setResults] = useState<Awaited<ReturnType<typeof import("@/connect").memoryServiceClient.searchMemory>> | null>(null);
  const [searching, setSearching] = useState(false);

  const search = async () => {
    if (!query.trim()) return;
    setSearching(true);
    try {
      const { memoryServiceClient } = await import("@/connect");
      const { SearchMemoryRequestSchema } = await import("@/types/proto/api/memory_service_pb");
      const { create } = await import("@bufbuild/protobuf");
      setResults(await memoryServiceClient.searchMemory(create(SearchMemoryRequestSchema, { query: query.trim(), space, pageSize: 20 })));
      setSubmitted(query.trim());
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.search-failed")));
    } finally {
      setSearching(false);
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <form
        className="flex gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          void search();
        }}
      >
        <Input value={query} placeholder={t("memory.search-placeholder")} onChange={(event) => setQuery(event.target.value)} />
        <Button type="submit" variant="primary" icon={<SearchIcon />} disabled={searching}>
          {t("common.search")}
        </Button>
      </form>

      {results && results.hits.length === 0 && <Empty text={t("memory.search-empty", { query: submitted })} />}
      {results && results.hits.length > 0 && (
        <ul className="flex flex-col divide-y divide-mu-line">
          {results.hits.map((hit) => (
            <li key={`${hit.sourceKind}-${hit.sourceUid}-${hit.snippet.slice(0, 24)}`} className="py-3">
              <div className="flex flex-wrap items-center gap-2">
                <Badge size="xs" tone="neutral">
                  {t(SOURCE_KIND_LABEL[hit.sourceKind] ?? "memory.source-external")}
                </Badge>
                {sourceHref(hit.sourceKind, hit.sourceUid) ? (
                  <Link to={sourceHref(hit.sourceKind, hit.sourceUid)} className="mu-body text-mu-text hover:underline">
                    {hit.sourceUid}
                  </Link>
                ) : (
                  <span className="mu-body text-mu-text">{hit.sourceUid}</span>
                )}
                <span className="mu-caption text-mu-text-secondary">{hit.space}</span>
                <span className="ml-auto mu-caption text-mu-text-secondary">{hit.score.toFixed(3)}</span>
              </div>
              <p className="mt-1 mu-body text-mu-text-secondary">{hit.snippet}</p>
              <p className="mt-1 mu-caption text-mu-text-secondary">{hit.matchedBy.join(" · ")}</p>
            </li>
          ))}
        </ul>
      )}
      {results && !results.embeddingUsed && results.embeddingErrorCode && (
        <p className="mu-caption text-mu-text-secondary">{t("memory.search-degraded", { reason: results.embeddingErrorCode })}</p>
      )}
    </div>
  );
};

const NewMemoryForm = ({ space }: { space: string }) => {
  const t = useTranslate();
  const createMemory = useCreateMemory();
  const [title, setTitle] = useState("");
  const [content, setContent] = useState("");
  const [kind, setKind] = useState<MemoryKind>(MemoryKind.NOTE);

  const submit = async () => {
    if (!title.trim() || !content.trim()) return;
    try {
      await createMemory.mutateAsync({
        memory: { space, kind, title: title.trim(), content: content.trim(), confidence: 1 },
        evidence: [],
      });
      setTitle("");
      setContent("");
      notifySuccess(t("memory.created"));
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.create-failed")));
    }
  };

  return (
    <div className="flex flex-col gap-2 rounded-mu-md border border-mu-line p-3">
      <div className="flex flex-wrap gap-2">
        <Input value={title} placeholder={t("common.title")} onChange={(event) => setTitle(event.target.value)} />
        <select
          className="mu-body rounded-mu-sm border border-mu-line bg-mu-surface px-2 py-1 text-mu-text"
          value={kind}
          onChange={(event) => setKind(Number(event.target.value) as MemoryKind)}
        >
          {[MemoryKind.FACT, MemoryKind.PREFERENCE, MemoryKind.EVENT, MemoryKind.RELATIONSHIP, MemoryKind.PROFILE, MemoryKind.NOTE].map(
            (value) => (
              <option key={value} value={value}>
                {t(KIND_LABEL[value])}
              </option>
            ),
          )}
        </select>
      </div>
      <textarea
        className="mu-body min-h-20 rounded-mu-sm border border-mu-line bg-mu-surface p-2 text-mu-text"
        placeholder={t("memory.content-placeholder")}
        value={content}
        onChange={(event) => setContent(event.target.value)}
      />
      <div className="flex justify-end">
        <Button variant="primary" size="sm" disabled={createMemory.isPending} onClick={submit}>
          {t("common.create")}
        </Button>
      </div>
    </div>
  );
};

const MemoriesSection = ({ space }: { space: string }) => {
  const t = useTranslate();
  const [status, setStatus] = useState<MemoryStatus | undefined>();
  const [query, setQuery] = useState("");
  const filters: MemoryFilters = { space, status, query: query.trim() || undefined };
  const memories = useMemories(filters);
  const review = useReviewMemory();
  const remove = useDeleteMemory();

  const act = async (action: () => Promise<unknown>, failure: string) => {
    try {
      await action();
    } catch (error) {
      showErrorToast(getErrorMessage(error, failure));
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Input value={query} placeholder={t("common.search")} onChange={(event) => setQuery(event.target.value)} />
        <select
          className="mu-body rounded-mu-sm border border-mu-line bg-mu-surface px-2 py-1 text-mu-text"
          value={status ?? 0}
          onChange={(event) => setStatus(Number(event.target.value) || undefined)}
        >
          <option value={0}>{t("memory.status-all")}</option>
          {[MemoryStatus.PROPOSED, MemoryStatus.ACTIVE, MemoryStatus.STALE, MemoryStatus.OBSOLETE, MemoryStatus.REJECTED].map((value) => (
            <option key={value} value={value}>
              {t(STATUS_LABEL[value])}
            </option>
          ))}
        </select>
      </div>

      <NewMemoryForm space={space} />

      {memories.data?.memories.length === 0 && <Empty text={t("memory.no-memories")} />}
      <ul className="flex flex-col divide-y divide-mu-line">
        {(memories.data?.memories ?? []).map((memory) => (
          <li key={memory.uid} className="flex flex-col gap-2 py-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge
                size="xs"
                tone={memory.status === MemoryStatus.PROPOSED ? "warning" : memory.status === MemoryStatus.STALE ? "danger" : "neutral"}
              >
                {t(STATUS_LABEL[memory.status] ?? "memory.status-active")}
              </Badge>
              <span className="mu-body font-medium text-mu-text">{memory.title}</span>
              <span className="mu-caption text-mu-text-secondary">{t(KIND_LABEL[memory.kind] ?? "memory.kind-note")}</span>
              <span className="mu-caption text-mu-text-secondary">{memory.space}</span>
              <span className="mu-caption text-mu-text-secondary">{memory.version}</span>
              {memory.reviewState === MemoryReviewState.UNREVIEWED && (
                <>
                  <Button
                    variant="primary"
                    size="sm"
                    onClick={() => act(() => review.mutateAsync({ uid: memory.uid, approve: true }), t("memory.review-failed"))}
                  >
                    {t("memory.approve")}
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => act(() => review.mutateAsync({ uid: memory.uid, approve: false }), t("memory.review-failed"))}
                  >
                    {t("memory.reject")}
                  </Button>
                </>
              )}
              <Button
                variant="ghost"
                size="sm"
                className="ml-auto"
                onClick={() => act(() => remove.mutateAsync({ uid: memory.uid }), t("memory.delete-failed"))}
              >
                {t("common.delete")}
              </Button>
            </div>
            <p className="mu-body text-mu-text-secondary">{memory.content}</p>
            <MemoryEvidenceLine uid={memory.uid} />
          </li>
        ))}
      </ul>
    </div>
  );
};

const MemoryEvidenceLine = ({ uid }: { uid: string }) => {
  const t = useTranslate();
  const [open, setOpen] = useState(false);
  const memory = useMemoryDetail(open ? uid : undefined);
  return (
    <div className="flex flex-col gap-1">
      <button
        type="button"
        className="mu-caption self-start text-mu-text-secondary hover:text-mu-text"
        onClick={() => setOpen((value) => !value)}
      >
        {t("memory.show-provenance")}
      </button>
      {open && memory.data && (
        <div className="rounded-mu-sm border border-mu-line p-2">
          <div className="mu-caption text-mu-text-secondary">{t("memory.versions")}</div>
          <ul className="mb-2 flex flex-col gap-1">
            {memory.data.versions.map((version) => (
              <li key={version.version} className="mu-caption text-mu-text-secondary">
                v{version.version} · {version.changeKind} · {version.actorKind} · {formatTime(version.createTime)}
              </li>
            ))}
          </ul>
          <div className="mu-caption text-mu-text-secondary">{t("memory.evidence")}</div>
          <ul className="flex flex-col gap-1">
            {memory.data.evidence.map((item, index) => (
              <li key={`${item.sourceUid}-${item.sourceVersion}-${index}`} className="mu-caption">
                {sourceHref(item.sourceKind, item.sourceUid) ? (
                  <Link to={sourceHref(item.sourceKind, item.sourceUid)} className="text-mu-text hover:underline">
                    {item.sourceUid}
                  </Link>
                ) : (
                  <span className="text-mu-text">{item.sourceUid}</span>
                )}{" "}
                <span className="text-mu-text-secondary">
                  {item.relation} · {item.sourceVersion || "current"} ·{" "}
                  {item.usable ? t("memory.evidence-usable") : t("memory.evidence-unusable")}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
};

const TimelineSection = ({ space }: { space: string }) => {
  const t = useTranslate();
  const timeline = useMemoryTimeline(space);
  if (timeline.data?.entries.length === 0) return <Empty text={t("memory.no-timeline")} />;
  return (
    <ul className="flex flex-col divide-y divide-mu-line">
      {(timeline.data?.entries ?? []).map((entry) => (
        <li key={`${entry.kind}-${entry.uid}`} className="flex flex-wrap items-baseline gap-2 py-2">
          <span className="mu-caption w-36 text-mu-text-secondary">{formatTime(entry.time)}</span>
          <Badge size="xs" tone="neutral">
            {entry.kind}
          </Badge>
          <span className="mu-body text-mu-text">{entry.title || entry.uid}</span>
          <span className="mu-caption text-mu-text-secondary">{entry.space}</span>
          <span className="ml-auto mu-caption text-mu-text-secondary">{entry.status}</span>
        </li>
      ))}
    </ul>
  );
};

const SourceRow = ({ source }: { source: MemorySource }) => {
  const t = useTranslate();
  const [open, setOpen] = useState(false);
  const inspection = useMemorySource(source.kind, open ? source.uid : undefined);
  const controls = useUpdateSourceControls();
  const update = async (includeInMemory: boolean) => {
    try {
      await controls.mutateAsync({ kind: source.kind, uid: source.uid, includeInMemory });
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.source-update-failed")));
    }
  };
  return (
    <li className="flex flex-col gap-1 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <Badge size="xs" tone="neutral">
          {t(SOURCE_KIND_LABEL[source.kind] ?? "memory.source-external")}
        </Badge>
        {sourceHref(source.kind, source.uid) ? (
          <Link to={sourceHref(source.kind, source.uid)} className="mu-body text-mu-text hover:underline">
            {source.uid}
          </Link>
        ) : (
          <span className="mu-body text-mu-text">{source.uid}</span>
        )}
        <span className="mu-caption text-mu-text-secondary">{source.space}</span>
        <Badge size="xs" tone={source.includeInMemory ? "neutral" : "warning"}>
          {source.includeInMemory ? t("memory.included") : t("memory.excluded")}
        </Badge>
        <Button variant="ghost" size="sm" className="ml-auto" onClick={() => update(!source.includeInMemory)}>
          {source.includeInMemory ? t("memory.remove-from-memory") : t("memory.include-in-memory")}
        </Button>
        <Button variant="ghost" size="sm" onClick={() => setOpen((value) => !value)}>
          {t("memory.inspect")}
        </Button>
      </div>
      {open && inspection.data && (
        <div className="grid gap-1 rounded-mu-sm border border-mu-line p-2 mu-caption text-mu-text-secondary sm:grid-cols-2">
          <span>{t("memory.chunks", { count: inspection.data.chunkCount })}</span>
          <span>{t("memory.versions-count", { count: inspection.data.versionCount })}</span>
          <span>{t("memory.detected-fields", { count: inspection.data.detectedFields })}</span>
          <span>{t("memory.stored-ai-text", { value: inspection.data.storedAiText })}</span>
          <span>{t("memory.external-exposure", { value: inspection.data.externalAiExposure })}</span>
          <span>{t("memory.derived-memories", { count: inspection.data.derivedMemories })}</span>
          <span>{t("memory.embedding-count", { count: inspection.data.embeddingCount })}</span>
          <span>{t("memory.pending-jobs", { count: inspection.data.pendingJobs })}</span>
        </div>
      )}
    </li>
  );
};

const SourcesSection = ({ space }: { space: string }) => {
  const t = useTranslate();
  const sources = useMemorySources(space);
  if (sources.data?.memorySources.length === 0) return <Empty text={t("memory.no-sources")} />;
  return (
    <ul className="flex flex-col divide-y divide-mu-line">
      {(sources.data?.memorySources ?? []).map((source) => (
        <SourceRow key={`${source.kind}-${source.uid}`} source={source} />
      ))}
    </ul>
  );
};

const ProposalRow = ({ proposal }: { proposal: DreamProposal }) => {
  const t = useTranslate();
  const review = useReviewProposal();
  const decide = async (approve: boolean) => {
    try {
      await review.mutateAsync({ uid: proposal.uid, approve });
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.review-proposal-failed")));
    }
  };
  return (
    <li className="flex flex-col gap-1 border-t border-mu-line py-2 first:border-0">
      <div className="flex flex-wrap items-center gap-2">
        <Badge size="xs" tone="neutral">
          {proposalKind(proposal.kind)}
        </Badge>
        <span className="mu-body font-medium text-mu-text">{proposal.title || proposal.uid}</span>
        <Badge size="xs" tone={proposal.state === DreamProposalState.PROPOSED ? "warning" : "neutral"}>
          {proposalState(proposal.state)}
        </Badge>
        {proposal.state === DreamProposalState.PROPOSED && (
          <>
            <Button variant="primary" size="sm" onClick={() => decide(true)}>
              {t("memory.approve")}
            </Button>
            <Button variant="ghost" size="sm" onClick={() => decide(false)}>
              {t("memory.reject")}
            </Button>
          </>
        )}
      </div>
      {proposal.content && <p className="mu-body text-mu-text-secondary">{proposal.content}</p>}
      {proposal.rationale && <p className="mu-caption text-mu-text-secondary">{proposal.rationale}</p>}
    </li>
  );
};

const proposalKind = (kind: DreamProposalKind): string => {
  switch (kind) {
    case DreamProposalKind.ADD:
      return "add";
    case DreamProposalKind.UPDATE:
      return "update";
    case DreamProposalKind.OBSOLETE:
      return "obsolete";
    case DreamProposalKind.MERGE:
      return "merge";
    case DreamProposalKind.CONFLICT:
      return "conflict";
    case DreamProposalKind.OBSERVATION:
      return "observation";
    case DreamProposalKind.MENTAL_MODEL:
      return "mental model";
    default:
      return "proposal";
  }
};

const proposalState = (state: DreamProposalState): string => {
  switch (state) {
    case DreamProposalState.PROPOSED:
      return "proposed";
    case DreamProposalState.STALE:
      return "stale";
    case DreamProposalState.APPLIED:
      return "applied";
    case DreamProposalState.REJECTED:
      return "rejected";
    case DreamProposalState.FAILED:
      return "failed";
    default:
      return "unknown";
  }
};

const DreamsSection = ({ space }: { space: string }) => {
  const t = useTranslate();
  const dreams = useDreams();
  const proposals = useDreamProposals();
  const runDream = useRunDream();
  const [selected, setSelected] = useState<string | undefined>();

  const visible = (proposals.data?.dreamProposals ?? []).filter((entry) => !selected || entry.dream === selected);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex justify-end">
        <Button
          variant="neutral"
          icon={<SparklesIcon />}
          disabled={runDream.isPending}
          onClick={async () => {
            try {
              await runDream.mutateAsync({ space });
              notifySuccess(t("memory.dream-started"));
            } catch (error) {
              showErrorToast(getErrorMessage(error, t("memory.dream-failed")));
            }
          }}
        >
          {t("memory.run-dream")}
        </Button>
      </div>

      {dreams.data?.dreams.length === 0 && <Empty text={t("memory.no-dreams")} />}
      <ul className="flex flex-col divide-y divide-mu-line">
        {(dreams.data?.dreams ?? []).map((dream) => (
          <li key={dream.uid} className="flex flex-wrap items-center gap-2 py-2">
            <button
              type="button"
              className="mu-body text-mu-text hover:underline"
              onClick={() => setSelected(dream.uid === selected ? undefined : dream.uid)}
            >
              {dream.uid}
            </button>
            <Badge size="xs" tone={dream.state === 5 ? "danger" : "neutral"}>
              {dream.state}
            </Badge>
            <span className="mu-caption text-mu-text-secondary">{formatTime(dream.createTime)}</span>
            <span className="mu-caption text-mu-text-secondary">
              {t("memory.dream-counts", { memories: dream.memoryCount, proposals: dream.proposalCount })}
            </span>
            {dream.errorCode && <span className="mu-caption text-mu-danger">{dream.errorCode}</span>}
          </li>
        ))}
      </ul>

      <Panel title={t("memory.proposals")}>
        {visible.length === 0 ? (
          <Empty text={t("memory.no-proposals")} />
        ) : (
          <ul className="flex flex-col">
            {visible.map((proposal) => (
              <ProposalRow key={proposal.uid} proposal={proposal} />
            ))}
          </ul>
        )}
      </Panel>
    </div>
  );
};

const ConflictsSection = ({ space }: { space: string }) => {
  const t = useTranslate();
  const conflicts = useMemoryConflicts();
  const resolve = useResolveConflict();
  const [notes, setNotes] = useState<Record<string, string>>({});
  const visible = (conflicts.data?.memoryConflicts ?? []).filter((entry) => !space || entry.space === space);

  if (visible.length === 0) return <Empty text={t("memory.no-conflicts")} />;
  return (
    <ul className="flex flex-col divide-y divide-mu-line">
      {visible.map((conflict) => (
        <li key={conflict.uid} className="flex flex-col gap-2 py-3">
          <div className="flex flex-wrap items-center gap-2">
            <Badge size="xs" tone="warning">
              {conflict.state}
            </Badge>
            <Link
              to={`${ROUTES.HOME}?filter=${encodeURIComponent(`uid == "${conflict.memoryA}"`)}`}
              className="mu-body text-mu-text hover:underline"
            >
              {conflict.memoryA}
            </Link>
            <span className="mu-caption text-mu-text-secondary">↔</span>
            <Link
              to={`${ROUTES.HOME}?filter=${encodeURIComponent(`uid == "${conflict.memoryB}"`)}`}
              className="mu-body text-mu-text hover:underline"
            >
              {conflict.memoryB}
            </Link>
          </div>
          {conflict.description && <p className="mu-body text-mu-text-secondary">{conflict.description}</p>}
          <div className="flex flex-wrap gap-2">
            <Input
              value={notes[conflict.uid] ?? ""}
              placeholder={t("memory.resolution")}
              onChange={(event) => setNotes({ ...notes, [conflict.uid]: event.target.value })}
            />
            <Button
              variant="neutral"
              size="sm"
              onClick={async () => {
                try {
                  await resolve.mutateAsync({ uid: conflict.uid, resolution: notes[conflict.uid] ?? "" });
                } catch (error) {
                  showErrorToast(getErrorMessage(error, t("memory.conflict-failed")));
                }
              }}
            >
              {t("memory.resolve")}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={async () => {
                try {
                  await resolve.mutateAsync({ uid: conflict.uid, dismiss: true });
                } catch (error) {
                  showErrorToast(getErrorMessage(error, t("memory.conflict-failed")));
                }
              }}
            >
              {t("memory.dismiss")}
            </Button>
          </div>
        </li>
      ))}
    </ul>
  );
};

const CognitionSection = ({ space }: { space: string }) => {
  const t = useTranslate();
  const observations = useMemoryObservations(space);
  const models = useMemoryMentalModels(space);
  return (
    <div className="flex flex-col gap-6">
      <Panel title={t("memory.observations")}>
        {observations.data?.observations.length === 0 ? (
          <Empty text={t("memory.no-observations")} />
        ) : (
          <ul className="flex flex-col divide-y divide-mu-line">
            {(observations.data?.observations ?? []).map((observation) => (
              <li key={observation.uid} className="flex flex-col gap-1 py-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="mu-body font-medium text-mu-text">{observation.title}</span>
                  <Badge size="xs" tone="neutral">
                    {observation.status}
                  </Badge>
                  <span className="mu-caption text-mu-text-secondary">{observation.confidence.toFixed(2)}</span>
                </div>
                <p className="mu-body text-mu-text-secondary">{observation.content}</p>
              </li>
            ))}
          </ul>
        )}
      </Panel>

      <Panel title={t("memory.mental-models")}>
        {models.data?.mentalModels.length === 0 ? (
          <Empty text={t("memory.no-mental-models")} />
        ) : (
          <ul className="flex flex-col divide-y divide-mu-line">
            {(models.data?.mentalModels ?? []).map((model) => (
              <li key={model.uid} className="flex flex-col gap-1 py-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="mu-body font-medium text-mu-text">{model.title}</span>
                  <Badge size="xs" tone="neutral">
                    {model.modelKind}
                  </Badge>
                  <span className="mu-caption text-mu-text-secondary">{model.confidence.toFixed(2)}</span>
                </div>
                <p className="mu-body text-mu-text-secondary">{model.content}</p>
              </li>
            ))}
          </ul>
        )}
      </Panel>
    </div>
  );
};

const ProcessingSection = () => {
  const t = useTranslate();
  const jobs = useMemoryJobs();
  const retry = useRetryMemoryJob();
  if (jobs.data?.memoryJobs.length === 0) return <Empty text={t("memory.no-jobs")} />;
  return (
    <ul className="flex flex-col divide-y divide-mu-line">
      {(jobs.data?.memoryJobs ?? []).map((job) => (
        <li key={job.uid} className="flex flex-wrap items-center gap-2 py-2">
          <Badge size="xs" tone={job.state === 5 ? "danger" : job.state === 8 ? "warning" : "neutral"}>
            {job.state}
          </Badge>
          <span className="mu-caption text-mu-text-secondary">{job.kind}</span>
          <span className="mu-body text-mu-text">{job.sourceUid}</span>
          <span className="mu-caption text-mu-text-secondary">{job.sourceVersion}</span>
          <span className="mu-caption text-mu-text-secondary">{t("memory.attempts", { count: job.attempts })}</span>
          {job.errorCode && (
            <span className="mu-caption text-mu-danger" title={job.errorMessage}>
              {job.errorCode}
            </span>
          )}
          <Button
            variant="ghost"
            size="sm"
            className="ml-auto"
            icon={<RefreshCwIcon />}
            onClick={async () => {
              try {
                await retry.mutateAsync(job.uid);
              } catch (error) {
                showErrorToast(getErrorMessage(error, t("memory.retry-failed")));
              }
            }}
          >
            {t("common.retry")}
          </Button>
        </li>
      ))}
    </ul>
  );
};

const AuditSection = () => {
  const t = useTranslate();
  const audit = useMemoryAudit();
  if (audit.data?.auditEvents.length === 0) return <Empty text={t("memory.no-audit")} />;
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[640px] text-left mu-caption">
        <thead className="text-mu-text-secondary">
          <tr>
            <th className="py-1 pr-3">{t("memory.audit-time")}</th>
            <th className="py-1 pr-3">{t("memory.audit-actor")}</th>
            <th className="py-1 pr-3">{t("memory.audit-interface")}</th>
            <th className="py-1 pr-3">{t("memory.audit-action")}</th>
            <th className="py-1">{t("memory.audit-target")}</th>
          </tr>
        </thead>
        <tbody>
          {(audit.data?.auditEvents ?? []).map((event) => (
            <tr key={event.id} className="border-t border-mu-line">
              <td className="py-1 pr-3 text-mu-text-secondary">{formatTime(event.eventTime)}</td>
              <td className="py-1 pr-3">
                {event.actorKind}
                {event.actorId ? ` ${event.actorId}` : ""}
              </td>
              <td className="py-1 pr-3">{event.interface}</td>
              <td className="py-1 pr-3 text-mu-text">{event.action}</td>
              <td className="py-1">
                {event.targetKind} {event.targetId}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};

const ProviderRow = ({ config }: { config: MemoryProviderConfig }) => {
  const t = useTranslate();
  const update = useUpdateProviderConfig();
  const test = useTestMemoryProvider();
  const [draft, setDraft] = useState(config);
  const [preset, setPreset] = useState("");
  const [testResult, setTestResult] = useState<MemoryProviderTestResult | undefined>();
  const isEmbedding = config.kind === "embedding";
  const usesKey = draft.provider === "openai_compatible";
  const busy = update.isPending || test.isPending;

  const presetValues = (value: string) => {
    if (value === "openai") {
      setDraft({
        ...draft,
        provider: "openai_compatible",
        baseUrl: "https://api.openai.com/v1",
        model: isEmbedding ? "text-embedding-3-small" : "gpt-4o-mini",
        dimensions: isEmbedding ? 1536 : 0,
      });
    } else if (value === "ollama") {
      setDraft({
        ...draft,
        provider: "openai_compatible",
        baseUrl: "http://localhost:11434/v1",
        model: isEmbedding ? "nomic-embed-text" : "llama3.1",
        dimensions: 0,
      });
    }
  };

  const save = async (andTest: boolean) => {
    setTestResult(undefined);
    try {
      const saved = await update.mutateAsync({ ...draft, clearApiKey: false });
      setDraft(saved);
      if (!andTest) {
        notifySuccess(t("common.save"));
        return;
      }
      const result = await test.mutateAsync(config.kind);
      setTestResult(result);
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.provider-save-failed")));
    }
  };

  const removeStoredKey = async () => {
    try {
      const saved = await update.mutateAsync({ ...draft, apiKey: "", clearApiKey: true });
      setDraft(saved);
      setTestResult(undefined);
      notifySuccess(t("memory.provider-key-removed"));
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.provider-save-failed")));
    }
  };

  const savedKey = config.credentialSource === "stored";
  const envKey = config.credentialSource === "environment";

  return (
    <div className="flex flex-col gap-3 rounded-mu-md border border-mu-line p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="mu-body font-medium text-mu-text">{t(`memory.provider-role-${config.kind}` as Translations)}</span>
        <Badge size="xs" tone={config.enabled ? "neutral" : "warning"}>
          {config.enabled ? t("memory.enabled") : t("memory.disabled")}
        </Badge>
        <Badge size="xs" tone={config.credentialSet ? "neutral" : "warning"}>
          {savedKey ? t("memory.credential-stored") : envKey ? t("memory.credential-environment") : t("memory.credential-none")}
        </Badge>
      </div>

      <div className="grid gap-2 sm:grid-cols-2">
        <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
          {t("memory.provider-preset")}
          <select
            className="mu-body rounded-mu-sm border border-mu-line bg-mu-surface px-2 py-1 text-mu-text"
            value={preset}
            onChange={(event) => {
              setPreset(event.target.value);
              presetValues(event.target.value);
            }}
          >
            <option value="">{t("memory.provider-preset-custom")}</option>
            <option value="openai">OpenAI</option>
            <option value="ollama">Ollama (local)</option>
          </select>
        </label>
        <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
          {t("memory.provider")}
          <select
            className="mu-body rounded-mu-sm border border-mu-line bg-mu-surface px-2 py-1 text-mu-text"
            value={draft.provider}
            onChange={(event) => setDraft({ ...draft, provider: event.target.value })}
          >
            <option value="">{t("memory.provider-none")}</option>
            <option value="openai_compatible">{t("memory.provider-openai")}</option>
            <option value="fake">{t("memory.provider-fake")}</option>
          </select>
        </label>
        <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
          {t("memory.provider-model")}
          <Input
            value={draft.model}
            placeholder={isEmbedding ? "text-embedding-3-small" : "gpt-4o-mini"}
            onChange={(event) => setDraft({ ...draft, model: event.target.value })}
          />
        </label>
        {usesKey && (
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.provider-base-url")}
            <Input
              value={draft.baseUrl}
              placeholder="https://api.openai.com/v1"
              onChange={(event) => setDraft({ ...draft, baseUrl: event.target.value })}
            />
          </label>
        )}
        {usesKey && (
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary sm:col-span-2">
            {t("memory.provider-api-key")}
            <Input
              type="password"
              autoComplete="new-password"
              value={draft.apiKey}
              placeholder={savedKey ? t("memory.provider-api-key-saved-placeholder") : t("memory.provider-api-key-placeholder")}
              onChange={(event) => setDraft({ ...draft, apiKey: event.target.value })}
            />
            <span className="mu-caption text-mu-text-secondary">
              {savedKey ? t("memory.provider-api-key-saved") : t("memory.provider-api-key-hint")}
            </span>
            {savedKey && (
              <button type="button" className="w-fit mu-caption text-mu-accent underline" onClick={removeStoredKey} disabled={busy}>
                {t("memory.provider-remove-key")}
              </button>
            )}
          </label>
        )}
        {isEmbedding && (
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.provider-dimensions")}
            <Input
              type="number"
              value={String(draft.dimensions)}
              onChange={(event) => setDraft({ ...draft, dimensions: Number(event.target.value) })}
            />
            <span className="mu-caption text-mu-text-secondary">{t("memory.provider-dimensions-hint")}</span>
          </label>
        )}
      </div>

      <details className="rounded-mu-sm border border-mu-line px-3 py-2">
        <summary className="cursor-pointer mu-caption text-mu-text-secondary">{t("memory.provider-advanced")}</summary>
        <div className="mt-2 grid gap-2 sm:grid-cols-2">
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.provider-credential-env")}
            <Input value={draft.credentialEnv} onChange={(event) => setDraft({ ...draft, credentialEnv: event.target.value })} />
          </label>
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.max-concurrency")}
            <Input
              type="number"
              min={1}
              max={32}
              value={String(draft.maxConcurrency)}
              onChange={(event) => setDraft({ ...draft, maxConcurrency: Number(event.target.value) })}
            />
          </label>
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.provider-requests-per-minute")}
            <Input
              type="number"
              min={0}
              value={String(draft.requestsPerMinute)}
              onChange={(event) => setDraft({ ...draft, requestsPerMinute: Number(event.target.value) })}
            />
          </label>
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.provider-batch-size")}
            <Input
              type="number"
              min={1}
              max={256}
              value={String(draft.batchSize)}
              onChange={(event) => setDraft({ ...draft, batchSize: Number(event.target.value) })}
            />
          </label>
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.provider-timeout")}
            <Input
              type="number"
              min={1}
              max={600}
              value={String(draft.timeoutSeconds)}
              onChange={(event) => setDraft({ ...draft, timeoutSeconds: Number(event.target.value) })}
            />
          </label>
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.provider-retries")}
            <Input
              type="number"
              min={0}
              max={10}
              value={String(draft.maxRetries)}
              onChange={(event) => setDraft({ ...draft, maxRetries: Number(event.target.value) })}
            />
          </label>
          <label className="flex flex-col gap-1 mu-caption text-mu-text-secondary">
            {t("memory.provider-workers")}
            <Input
              type="number"
              min={1}
              max={8}
              value={String(draft.workerCount)}
              onChange={(event) => setDraft({ ...draft, workerCount: Number(event.target.value) })}
            />
          </label>
        </div>
      </details>

      {isEmbedding && <p className="mu-caption text-mu-text-secondary">{t("memory.provider-embedding-change-hint")}</p>}

      {testResult && (
        <p className={cn("mu-caption", testResult.ok ? "text-mu-text-secondary" : "text-mu-danger")}>
          {testResult.ok
            ? t("memory.provider-test-ok", {
                latency: Number(testResult.latencyMs),
                dimensions: testResult.dimensions > 0 ? t("memory.provider-test-dimensions", { dimensions: testResult.dimensions }) : "",
              })
            : t("memory.provider-test-failed", {
                code: testResult.errorCode || "ERROR",
                message: testResult.errorMessage,
              })}
        </p>
      )}

      <div className="flex flex-wrap items-center gap-3">
        <label className="flex items-center gap-2 mu-caption text-mu-text-secondary">
          <input type="checkbox" checked={draft.enabled} onChange={(event) => setDraft({ ...draft, enabled: event.target.checked })} />
          {t("memory.enabled")}
        </label>
        <div className="ml-auto flex items-center gap-2">
          <Button variant="neutral" size="sm" onClick={() => save(false)} disabled={busy}>
            {t("common.save")}
          </Button>
          <Button size="sm" onClick={() => save(true)} disabled={busy}>
            {t("memory.provider-save-test")}
          </Button>
        </div>
      </div>
    </div>
  );
};

const SettingsSection = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const isAdmin = user?.role === User_Role.ADMIN;
  const providers = useMemoryProviderConfigs(isAdmin);
  const dreamConfig = useDreamConfig();
  const updateDreamConfig = useUpdateDreamConfig();
  const [draft, setDraft] = useState<DreamConfig | undefined>();

  const config = draft ?? dreamConfig.data;
  const save = async () => {
    if (!config) return;
    try {
      await updateDreamConfig.mutateAsync(config);
      notifySuccess(t("common.save"));
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.dream-save-failed")));
    }
  };

  return (
    <div className="flex flex-col gap-6">
      {!isAdmin && <p className="mu-body text-mu-text-secondary">{t("memory.admin-only")}</p>}
      {isAdmin && (
        <Panel title={t("memory.providers")}>
          <p className="mu-body text-mu-text-secondary">{t("memory.providers-description")}</p>
          <div className="flex flex-col gap-3">
            {(providers.data?.providerConfigs ?? []).map((provider) => (
              <ProviderRow key={provider.kind} config={provider} />
            ))}
          </div>
        </Panel>
      )}

      {config && (
        <Panel
          title={t("memory.dream-config")}
          actions={
            <Button variant="neutral" size="sm" onClick={save} disabled={updateDreamConfig.isPending}>
              {t("common.save")}
            </Button>
          }
        >
          <div className="flex flex-wrap items-center gap-3">
            <label className="flex items-center gap-2 mu-body text-mu-text">
              <input
                type="checkbox"
                checked={config.enabled}
                onChange={(event) => setDraft({ ...config, enabled: event.target.checked })}
              />
              {t("memory.dream-enabled")}
            </label>
            <label className="flex items-center gap-2 mu-caption text-mu-text-secondary">
              {t("memory.dream-hour")}
              <Input
                type="number"
                value={String(config.hour)}
                onChange={(event) => setDraft({ ...config, hour: Number(event.target.value) })}
              />
            </label>
            <label className="flex items-center gap-2 mu-caption text-mu-text-secondary">
              {t("memory.dream-max-memories")}
              <Input
                type="number"
                value={String(config.maxMemories)}
                onChange={(event) => setDraft({ ...config, maxMemories: Number(event.target.value) })}
              />
            </label>
          </div>
        </Panel>
      )}
    </div>
  );
};

const PortabilitySection = () => {
  const t = useTranslate();
  const importMemory = useImportMemory();
  const [includeVectors, setIncludeVectors] = useState(false);
  const [mode, setMode] = useState<MemoryRestoreMode>(MemoryRestoreMode.IMPORTANT);
  const [report, setReport] = useState<string | undefined>();
  const [busy, setBusy] = useState(false);

  const download = async () => {
    setBusy(true);
    try {
      const response = await exportMemory(includeVectors);
      const blob = new Blob([new Uint8Array(response.data)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = response.filename || "memory.json";
      link.click();
      URL.revokeObjectURL(url);
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.export-failed")));
    } finally {
      setBusy(false);
    }
  };

  const restore = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    setBusy(true);
    try {
      const data = new Uint8Array(await file.arrayBuffer());
      const response = await importMemory.mutateAsync({ data, mode });
      setReport(
        t("memory.imported", {
          memories: response.report?.memories ?? 0,
          dreams: response.report?.dreams ?? 0,
          observations: response.report?.observations ?? 0,
        }),
      );
      notifySuccess(t("memory.imported-toast"));
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("memory.import-failed")));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-6">
      <Panel title={t("memory.export-title")}>
        <p className="mu-body text-mu-text-secondary">{t("memory.export-description")}</p>
        <label className="flex items-center gap-2 mu-caption text-mu-text-secondary">
          <input type="checkbox" checked={includeVectors} onChange={(event) => setIncludeVectors(event.target.checked)} />
          {t("memory.export-vectors")}
        </label>
        <div>
          <Button variant="neutral" icon={<DownloadIcon />} onClick={download} disabled={busy}>
            {t("memory.export")}
          </Button>
        </div>
      </Panel>

      <Panel title={t("memory.import-title")}>
        <p className="mu-body text-mu-text-secondary">{t("memory.import-description")}</p>
        <label className="flex items-center gap-2 mu-caption text-mu-text-secondary">
          {t("memory.import-mode")}
          <select
            className="mu-body rounded-mu-sm border border-mu-line bg-mu-surface px-2 py-1 text-mu-text"
            value={mode}
            onChange={(event) => setMode(Number(event.target.value) as MemoryRestoreMode)}
          >
            <option value={MemoryRestoreMode.IMPORTANT}>{t("memory.mode-important")}</option>
            <option value={MemoryRestoreMode.FULL}>{t("memory.mode-full")}</option>
            <option value={MemoryRestoreMode.NONE}>{t("memory.mode-none")}</option>
          </select>
        </label>
        <label className="inline-flex">
          <input type="file" accept="application/json,.json" className="hidden" onChange={restore} disabled={busy} />
          <Button
            variant="neutral"
            icon={<UploadIcon />}
            onClick={(event) => (event.currentTarget.previousSibling as HTMLInputElement | null)?.click()}
          >
            {t("memory.import")}
          </Button>
        </label>
        {report && <p className="mu-body text-mu-text">{report}</p>}
      </Panel>
    </div>
  );
};

const SpaceFilter = ({ space, onChange }: { space: string; onChange: (space: string) => void }) => {
  const t = useTranslate();
  const spaces = useMemorySpaces();
  return (
    <label className="flex items-center gap-2 mu-caption text-mu-text-secondary">
      {t("memory.space-label")}
      <select
        className="mu-body rounded-mu-sm border border-mu-line bg-mu-surface px-2 py-1 text-mu-text"
        value={space}
        onChange={(event) => onChange(event.target.value)}
      >
        <option value="">{t("memory.space-all")}</option>
        {(spaces.data?.memorySpaces ?? []).map((entry) => (
          <option key={entry.uid} value={entry.uid}>
            {entry.title || entry.uid}
          </option>
        ))}
      </select>
    </label>
  );
};

const Memory = () => {
  const t = useTranslate();
  const [params, setParams] = useSearchParams();
  const view = (params.get("view") as TabKey) || "overview";
  const space = params.get("space") ?? "";
  const active = TABS.find((tab) => tab.key === view) ?? TABS[0];

  const setView = (key: TabKey) => {
    const next = new URLSearchParams(params);
    next.set("view", key);
    setParams(next, { replace: true });
  };
  const setSpace = (value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set("space", value);
    else next.delete("space");
    setParams(next, { replace: true });
  };

  const body = useMemo(() => {
    switch (active.key) {
      case "overview":
        return <OverviewSection space={space} />;
      case "search":
        return <SearchSection space={space} />;
      case "memories":
        return <MemoriesSection space={space} />;
      case "timeline":
        return <TimelineSection space={space} />;
      case "sources":
        return <SourcesSection space={space} />;
      case "dreams":
        return <DreamsSection space={space} />;
      case "conflicts":
        return <ConflictsSection space={space} />;
      case "cognition":
        return <CognitionSection space={space} />;
      case "processing":
        return <ProcessingSection />;
      case "audit":
        return <AuditSection />;
      case "settings":
        return <SettingsSection />;
      case "portability":
        return <PortabilitySection />;
      default:
        return null;
    }
  }, [active.key, space]);

  return (
    <section className="mx-auto flex w-full max-w-5xl flex-col gap-5 pb-10">
      <div className="flex flex-col gap-3 border-b border-mu-line pb-5 sm:flex-row sm:items-end sm:justify-between">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <DatabaseIcon className="mu-icon text-mu-text-secondary" />
            <h1 className="mu-heading tracking-normal text-mu-text">{t("memory.title")}</h1>
          </div>
          <p className="max-w-2xl mu-body text-mu-text-secondary">{t("memory.subtitle")}</p>
        </div>
        <SpaceFilter space={space} onChange={setSpace} />
      </div>

      <nav className="flex flex-wrap gap-1" aria-label={t("memory.title")}>
        {TABS.map((tab) => {
          const Icon = tab.icon;
          const isActive = tab.key === active.key;
          return (
            <button
              key={tab.key}
              type="button"
              aria-current={isActive ? "page" : undefined}
              onClick={() => setView(tab.key)}
              className={cn(
                "inline-flex items-center gap-1.5 rounded-mu-sm px-2.5 py-1.5 mu-caption transition-colors",
                isActive ? "bg-mu-well text-mu-text" : "text-mu-text-secondary hover:text-mu-text",
              )}
            >
              <Icon className="mu-icon-xs" />
              {t(tab.labelKey)}
            </button>
          );
        })}
      </nav>

      {body}

      <p className="mu-caption text-mu-text-secondary">
        <LanguagesIcon className="mr-1 inline mu-icon-xs" />
        {t("memory.footer")}
      </p>
    </section>
  );
};

export default Memory;
