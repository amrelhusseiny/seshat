import { createContext, type ReactNode, useContext, useMemo } from "react";
import type { Space } from "@/types/proto/api/space_service_pb";

/**
 * Seshat is a single-user notebook. The old Space context represented shared
 * notebooks with members and invitations; it stays as a compatibility shim so
 * the collection components keep one shape while always reading the one
 * notebook.
 */
interface SpaceContextValue {
  spaces: Space[];
  spaceByName: ReadonlyMap<string, Space>;
  duplicateSpaceTitles: ReadonlySet<string>;
  selectedSpace?: Space;
  selectedSpaceName?: string;
  creatorUsername?: string;
  collectionScope: { kind: "all" };
  memoFilter?: string;
  isLoadingSpaces: boolean;
  isSpacesError: boolean;
  isSpaceReady: boolean;
  spaceError: null;
  retrySpace: () => void;
  selectSpace: (space: Space) => void;
}

const NO_SPACES: Space[] = [];
const NO_NAMES: ReadonlySet<string> = new Set();
const NO_SPACE_MAP: ReadonlyMap<string, Space> = new Map();

const EMPTY_VALUE: SpaceContextValue = {
  spaces: NO_SPACES,
  spaceByName: NO_SPACE_MAP,
  duplicateSpaceTitles: NO_NAMES,
  selectedSpace: undefined,
  selectedSpaceName: undefined,
  creatorUsername: undefined,
  collectionScope: { kind: "all" },
  memoFilter: undefined,
  isLoadingSpaces: false,
  isSpacesError: false,
  isSpaceReady: true,
  spaceError: null,
  retrySpace: () => {},
  selectSpace: () => {},
};

const SpaceContext = createContext<SpaceContextValue>(EMPTY_VALUE);

export function SpaceProvider({ children }: { children: ReactNode }) {
  const value = useMemo<SpaceContextValue>(() => EMPTY_VALUE, []);
  return <SpaceContext.Provider value={value}>{children}</SpaceContext.Provider>;
}

export function useSpaceContext() {
  return useContext(SpaceContext);
}
