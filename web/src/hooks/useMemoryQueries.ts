import { create } from "@bufbuild/protobuf";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { memoryServiceClient } from "@/connect";
import {
  CreateMemoryRequestSchema,
  DeleteMemoryRequestSchema,
  type DreamConfig,
  ExportMemoryRequestSchema,
  GetDreamConfigRequestSchema,
  GetMemoryOverviewRequestSchema,
  GetMemoryRequestSchema,
  GetMemorySourceRequestSchema,
  ImportMemoryRequestSchema,
  ListDreamProposalsRequestSchema,
  ListDreamsRequestSchema,
  ListMemoriesRequestSchema,
  ListMemoryAuditEventsRequestSchema,
  ListMemoryConflictsRequestSchema,
  ListMemoryJobsRequestSchema,
  ListMemoryMentalModelsRequestSchema,
  ListMemoryObservationsRequestSchema,
  ListMemoryProviderConfigsRequestSchema,
  ListMemorySourcesRequestSchema,
  ListMemorySpacesRequestSchema,
  ListMemoryTimelineRequestSchema,
  type Memory,
  type MemoryEvidenceRef,
  type MemoryKind,
  type MemoryProviderConfig,
  MemoryRestoreMode,
  MemorySchema,
  type MemorySourceKind,
  type MemoryStatus,
  ResolveMemoryConflictRequestSchema,
  RetryMemoryJobRequestSchema,
  ReviewDreamProposalRequestSchema,
  ReviewMemoryRequestSchema,
  RunDreamRequestSchema,
  TestMemoryProviderRequestSchema,
  UpdateDreamConfigRequestSchema,
  UpdateMemoryProviderConfigRequestSchema,
  UpdateMemoryRequestSchema,
  UpdateMemorySourceControlsRequestSchema,
} from "@/types/proto/api/memory_service_pb";

const PAGE_SIZE = 100;

export const memoryKeys = {
  all: ["memory"] as const,
  overview: () => [...memoryKeys.all, "overview"] as const,
  spaces: () => [...memoryKeys.all, "spaces"] as const,
  memories: (filters: MemoryFilters) => [...memoryKeys.all, "memories", filters] as const,
  memory: (uid: string) => [...memoryKeys.all, "memory", uid] as const,
  sources: (space: string) => [...memoryKeys.all, "sources", space] as const,
  source: (kind: MemorySourceKind, uid: string) => [...memoryKeys.all, "source", kind, uid] as const,
  timeline: (space: string) => [...memoryKeys.all, "timeline", space] as const,
  dreams: () => [...memoryKeys.all, "dreams"] as const,
  proposals: () => [...memoryKeys.all, "proposals"] as const,
  conflicts: () => [...memoryKeys.all, "conflicts"] as const,
  observations: (space: string) => [...memoryKeys.all, "observations", space] as const,
  mentalModels: (space: string) => [...memoryKeys.all, "mental-models", space] as const,
  jobs: () => [...memoryKeys.all, "jobs"] as const,
  audit: () => [...memoryKeys.all, "audit"] as const,
  providers: () => [...memoryKeys.all, "providers"] as const,
  dreamConfig: () => [...memoryKeys.all, "dream-config"] as const,
};

export type MemoryDraft = Omit<Partial<Memory>, "$typeName">;

export type MemoryFilters = {
  space?: string;
  query?: string;
  status?: MemoryStatus;
  reviewState?: number;
  kind?: MemoryKind;
};

export function useMemoryOverview() {
  return useQuery({
    queryKey: memoryKeys.overview(),
    queryFn: () => memoryServiceClient.getMemoryOverview(create(GetMemoryOverviewRequestSchema, {})),
  });
}

export function useMemorySpaces() {
  return useQuery({
    queryKey: memoryKeys.spaces(),
    queryFn: () => memoryServiceClient.listMemorySpaces(create(ListMemorySpacesRequestSchema, {})),
  });
}

export function useMemories(filters: MemoryFilters) {
  return useQuery({
    queryKey: memoryKeys.memories(filters),
    queryFn: () =>
      memoryServiceClient.listMemories(
        create(ListMemoriesRequestSchema, {
          space: filters.space ?? "",
          query: filters.query ?? "",
          statuses: filters.status ? [filters.status] : [],
          reviewState: filters.reviewState,
          kind: filters.kind,
          pageSize: PAGE_SIZE,
        }),
      ),
  });
}

export function useMemoryDetail(uid: string | undefined) {
  return useQuery({
    queryKey: memoryKeys.memory(uid ?? ""),
    enabled: Boolean(uid),
    queryFn: () => memoryServiceClient.getMemory(create(GetMemoryRequestSchema, { uid: uid ?? "" })),
  });
}

export function useMemorySources(space: string) {
  return useQuery({
    queryKey: memoryKeys.sources(space),
    queryFn: () => memoryServiceClient.listMemorySources(create(ListMemorySourcesRequestSchema, { space, pageSize: PAGE_SIZE })),
  });
}

export function useMemorySource(kind: MemorySourceKind, uid: string | undefined) {
  return useQuery({
    queryKey: memoryKeys.source(kind, uid ?? ""),
    enabled: Boolean(uid),
    queryFn: () => memoryServiceClient.getMemorySource(create(GetMemorySourceRequestSchema, { kind, uid: uid ?? "" })),
  });
}

export function useMemoryTimeline(space: string) {
  return useQuery({
    queryKey: memoryKeys.timeline(space),
    queryFn: () => memoryServiceClient.listMemoryTimeline(create(ListMemoryTimelineRequestSchema, { space, pageSize: PAGE_SIZE })),
  });
}

export function useDreams() {
  return useQuery({
    queryKey: memoryKeys.dreams(),
    queryFn: () => memoryServiceClient.listDreams(create(ListDreamsRequestSchema, { pageSize: PAGE_SIZE })),
  });
}

export function useDreamProposals() {
  return useQuery({
    queryKey: memoryKeys.proposals(),
    queryFn: () => memoryServiceClient.listDreamProposals(create(ListDreamProposalsRequestSchema, { pageSize: PAGE_SIZE })),
  });
}

export function useMemoryConflicts() {
  return useQuery({
    queryKey: memoryKeys.conflicts(),
    queryFn: () => memoryServiceClient.listMemoryConflicts(create(ListMemoryConflictsRequestSchema, { pageSize: PAGE_SIZE })),
  });
}

export function useMemoryObservations(space: string) {
  return useQuery({
    queryKey: memoryKeys.observations(space),
    queryFn: () => memoryServiceClient.listMemoryObservations(create(ListMemoryObservationsRequestSchema, { space, pageSize: PAGE_SIZE })),
  });
}

export function useMemoryMentalModels(space: string) {
  return useQuery({
    queryKey: memoryKeys.mentalModels(space),
    queryFn: () => memoryServiceClient.listMemoryMentalModels(create(ListMemoryMentalModelsRequestSchema, { space, pageSize: PAGE_SIZE })),
  });
}

export function useMemoryJobs() {
  return useQuery({
    queryKey: memoryKeys.jobs(),
    queryFn: () => memoryServiceClient.listMemoryJobs(create(ListMemoryJobsRequestSchema, { pageSize: PAGE_SIZE })),
  });
}

export function useMemoryAudit() {
  return useQuery({
    queryKey: memoryKeys.audit(),
    queryFn: () => memoryServiceClient.listMemoryAuditEvents(create(ListMemoryAuditEventsRequestSchema, { pageSize: PAGE_SIZE })),
  });
}

export function useMemoryProviderConfigs(enabled: boolean) {
  return useQuery({
    queryKey: memoryKeys.providers(),
    enabled,
    queryFn: () => memoryServiceClient.listMemoryProviderConfigs(create(ListMemoryProviderConfigsRequestSchema, {})),
  });
}

export function useDreamConfig() {
  return useQuery({
    queryKey: memoryKeys.dreamConfig(),
    queryFn: () => memoryServiceClient.getDreamConfig(create(GetDreamConfigRequestSchema, {})),
  });
}

export function useCreateMemory() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { memory: MemoryDraft; evidence: MemoryEvidenceRef[] }) => {
      const response = await memoryServiceClient.createMemory(
        create(CreateMemoryRequestSchema, {
          memory: create(MemorySchema, input.memory),
          evidence: input.evidence,
        }),
      );
      return response;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useUpdateMemory() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { memory: MemoryDraft & { uid: string }; updateMask: string[]; note?: string }) =>
      memoryServiceClient.updateMemory(
        create(UpdateMemoryRequestSchema, {
          memory: create(MemorySchema, input.memory),
          updateMask: input.updateMask.join(","),
          note: input.note ?? "",
        }),
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useDeleteMemory() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { uid: string; reason?: string }) =>
      memoryServiceClient.deleteMemory(create(DeleteMemoryRequestSchema, input)),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useReviewMemory() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { uid: string; approve: boolean; note?: string }) =>
      memoryServiceClient.reviewMemory(
        create(ReviewMemoryRequestSchema, { uid: input.uid, approve: input.approve, note: input.note ?? "" }),
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useUpdateSourceControls() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { kind: MemorySourceKind; uid: string; includeInMemory?: boolean; allowDreaming?: boolean }) =>
      memoryServiceClient.updateMemorySourceControls(
        create(UpdateMemorySourceControlsRequestSchema, {
          kind: input.kind,
          uid: input.uid,
          includeInMemory: input.includeInMemory,
          allowDreaming: input.allowDreaming,
        }),
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useRetryMemoryJob() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (uid: string) => memoryServiceClient.retryMemoryJob(create(RetryMemoryJobRequestSchema, { uid })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useRunDream() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { space?: string }) =>
      memoryServiceClient.runDream(create(RunDreamRequestSchema, { space: input.space ?? "" })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useReviewProposal() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { uid: string; approve: boolean; note?: string }) =>
      memoryServiceClient.reviewDreamProposal(
        create(ReviewDreamProposalRequestSchema, { uid: input.uid, approve: input.approve, note: input.note ?? "" }),
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useResolveConflict() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { uid: string; resolution?: string; dismiss?: boolean }) =>
      memoryServiceClient.resolveMemoryConflict(create(ResolveMemoryConflictRequestSchema, input)),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useUpdateProviderConfig() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (config: MemoryProviderConfig) =>
      memoryServiceClient.updateMemoryProviderConfig(create(UpdateMemoryProviderConfigRequestSchema, { providerConfig: config })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useTestMemoryProvider() {
  return useMutation({
    mutationFn: async (kind: string) => memoryServiceClient.testMemoryProvider(create(TestMemoryProviderRequestSchema, { kind })),
  });
}

export function useUpdateDreamConfig() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (config: DreamConfig) =>
      memoryServiceClient.updateDreamConfig(create(UpdateDreamConfigRequestSchema, { dreamConfig: config })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export function useImportMemory() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: { data: Uint8Array; mode: MemoryRestoreMode }) =>
      memoryServiceClient.importMemory(create(ImportMemoryRequestSchema, input)),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.all }),
  });
}

export async function exportMemory(includeVectors: boolean) {
  return memoryServiceClient.exportMemory(create(ExportMemoryRequestSchema, { includeVectors }));
}
