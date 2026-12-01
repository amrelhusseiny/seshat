import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Button, Menu, Spinner, Tooltip } from "@usememos/ui";
import { uniqBy } from "lodash-es";
import {
  CalendarPlusIcon,
  CodeXmlIcon,
  ImageIcon,
  LinkIcon,
  ListChecksIcon,
  MapPinIcon,
  Maximize2Icon,
  MicIcon,
  PaletteIcon,
  PaperclipIcon,
  PlusIcon,
} from "lucide-react";
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { LinkMemoDialog, LocationDialog } from "@/components/MemoMetadata";
import type { MapPoint } from "@/components/map/types";
import { useReverseGeocoding } from "@/components/map/useReverseGeocoding";
import { useDebouncedEffect } from "@/hooks";
import useCurrentUser from "@/hooks/useCurrentUser";
import i18n from "@/i18n";
import { ROUTES } from "@/router/routes";
import type { CalendarEvent } from "@/types/proto/api/calendar_service_pb";
import type { MemoRelation } from "@/types/proto/api/memo_service_pb";
import type { Task } from "@/types/proto/api/task_service_pb";
import { useTranslate } from "@/utils/i18n";
import { useFileUpload, useLinkMemo, useLocation } from "../hooks";
import { useEditorContext, useEditorSelector } from "../state";
import type { InsertMenuProps } from "../types";
import type { LocalFile } from "../types/attachment";
import { type DraftTemplate, formatEventWindow, formatMoment, isoDay, linkText, readDraftTemplate } from "../utils/draftTemplate";

// The task and event forms are shared with their own pages, and only a click opens one:
// the composer loads them when asked, not with every editing session.
const TaskEditorDialog = lazy(() => import("@/components/Tasks/TaskEditorDialog"));
const EventEditorDialog = lazy(() => import("@/components/EventCalendar/EventEditorDialog"));

/** The event form's first suggestion: the next full hour, lasting one hour. */
const nextHour = (): Date => {
  const date = new Date();
  date.setMinutes(0, 0, 0);
  date.setHours(date.getHours() + 1);
  return date;
};

/** A form's record, or the kind of form to open, seeded from the memo being written. */
type CreateKind = "task" | "event";

const InsertMenu = (props: InsertMenuProps) => {
  const t = useTranslate();
  const { actions, dispatch, getState } = useEditorContext();
  const relations = useEditorSelector((s) => s.metadata.relations);
  const currentUser = useCurrentUser();
  const { location: initialLocation, onLocationChange, viewToggles, sourceMode, isUploading: isUploadingProp } = props;

  const [linkDialogOpen, setLinkDialogOpen] = useState(false);
  const [locationDialogOpen, setLocationDialogOpen] = useState(false);
  const [createKind, setCreateKind] = useState<CreateKind | null>(null);
  const [createSeed, setCreateSeed] = useState<DraftTemplate>({ title: "", description: "", tags: [] });
  // The event form suggests the next full hour; its cache range is that day, kept stable while open.
  const [eventDefaults, setEventDefaults] = useState(() => {
    const start = nextHour();
    const dayStart = new Date(start);
    dayStart.setHours(0, 0, 0, 0);
    return {
      start,
      end: new Date(start.getTime() + 60 * 60 * 1000),
      rangeStart: dayStart,
      rangeEnd: new Date(dayStart.getTime() + 24 * 60 * 60 * 1000),
    };
  });
  const inlineImageInputRef = useRef<HTMLInputElement>(null);

  const { fileInputRef, selectingFlag, handleFileInputChange, handleUploadClick } = useFileUpload((newFiles: LocalFile[]) => {
    if (getState().ui.isLoading.saving) return;
    newFiles.forEach((file) => dispatch(actions.addLocalFile(file)));
  });

  const linkMemo = useLinkMemo({
    isOpen: linkDialogOpen,
    currentMemoName: props.memoName,
    existingRelations: relations,
    onAddRelation: (relation: MemoRelation) => {
      dispatch(actions.setMetadata({ relations: uniqBy([...relations, relation], (r) => r.relatedMemo?.name) }));
      setLinkDialogOpen(false);
    },
  });

  const location = useLocation(props.location);
  const {
    state: locationState,
    locationInitialized,
    handlePositionChange: handleLocationPositionChange,
    getLocation,
    reset: locationReset,
    updateCoordinate,
    setPlaceholder,
  } = location;

  const [debouncedPosition, setDebouncedPosition] = useState<MapPoint | undefined>(undefined);

  useDebouncedEffect(
    () => {
      setDebouncedPosition(locationState.position);
    },
    1000,
    [locationState.position],
  );

  const { data: displayName } = useReverseGeocoding(debouncedPosition?.lat, debouncedPosition?.lng);

  useEffect(() => {
    if (displayName) {
      setPlaceholder(displayName);
    }
  }, [displayName, setPlaceholder]);

  const isUploading = selectingFlag || isUploadingProp;
  const insertionDisabled = isUploading || props.isSaving;

  const handleOpenLinkDialog = useCallback(() => {
    setLinkDialogOpen(true);
  }, []);

  const handleLocationClick = useCallback(() => {
    setLocationDialogOpen(true);
    if (!initialLocation && !locationInitialized) {
      if (navigator.geolocation) {
        navigator.geolocation.getCurrentPosition(
          (position) => {
            handleLocationPositionChange({ lat: position.coords.latitude, lng: position.coords.longitude });
          },
          (error) => {
            console.error("Geolocation error:", error);
          },
        );
      }
    }
  }, [initialLocation, locationInitialized, handleLocationPositionChange]);

  const handleLocationConfirm = useCallback(() => {
    const newLocation = getLocation();
    if (newLocation) {
      onLocationChange(newLocation);
      setLocationDialogOpen(false);
    }
  }, [getLocation, onLocationChange]);

  const handleLocationCancel = useCallback(() => {
    locationReset();
    setLocationDialogOpen(false);
  }, [locationReset]);

  const handleAttachmentUploadClick = useCallback(() => {
    if (getState().ui.isLoading.saving) return;
    handleUploadClick();
  }, [getState, handleUploadClick]);

  const handleInlineImageUploadClick = useCallback(() => {
    if (getState().ui.isLoading.saving) return;
    inlineImageInputRef.current?.click();
  }, [getState]);

  const handleInlineImageInputChange = useCallback(
    (event: React.ChangeEvent<HTMLInputElement>) => {
      const files = Array.from(event.target.files ?? []);
      if (files.length > 0) props.onInsertImages(files);
      event.target.value = "";
    },
    [props.onInsertImages],
  );

  // A task or event takes its name, notes and tags from the memo being written, so it can be
  // created without leaving the composer. The memo then keeps a link to what was created;
  // the draft itself is only read, never rewritten.
  const openCreate = useCallback(
    (kind: CreateKind) => {
      setCreateSeed(readDraftTemplate(getState().content));
      if (kind === "event") {
        const start = nextHour();
        const dayStart = new Date(start);
        dayStart.setHours(0, 0, 0, 0);
        setEventDefaults({
          start,
          end: new Date(start.getTime() + 60 * 60 * 1000),
          rangeStart: dayStart,
          rangeEnd: new Date(dayStart.getTime() + 24 * 60 * 60 * 1000),
        });
      }
      setCreateKind(kind);
    },
    [getState],
  );

  const handleTaskCreated = (task: Task) => {
    const due = task.dueTime ? timestampDate(task.dueTime) : undefined;
    const when = due ? ` · ${formatMoment(due, i18n.language)}` : "";
    props.onInsertMarkdown?.(`${t("tasks.created")}: [${linkText(task.title)}](${ROUTES.TASKS})${when}`);
  };

  const handleEventCreated = (event: CalendarEvent) => {
    const start = event.startTime ? timestampDate(event.startTime) : new Date();
    const end = event.endTime ? timestampDate(event.endTime) : start;
    const when = formatEventWindow(start, end, i18n.language, event.allDay);
    props.onInsertMarkdown?.(
      `${t("calendar-events.created")}: [${linkText(event.title)}](${ROUTES.CALENDAR}?date=${isoDay(start)}) · ${when}`,
    );
  };

  // Insert actions (add content).
  const insertItems = [
    { key: "attachment", label: t("editor.insert-menu.add-attachment"), icon: PaperclipIcon, onClick: handleAttachmentUploadClick },
    { key: "inline-image", label: t("editor.insert-menu.insert-image"), icon: ImageIcon, onClick: handleInlineImageUploadClick },
    ...(props.onDrawingClick
      ? [{ key: "drawing", label: t("editor.insert-menu.drawing"), icon: PaletteIcon, onClick: props.onDrawingClick }]
      : []),
    { key: "audio", label: t("editor.audio-recorder.trigger"), icon: MicIcon, onClick: props.onAudioRecorderClick },
    { key: "link", label: t("editor.insert-menu.link-memo"), icon: LinkIcon, onClick: handleOpenLinkDialog },
    { key: "location", label: t("editor.insert-menu.add-location"), icon: MapPinIcon, onClick: handleLocationClick },
    { key: "task", label: t("tasks.new"), icon: ListChecksIcon, onClick: () => openCreate("task") },
    { key: "event", label: t("calendar-events.new"), icon: CalendarPlusIcon, onClick: () => openCreate("event") },
  ];

  return (
    <>
      <Menu.Root modal={false}>
        <Tooltip.Root>
          <Tooltip.Trigger
            render={
              <Menu.Trigger
                render={
                  <Button
                    variant="neutral"
                    size="md"
                    disabled={insertionDisabled}
                    aria-label={t("common.add")}
                    icon={isUploading ? <Spinner label={t("editor.blocks.loading")} /> : <PlusIcon />}
                  />
                }
              />
            }
          />
          <Tooltip.Popup>{t("common.add")}</Tooltip.Popup>
        </Tooltip.Root>
        <Menu.Popup align="start">
          {insertItems.map((item) => (
            <Menu.Item key={item.key} onClick={item.onClick} disabled={props.isSaving} icon={<item.icon />}>
              {item.label}
            </Menu.Item>
          ))}
          {/* How the composer presents itself. Focus mode is absent when a host owns the
              editor's presentation; Markdown mode (the editor's source mode) only changes how
              the text is edited, so every composer has it. Checked while on.
              The code glyph says this mode shows the markup. */}
          <Menu.Separator />
          {viewToggles && (
            <Menu.Item onClick={viewToggles.onToggleFocusMode} icon={<Maximize2Icon />}>
              {t("editor.focus-mode")}
            </Menu.Item>
          )}
          <Menu.CheckboxItem checked={sourceMode.isSourceMode} onCheckedChange={sourceMode.onToggle} closeOnClick icon={<CodeXmlIcon />}>
            {t("editor.markdown-mode")}
          </Menu.CheckboxItem>
        </Menu.Popup>
      </Menu.Root>

      {/* Hidden file input */}
      <input
        className="hidden"
        ref={fileInputRef}
        disabled={insertionDisabled}
        onChange={handleFileInputChange}
        type="file"
        multiple={true}
        accept=""
      />

      <input
        className="hidden"
        ref={inlineImageInputRef}
        disabled={insertionDisabled}
        onChange={handleInlineImageInputChange}
        type="file"
        multiple={true}
        accept="image/*"
      />

      <LinkMemoDialog
        open={linkDialogOpen}
        onOpenChange={setLinkDialogOpen}
        searchText={linkMemo.searchText}
        onSearchChange={linkMemo.setSearchText}
        filteredMemos={linkMemo.filteredMemos}
        isFetching={linkMemo.isFetching}
        onSelectMemo={linkMemo.addMemoRelation}
        isAlreadyLinked={linkMemo.isAlreadyLinked}
      />

      <LocationDialog
        open={locationDialogOpen}
        onOpenChange={setLocationDialogOpen}
        state={locationState}
        onPositionChange={handleLocationPositionChange}
        onUpdateCoordinate={updateCoordinate}
        onPlaceholderChange={setPlaceholder}
        onCancel={handleLocationCancel}
        onConfirm={handleLocationConfirm}
      />

      {createKind === "task" && (
        <Suspense fallback={null}>
          <TaskEditorDialog
            open
            onOpenChange={(open) => !open && setCreateKind(null)}
            viewerName={currentUser?.name}
            initialTitle={createSeed.title}
            initialDescription={createSeed.description}
            initialTags={createSeed.tags}
            onCreated={handleTaskCreated}
          />
        </Suspense>
      )}

      {createKind === "event" && (
        <Suspense fallback={null}>
          <EventEditorDialog
            open
            onOpenChange={(open) => !open && setCreateKind(null)}
            viewerName={currentUser?.name}
            initialTitle={createSeed.title}
            initialDescription={createSeed.description}
            defaultStart={eventDefaults.start}
            defaultEnd={eventDefaults.end}
            rangeStart={eventDefaults.rangeStart}
            rangeEnd={eventDefaults.rangeEnd}
            onCreated={handleEventCreated}
          />
        </Suspense>
      )}
    </>
  );
};

export default InsertMenu;
