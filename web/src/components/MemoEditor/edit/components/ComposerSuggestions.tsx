import type { RefObject } from "react";
import { useMemoFilterContextOptional } from "@/contexts/MemoFilterContext";
import { useMemoSuggestions } from "@/hooks/useMemoSuggestions";
import type { MemoSuggestion } from "@/lib/memo-suggestions";
import type { EditorController } from "../types/editorController";
import { EditorSuggestions } from "./EditorSuggestions";

interface ComposerSuggestionsProps {
  /** A list the host already computed; it wins over the browsing context. */
  provided?: readonly MemoSuggestion[];
  controllerRef: RefObject<EditorController | null>;
}

/**
 * A new top-level memo's suggestions. The list follows the page being browsed - the
 * tags its filters name - and is read here, inside the editing session's own chunk, so
 * the shell that hosts the composer does not carry the tag scan and the emoji
 * repertoire behind it. Outside a page that has a browsing context (a composer mounted
 * on its own) there is nothing to suggest.
 */
export const ComposerSuggestions = ({ provided, controllerRef }: ComposerSuggestionsProps) => {
  const browsing = useMemoFilterContextOptional();
  if (provided) return <Suggestions suggestions={provided} controllerRef={controllerRef} />;
  if (!browsing) return null;
  return <BrowsingSuggestions controllerRef={controllerRef} />;
};

const BrowsingSuggestions = ({ controllerRef }: Omit<ComposerSuggestionsProps, "provided">) => {
  const suggestions = useMemoSuggestions();
  return <Suggestions suggestions={suggestions} controllerRef={controllerRef} />;
};

const Suggestions = ({ suggestions, controllerRef }: ComposerSuggestionsProps & { suggestions: readonly MemoSuggestion[] }) =>
  suggestions.length === 0 ? null : <EditorSuggestions suggestions={suggestions} controllerRef={controllerRef} />;
