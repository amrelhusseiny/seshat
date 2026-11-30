import { Tooltip } from "@usememos/ui";
import { isEqual } from "lodash-es";
import { ListTodoIcon, ZapIcon } from "lucide-react";
import { type RefObject, useEffect, useId, useState } from "react";
import { useOverflowTitle } from "@/hooks/useOverflowTitle";
import { MAX_MEMO_SUGGESTIONS, type MemoSuggestion, type SuggestionItem } from "@/lib/memo-suggestions";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/utils/i18n";
import { getAssignableVisibilityOptions, getVisibilityOption } from "@/utils/memo";
import { useEditorContext, useEditorSelector } from "../state";
import type { EditorController } from "../types/editorController";

/** Shared UI for all suggestion kinds. Payloads and application belong to the caller. */
export function SuggestionsBar({
  suggestions,
  disabled,
  onAccept,
}: {
  suggestions: readonly SuggestionItem[];
  disabled: boolean;
  onAccept: (id: string) => void;
}) {
  const t = useTranslate();
  const labelId = useId();
  if (!suggestions.length) return null;
  return (
    <div role="group" aria-labelledby={labelId} className="flex w-full items-start gap-2 mu-caption">
      <span id={labelId} className="inline-flex h-6 shrink-0 items-center gap-1.5 text-mu-text-secondary">
        <ZapIcon className="mu-icon-sm" aria-hidden />
        {t("editor.suggestions")}
      </span>
      <div className="flex min-w-0 flex-1 flex-wrap gap-1.5">
        {suggestions.map((suggestion) => (
          <SuggestionButton key={suggestion.id} suggestion={suggestion} disabled={disabled} onAccept={onAccept} />
        ))}
      </div>
    </div>
  );
}

function SuggestionButton({
  suggestion,
  disabled,
  onAccept,
}: {
  suggestion: SuggestionItem;
  disabled: boolean;
  onAccept: (id: string) => void;
}) {
  const { ref, title } = useOverflowTitle<HTMLSpanElement>(suggestion.label);
  const isPath = suggestion.label.startsWith("#") && suggestion.label.includes("/");
  return (
    <Tooltip.Root disabled={!title}>
      <Tooltip.Trigger
        render={
          // A raw button, not the package Button: the dashed outline marks an offer rather than an action already taken.
          <button
            type="button"
            disabled={disabled}
            aria-label={suggestion.accessibleLabel ?? suggestion.label}
            className={cn(
              "inline-flex min-h-6 max-w-full cursor-pointer touch-manipulation select-none items-center gap-1 rounded-mu-md border border-dashed border-mu-text-secondary/45 mu-caption text-mu-text-secondary transition-colors hover:bg-mu-hover hover:text-mu-text active:bg-mu-hover active:text-mu-text disabled:cursor-not-allowed disabled:opacity-45 mu-focus focus-visible:border-solid focus-visible:border-mu-focus",
              suggestion.icon ? "ps-[3px] pe-[5px]" : "px-[5px]",
            )}
            onClick={() => onAccept(suggestion.id)}
          >
            {suggestion.icon && <suggestion.icon className="mu-icon-xs shrink-0" aria-hidden />}
            <span
              ref={ref}
              dir={isPath ? "rtl" : undefined}
              className="block min-w-0 truncate [@media(pointer:coarse)]:whitespace-normal [@media(pointer:coarse)]:wrap-anywhere"
            >
              <bdi>{suggestion.label}</bdi>
            </span>
          </button>
        }
      />
      {title && <Tooltip.Popup className="max-w-[min(24rem,90vw)] wrap-anywhere">{title}</Tooltip.Popup>}
    </Tooltip.Root>
  );
}

/** Coordinates draft eligibility and acceptance; each kind owns its application. */
export function EditorSuggestions({
  suggestions,
  controllerRef,
  space,
}: {
  suggestions: readonly MemoSuggestion[];
  controllerRef: RefObject<EditorController | null>;
  space?: string;
}) {
  const t = useTranslate();
  const { actions, dispatch } = useEditorContext();
  const content = useEditorSelector((state) => state.content);
  const acceptedIds = useEditorSelector((state) => state.acceptedSuggestionIds);
  const isSaving = useEditorSelector((state) => state.ui.isLoading.saving);
  const visibility = useEditorSelector((state) => state.metadata.visibility);
  const [tags, setTags] = useState<string[]>([]);
  const [hasChecklist, setHasChecklist] = useState(false);
  const needsTags = suggestions.some((suggestion) => suggestion.kind === "tag");
  const needsChecklist = suggestions.some((suggestion) => suggestion.kind === "checklist");
  // Read after the editor has applied restored/external content in its own effect.
  // The document scans only pay off when a tag or checklist suggestion exists.
  useEffect(() => {
    const controller = controllerRef.current;
    if ((!needsTags && !needsChecklist) || !controller || controller.getMarkdown() !== content) return;
    if (needsTags) {
      const next = controller.getTags();
      setTags((prev) => (isEqual(prev, next) ? prev : next));
    }
    if (needsChecklist) setHasChecklist(controller.hasChecklist());
  }, [content, controllerRef, needsTags, needsChecklist]);

  if (!content.trim()) return null;

  const visibilityOptions = getAssignableVisibilityOptions({ hasSpacePlacement: Boolean(space), current: visibility });
  const isOpen = (suggestion: MemoSuggestion) => {
    if (acceptedIds.includes(suggestion.id)) return false;
    switch (suggestion.kind) {
      case "tag":
        return !tags.includes(suggestion.tag);
      case "checklist":
        return !hasChecklist;
      case "visibility":
        return suggestion.visibility !== visibility && visibilityOptions.some((option) => option.value === suggestion.visibility);
    }
  };
  const visible = suggestions
    .filter(isOpen)
    .slice(0, MAX_MEMO_SUGGESTIONS)
    .map((suggestion): MemoSuggestion & SuggestionItem => {
      switch (suggestion.kind) {
        case "tag": {
          const label = `#${suggestion.tag}`;
          return { ...suggestion, label, accessibleLabel: `${t("common.add")} ${label}` };
        }
        case "checklist":
          return { ...suggestion, label: t("editor.format.task-list"), icon: ListTodoIcon };
        case "visibility": {
          const option = getVisibilityOption(suggestion.visibility)!;
          return { ...suggestion, label: t("editor.set-visibility", { visibility: t(option.labelKey) }), icon: option.icon };
        }
      }
    });

  const accept = (id: string) => {
    const suggestion = visible.find((item) => item.id === id);
    const controller = controllerRef.current;
    if (!suggestion || !controller) return;
    let applied = false;
    switch (suggestion.kind) {
      case "tag":
        applied = controller.insertTag(suggestion.tag);
        break;
      case "checklist": {
        if (controller.hasChecklist()) return;
        applied = controller.toggleTaskList();
        controller.focus();
        break;
      }
      case "visibility":
        // Assignability was checked when the chip was rendered from the same state.
        dispatch(actions.setMetadata({ visibility: suggestion.visibility }));
        controller.focus();
        applied = true;
        break;
    }
    if (applied) dispatch(actions.acceptSuggestion(suggestion.id));
  };

  return <SuggestionsBar suggestions={visible} disabled={isSaving} onAccept={accept} />;
}
