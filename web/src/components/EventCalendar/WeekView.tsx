import { useMemo } from "react";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { addDays, startOfWeek } from "./date";
import TimeGridView from "./TimeGridView";

const HOUR_HEIGHT = 48;

interface Props {
  anchor: Date;
  today: Date;
  events: CalendarEvent[];
  onCreateAt: (start: Date, end: Date) => void;
  onEditEvent: (event: CalendarEvent) => void;
}

const WeekView = ({ anchor, today, events, onCreateAt, onEditEvent }: Props) => {
  const weekStart = useMemo(() => startOfWeek(anchor), [anchor]);
  const days = useMemo(() => Array.from({ length: 7 }, (_, index) => addDays(weekStart, index)), [weekStart]);
  return (
    <TimeGridView days={days} today={today} events={events} onCreateAt={onCreateAt} onEditEvent={onEditEvent} hourHeight={HOUR_HEIGHT} />
  );
};

export default WeekView;
