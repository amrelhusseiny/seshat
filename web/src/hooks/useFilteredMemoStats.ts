import { useMemo } from "react";
import { type MemoTimeBasis, useView } from "@/contexts/ViewContext";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useAllUserStats, useUserStats } from "@/hooks/useUserQueries";
import { mergeTagCounts } from "@/lib/tag";
import { browserTimeZone, browserUtcOffsetMinutes } from "@/lib/time-zone";
import { State } from "@/types/proto/api/common_pb";
import type { UserStats } from "@/types/proto/api/user_service_pb";
import type { StatisticsData } from "@/types/statistics";

export interface FilteredMemoStats {
  statistics: StatisticsData;
  tags: Record<string, number>;
  loading: boolean;
}

export type MemoStatsContext = "home" | "collection" | "archived";

export interface UseFilteredMemoStatsOptions {
  userName?: string;
  context?: MemoStatsContext;
  enabled?: boolean;
  filter?: string;
}

/**
 * The server groups activity into local days, so an activity calendar reads a
 * few hundred counts instead of one timestamp per memo. Several users' counts
 * add up day by day.
 */
const mergeDailyCounts = (statsList: readonly UserStats[], basis: MemoTimeBasis): Record<string, number> => {
  const counts: Record<string, number> = {};
  for (const stats of statsList) {
    const daily = (basis === "update_time" ? stats.memoUpdatedDailyCounts : stats.memoCreatedDailyCounts) ?? {};
    for (const [day, count] of Object.entries(daily)) {
      counts[day] = (counts[day] ?? 0) + count;
    }
  }
  return counts;
};

export const useFilteredMemoStats = (options: UseFilteredMemoStatsOptions = {}): FilteredMemoStats => {
  const { userName, context, enabled = true, filter } = options;
  const currentUser = useCurrentUser();
  const { timeBasis } = useView();

  // Legacy personal collections use backend per-user stats.
  const { data: userStats, isLoading: isLoadingUserStats } = useUserStats(userName, { enabled, filter });
  // Collection and Archived fetch grouped stats and aggregate them locally.
  // ListUserStats AND's the request filter with the server's auth filter, so
  // private memos are not included unless explicitly visible to the current user.
  const allUserStatsRequest =
    context === "collection"
      ? { state: State.NORMAL, filter, timeZone: browserTimeZone, utcOffsetMinutes: browserUtcOffsetMinutes }
      : context === "archived"
        ? { state: State.ARCHIVED, filter, timeZone: browserTimeZone, utcOffsetMinutes: browserUtcOffsetMinutes }
        : {};
  const shouldFetchAllUserStats = context === "collection" || (context === "archived" && !!currentUser?.name);
  const { data: allUserStats = [], isLoading: isLoadingAllUserStats } = useAllUserStats(allUserStatsRequest, {
    enabled: enabled && shouldFetchAllUserStats,
  });

  const data = useMemo(() => {
    const loading = isLoadingUserStats || isLoadingAllUserStats;
    let activityStats: Record<string, number> = {};
    let tagCount: Record<string, number> = mergeTagCounts();

    if (context === "collection" || context === "archived") {
      tagCount = mergeTagCounts(...allUserStats.map((stats) => stats.tagCounts));
      activityStats = mergeDailyCounts(allUserStats, timeBasis);
    } else if (userName && userStats) {
      // Legacy personal collections use backend per-user stats.
      activityStats = mergeDailyCounts([userStats], timeBasis);
      if (userStats.tagCounts) {
        tagCount = mergeTagCounts(userStats.tagCounts);
      }
    }

    return { statistics: { activityStats, timeBasis }, tags: tagCount, loading };
  }, [context, userName, userStats, allUserStats, isLoadingUserStats, isLoadingAllUserStats, timeBasis]);

  return data;
};
