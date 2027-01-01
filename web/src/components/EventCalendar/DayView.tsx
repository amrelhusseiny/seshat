import { useMemo } from "react";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { startOfDay } from "./date";
import TimeGridView from "./TimeGridView";

// A taller hour gives touch targets room to be held and read on a phone.
const HOUR_HEIGHT = 64;

interface Props {
  anchor: Date;
  today: Date;
  events: CalendarEvent[];
  onCreateAt: (start: Date, end: Date) => void;
  onEditEvent: (event: CalendarEvent) => void;
}

const DayView = ({ anchor, today, events, onCreateAt, onEditEvent }: Props) => {
  const days = useMemo(() => [startOfDay(anchor)], [anchor]);
  return (
    <TimeGridView
      days={days}
      today={today}
      events={events}
      onCreateAt={onCreateAt}
      onEditEvent={onEditEvent}
      hourHeight={HOUR_HEIGHT}
      showHoldHint
    />
  );
};

export default DayView;
