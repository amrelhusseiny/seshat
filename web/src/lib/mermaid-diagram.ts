import { buttonClasses } from "@usememos/ui";

/** The rendered diagram a memo shows to the full-screen viewer. */
export interface MermaidDiagramPayload {
  readonly source: string;
  readonly svg: string;
}

export const MERMAID_VIEW_EVENT = "memos:open-mermaid-diagram";

/** Opens a rendered diagram in the app's full-screen Mermaid viewer. */
export const openMermaidDiagram = (payload: MermaidDiagramPayload): void => {
  if (typeof window === "undefined") {
    return;
  }
  window.dispatchEvent(new CustomEvent<MermaidDiagramPayload>(MERMAID_VIEW_EVENT, { detail: payload }));
};

/**
 * The DOM a ```mermaid block becomes once Pele has drawn it: the SVG as the card's
 * content, with one quiet key that hands the diagram to the viewer. The editor owns
 * this element, so the key is a native button wearing the package's button classes
 * rather than a React part.
 *
 * The editor inserts a clone of a view's element (it caches views by source), which
 * drops any listener set here. The key's behavior therefore lives in one delegated
 * listener, installed when this module loads. The source travels with the figure as
 * a data attribute, so the clone knows what to open too.
 */
export const buildMermaidFigure = (source: string, svg: string, label: string): HTMLElement => {
  const figure = document.createElement("div");
  figure.className = "mermaid-figure";
  figure.dataset.mermaidDiagram = "";
  figure.dataset.mermaidSource = source;

  const canvas = document.createElement("div");
  canvas.className = "mermaid-canvas";
  // Pele sanitizes diagram text and escapes its own output; the string is SVG it drew from the memo.
  canvas.innerHTML = svg;

  const expand = document.createElement("button");
  expand.type = "button";
  expand.dataset.mermaidExpand = "";
  expand.className = `${buttonClasses({ variant: "ghost", size: "sm" })} mermaid-expand`;
  // The key sits under the diagram, so its icon is built here instead of through React.
  expand.insertAdjacentHTML(
    "afterbegin",
    '<svg class="mu-icon-sm" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round"><path d="M15 3h6v6"/><path d="M9 21H3v-6"/><path d="M21 3l-7 7"/><path d="M3 21l7-7"/></svg>',
  );
  const text = document.createElement("span");
  text.textContent = label;
  expand.append(text);
  expand.setAttribute("aria-label", label);

  figure.append(canvas, expand);
  return figure;
};

/** The key's label: translated when the catalog is ready, English until then. */
export const mermaidExpandLabel = async (): Promise<string> => {
  const key = "common.expand-diagram";
  const fallback = "Expand diagram";
  // Loaded here, not at module scope: diagrams are the only surface that needs it.
  const { default: i18n } = await import("@/i18n");
  if (i18n.t(key) !== key) {
    return i18n.t(key);
  }
  // The first diagram can be drawn before the lazy catalog finishes loading.
  await i18n.loadLanguages([i18n.language || "en"]).catch(() => undefined);
  return i18n.t(key, { defaultValue: fallback });
};

const expandKey = (target: EventTarget | null): HTMLElement | null => {
  if (!(target instanceof Element)) {
    return null;
  }
  return target.closest<HTMLElement>("[data-mermaid-expand]");
};

/**
 * One listener for every diagram key, capture phase so the editor never reads the
 * press as a request to show the block's source. `mousedown` is what the editor
 * listens for to reveal a view.
 */
const installExpandKey = (): void => {
  if (typeof document === "undefined") {
    return;
  }

  document.addEventListener(
    "pointerdown",
    (event) => {
      if (expandKey(event.target)) {
        event.stopPropagation();
      }
    },
    true,
  );

  document.addEventListener(
    "mousedown",
    (event) => {
      if (expandKey(event.target)) {
        event.stopPropagation();
      }
    },
    true,
  );

  document.addEventListener(
    "click",
    (event) => {
      const button = expandKey(event.target);
      if (!button) {
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      const figure = button.closest<HTMLElement>("[data-mermaid-diagram]");
      const source = figure?.dataset.mermaidSource ?? "";
      const svg = figure?.querySelector(".mermaid-canvas svg")?.outerHTML ?? "";
      if (source && svg) {
        openMermaidDiagram({ source, svg });
      }
    },
    true,
  );
};

installExpandKey();
