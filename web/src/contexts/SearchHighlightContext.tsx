import { createContext, type ReactNode, useContext } from "react";
import type { SearchHighlight } from "@/lib/search";

/**
 * A page's own search, for surfaces that are not narrowed by collection filters. The
 * results page sets it so memo bodies paint its phrase or pattern; everywhere else the
 * active collection filters supply the highlight. `undefined` means "use the filters".
 */
const SearchHighlightContext = createContext<SearchHighlight | undefined>(undefined);

export const SearchHighlightProvider = ({ value, children }: { value: SearchHighlight | undefined; children: ReactNode }) => (
  <SearchHighlightContext.Provider value={value}>{children}</SearchHighlightContext.Provider>
);

export const useSearchHighlightOverride = (): SearchHighlight | undefined => useContext(SearchHighlightContext);
