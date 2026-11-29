import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { calendarServiceClient } from "@/connect";
import { type CalendarEvent, CalendarEventSchema } from "@/types/proto/api/calendar_service_pb";

const CALENDAR_PAGE_SIZE = 500;
/** A hard ceiling so a broken page token cannot make the client loop forever. */
const MAX_CALENDAR_PAGES = 20;

/**
 * The cache is keyed by the signed-in user, not by the visible range: a range
 * refetch replaces the whole list, which keeps an event that moved out of view
 * from lingering in a neighbouring range's cache entry.
 */
export const calendarKeys = {
  all: ["calendar-events"] as const,
  lists: () => [...calendarKeys.all, "list"] as const,
  list: (viewerName: string, startMs: number, endMs: number) => [...calendarKeys.lists(), viewerName, startMs, endMs] as const,
};

export type CalendarEventDraft = {
  title: string;
  description?: string;
  location?: string;
  start: Date;
  end: Date;
  allDay?: boolean;
  color?: string;
  timezone?: string;
};

export type UpdateCalendarEventVariables = {
  event: Partial<CalendarEvent> & Pick<CalendarEvent, "name">;
  updateMask: string[];
};

const upsertEvent = (events: CalendarEvent[] | undefined, event: CalendarEvent): CalendarEvent[] => {
  if (!events) return [event];
  const index = events.findIndex((candidate) => candidate.name === event.name);
  if (index === -1) return [...events, event];
  const next = [...events];
  next[index] = event;
  return next;
};

/** Lists every event of the signed-in user that overlaps [start, end). */
export function useCalendarEvents(viewerName: string | undefined, start: Date, end: Date, options?: { enabled?: boolean }) {
  const startMs = start.getTime();
  const endMs = end.getTime();
  return useQuery({
    queryKey: calendarKeys.list(viewerName ?? "", startMs, endMs),
    queryFn: async () => {
      const events: CalendarEvent[] = [];
      let pageToken = "";
      for (let page = 0; page < MAX_CALENDAR_PAGES; page++) {
        const response = await calendarServiceClient.listCalendarEvents({
          pageSize: CALENDAR_PAGE_SIZE,
          pageToken,
          timeMin: timestampFromDate(new Date(startMs)),
          timeMax: timestampFromDate(new Date(endMs)),
        });
        events.push(...response.events);
        pageToken = response.nextPageToken;
        if (!pageToken) break;
      }
      return events;
    },
    enabled: Boolean(viewerName) && endMs > startMs && (options?.enabled ?? true),
  });
}

export function useCreateCalendarEvent(viewerName: string | undefined, start: Date, end: Date) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (draft: CalendarEventDraft) => {
      return await calendarServiceClient.createCalendarEvent({
        event: create(CalendarEventSchema, {
          title: draft.title,
          description: draft.description ?? "",
          location: draft.location ?? "",
          startTime: timestampFromDate(draft.start),
          endTime: timestampFromDate(draft.end),
          allDay: draft.allDay ?? false,
          color: draft.color ?? "",
          timezone: draft.timezone ?? "",
        }),
      });
    },
    onSuccess: (event) => {
      queryClient.setQueryData<CalendarEvent[]>(calendarKeys.list(viewerName ?? "", start.getTime(), end.getTime()), (events) =>
        upsertEvent(events, event),
      );
    },
  });
}

export function useUpdateCalendarEvent(viewerName: string | undefined, start: Date, end: Date) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ event, updateMask }: UpdateCalendarEventVariables) => {
      return await calendarServiceClient.updateCalendarEvent({
        event: create(CalendarEventSchema, event as Record<string, unknown>),
        updateMask: create(FieldMaskSchema, { paths: updateMask }),
      });
    },
    onSuccess: (event) => {
      queryClient.setQueryData<CalendarEvent[]>(calendarKeys.list(viewerName ?? "", start.getTime(), end.getTime()), (events) =>
        upsertEvent(events, event),
      );
    },
  });
}

export function useDeleteCalendarEvent(viewerName: string | undefined, start: Date, end: Date) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (name: string) => {
      await calendarServiceClient.deleteCalendarEvent({ name });
      return name;
    },
    onSuccess: (name) => {
      queryClient.setQueryData<CalendarEvent[]>(calendarKeys.list(viewerName ?? "", start.getTime(), end.getTime()), (events) =>
        (events ?? []).filter((event) => event.name !== name),
      );
    },
  });
}
