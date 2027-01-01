import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Button, Dialog, Field, Input, Switch, Textarea } from "@usememos/ui";
import { Trash2Icon } from "lucide-react";
import { useEffect, useState } from "react";
import { useCreateCalendarEvent, useUpdateCalendarEvent } from "@/hooks/useCalendarEventQueries";
import { useFieldErrors } from "@/hooks/useFieldErrors";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast, toast } from "@/lib/toast";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import { useTranslate } from "@/utils/i18n";
import {
  addDays,
  endOfDay,
  eventEnd,
  eventStart,
  parseDateInputValue,
  parseDateTimeInputValue,
  startOfDay,
  toDateInputValue,
  toDateTimeInputValue,
} from "./date";
import TimezonePicker from "./TimezonePicker";
import { browserTimeZone, isValidTimeZone } from "./timezones";

export const EVENT_COLORS = ["#3b82f6", "#14b8a6", "#22c55e", "#f59e0b", "#f43f5e", "#8b5cf6"] as const;

const COLOR_LABEL_KEY = {
  "#3b82f6": "calendar-events.color-blue",
  "#14b8a6": "calendar-events.color-teal",
  "#22c55e": "calendar-events.color-green",
  "#f59e0b": "calendar-events.color-amber",
  "#f43f5e": "calendar-events.color-rose",
  "#8b5cf6": "calendar-events.color-violet",
} as const;

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  viewerName: string | undefined;
  /** Absent when the dialog creates an event. */
  event?: CalendarEvent;
  /** Seeds the start and end of a new event, such as the cell or hour slot clicked. */
  defaultStart?: Date;
  defaultEnd?: Date;
  /** Asks the page to confirm the deletion the dialog cannot own. */
  onDelete?: () => void;
  /** The query range whose cache the mutations refresh. */
  rangeStart: Date;
  rangeEnd: Date;
  /** Seeds a new event from what the caller already holds, such as the memo being written. */
  initialTitle?: string;
  initialDescription?: string;
  /** Reports the created event, so a caller outside the calendar can refer to it. */
  onCreated?: (event: CalendarEvent) => void;
}

const EventEditorDialog = ({
  open,
  onOpenChange,
  viewerName,
  event,
  defaultStart,
  defaultEnd,
  onDelete,
  rangeStart,
  rangeEnd,
  initialTitle,
  initialDescription,
  onCreated,
}: Props) => {
  const t = useTranslate();
  const fieldErrors = useFieldErrors<"title" | "end">();
  const createEvent = useCreateCalendarEvent(viewerName, rangeStart, rangeEnd);
  const updateEvent = useUpdateCalendarEvent(viewerName, rangeStart, rangeEnd);
  const isEditing = Boolean(event);
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [location, setLocation] = useState("");
  const [allDay, setAllDay] = useState(false);
  const [start, setStart] = useState<Date>(new Date());
  const [end, setEnd] = useState<Date>(new Date());
  const [color, setColor] = useState<string>("");
  const [timezone, setTimezone] = useState<string>(() => browserTimeZone());
  const saving = createEvent.isPending || updateEvent.isPending;

  useEffect(() => {
    if (!open) return;
    fieldErrors.clear("title");
    fieldErrors.clear("end");
    if (event) {
      setTitle(event.title);
      setDescription(event.description);
      setLocation(event.location);
      setAllDay(event.allDay);
      setStart(eventStart(event) ?? new Date());
      setEnd(eventEnd(event) ?? new Date());
      setColor(event.color);
      setTimezone(event.timezone && isValidTimeZone(event.timezone) ? event.timezone : browserTimeZone());
      return;
    }
    const now = new Date();
    // A new event starts on the hour that was clicked and lasts one hour by default.
    const firstStart = defaultStart ?? now;
    const firstEnd = defaultEnd ?? new Date(firstStart.getTime() + 60 * 60 * 1000);
    setTitle(initialTitle ?? "");
    setDescription(initialDescription ?? "");
    setLocation("");
    setAllDay(false);
    setStart(firstStart);
    setEnd(firstEnd);
    setColor("");
    setTimezone(browserTimeZone());
    // The field errors are reset with the same opening; re-running on them would clear typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, event, defaultStart, defaultEnd, initialTitle, initialDescription]);

  const handleAllDayChange = (checked: boolean) => {
    setAllDay(checked);
    if (checked) {
      setStart(startOfDay(start));
      setEnd(endOfDay(end.getTime() < start.getTime() ? start : end));
    }
  };

  const handleStartChange = (value: string) => {
    const next = allDay ? parseDateInputValue(value) : parseDateTimeInputValue(value);
    if (!next) return;
    setStart(allDay ? startOfDay(next) : next);
    // Keep the duration when the start moves past the end.
    if (end.getTime() <= next.getTime()) {
      setEnd(allDay ? endOfDay(next) : new Date(next.getTime() + 60 * 60 * 1000));
      fieldErrors.clear("end");
    }
  };

  const handleEndChange = (value: string) => {
    const next = allDay ? parseDateInputValue(value) : parseDateTimeInputValue(value);
    if (!next) return;
    setEnd(allDay ? endOfDay(next) : next);
    fieldErrors.clear("end");
  };

  const handleSubmit = async (submitEvent: React.FormEvent<HTMLFormElement>) => {
    submitEvent.preventDefault();
    const trimmed = title.trim();
    if (!trimmed) {
      fieldErrors.set("title", t("calendar-events.field-title-required"));
      return;
    }
    if (end.getTime() < start.getTime()) {
      fieldErrors.set("end", t("calendar-events.field-end-before-start"));
      return;
    }
    const payload = {
      title: trimmed,
      description,
      location,
      allDay,
      color,
      timezone: isValidTimeZone(timezone) ? timezone : browserTimeZone(),
    };
    try {
      if (event) {
        await updateEvent.mutateAsync({
          event: {
            name: event.name,
            ...payload,
            startTime: timestampFromDate(start),
            endTime: timestampFromDate(end),
          },
          updateMask: ["title", "description", "location", "start_time", "end_time", "all_day", "color", "timezone"],
        });
        toast.add({ title: t("calendar-events.updated"), type: "success" });
      } else {
        const created = await createEvent.mutateAsync({ ...payload, start, end });
        onCreated?.(created);
        toast.add({ title: t("calendar-events.created"), type: "success" });
      }
      onOpenChange(false);
    } catch (error) {
      showErrorToast(getErrorMessage(error, t("calendar-events.save-failed")));
    }
  };

  const startValue = allDay ? toDateInputValue(start) : toDateTimeInputValue(start);
  const endValue = allDay ? toDateInputValue(end) : toDateTimeInputValue(end);
  // An all-day event stored with an exclusive midnight end still names its last day.
  const allDayEndValue =
    allDay && end.getHours() === 0 && end.getMinutes() === 0 && end.getTime() > start.getTime()
      ? toDateInputValue(addDays(end, -1))
      : endValue;

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      {/* A date form needs more than the default dialog width: two datetime fields share one row. */}
      <Dialog.Popup closeLabel={t("common.close")} className="sm:[--mu-dialog-width:32.5rem]">
        <form className="flex flex-col gap-4" onSubmit={handleSubmit}>
          <Dialog.Title>{isEditing ? t("calendar-events.form-edit-title") : t("calendar-events.form-create-title")}</Dialog.Title>
          <Dialog.Description>{t("calendar-events.form-description")}</Dialog.Description>
          <Field.Root invalid={Boolean(fieldErrors.errors.title)}>
            <Field.Label>{t("calendar-events.field-title")}</Field.Label>
            <Input
              autoFocus
              value={title}
              placeholder={t("calendar-events.field-title-placeholder")}
              onChange={(changeEvent) => {
                setTitle(changeEvent.target.value);
                fieldErrors.clear("title");
              }}
            />
            {fieldErrors.errors.title && <Field.Error match>{fieldErrors.errors.title}</Field.Error>}
          </Field.Root>
          <Field.Root orientation="horizontal">
            <Field.Label>{t("calendar-events.all-day")}</Field.Label>
            <Switch checked={allDay} onCheckedChange={handleAllDayChange} />
          </Field.Root>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field.Root>
              <Field.Label>{t("calendar-events.field-start")}</Field.Label>
              <Input
                type={allDay ? "date" : "datetime-local"}
                value={startValue}
                onChange={(changeEvent) => handleStartChange(changeEvent.target.value)}
              />
            </Field.Root>
            <Field.Root invalid={Boolean(fieldErrors.errors.end)}>
              <Field.Label>{t("calendar-events.field-end")}</Field.Label>
              <Input
                type={allDay ? "date" : "datetime-local"}
                value={allDayEndValue}
                onChange={(changeEvent) => handleEndChange(changeEvent.target.value)}
              />
              {fieldErrors.errors.end && <Field.Error match>{fieldErrors.errors.end}</Field.Error>}
            </Field.Root>
          </div>
          <Field.Root>
            <Field.Label>{t("calendar-events.field-timezone")}</Field.Label>
            <TimezonePicker value={timezone} onChange={setTimezone} />
          </Field.Root>
          <Field.Root>
            <Field.Label>{t("calendar-events.field-location")}</Field.Label>
            <Input
              value={location}
              placeholder={t("calendar-events.field-location-placeholder")}
              onChange={(changeEvent) => setLocation(changeEvent.target.value)}
            />
          </Field.Root>
          <Field.Root>
            <Field.Label>{t("calendar-events.field-description")}</Field.Label>
            <Textarea
              rows={3}
              value={description}
              placeholder={t("calendar-events.field-description-placeholder")}
              onChange={(changeEvent) => setDescription(changeEvent.target.value)}
            />
          </Field.Root>
          <Field.Root>
            <Field.Label>{t("calendar-events.field-color")}</Field.Label>
            <div className="flex flex-wrap items-center gap-2" role="group" aria-label={t("calendar-events.field-color")}>
              <button
                type="button"
                aria-label={t("calendar-events.color-default")}
                aria-pressed={color === ""}
                onClick={() => setColor("")}
                className={`mu-focus size-6 rounded-mu-full border-2 ${color === "" ? "border-mu-text" : "border-transparent"} bg-mu-surface`}
              />
              {EVENT_COLORS.map((swatch) => (
                <button
                  key={swatch}
                  type="button"
                  aria-label={t(COLOR_LABEL_KEY[swatch])}
                  aria-pressed={color === swatch}
                  onClick={() => setColor(swatch)}
                  style={{ backgroundColor: swatch }}
                  className={`mu-focus size-6 rounded-mu-full ${color === swatch ? "border-2 border-mu-text" : "border-2 border-transparent"}`}
                />
              ))}
            </div>
          </Field.Root>
          <Dialog.Footer>
            {isEditing && onDelete && (
              <Button variant="ghost" type="button" className="me-auto" icon={<Trash2Icon />} onClick={onDelete}>
                {t("common.delete")}
              </Button>
            )}
            <Dialog.Close render={<Button variant="ghost" type="button" />}>{t("common.cancel")}</Dialog.Close>
            <Button variant="primary" type="submit" loading={saving} loadingLabel={t("common.save")}>
              {isEditing ? t("common.save") : t("common.create")}
            </Button>
          </Dialog.Footer>
        </form>
      </Dialog.Popup>
    </Dialog.Root>
  );
};

export default EventEditorDialog;
