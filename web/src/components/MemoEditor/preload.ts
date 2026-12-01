import { lazyWithReload } from "@/utils/lazy";

/**
 * The editing session's code loader, kept apart from the editor component so a
 * host that only wants to prepare it (the router, the global composer) does not
 * pull the editor into the page it is loading.
 */
type EditSessionComponent = typeof import("./edit/EditSession").EditSession;

let loadedEditSession: EditSessionComponent | undefined;

export const loadEditSession = () =>
  import("./edit/EditSession").then((module) => {
    loadedEditSession = module.EditSession;
    return { default: module.EditSession };
  });

export const editSessionComponent = () => loadedEditSession;

export const LazyEditSession = lazyWithReload(loadEditSession);

/** Loads the editing session's code ahead of time, for a host that is about to open an editor. */
export const preloadMemoEditing = (): Promise<void> =>
  loadEditSession().then(
    () => undefined,
    () => undefined,
  );
