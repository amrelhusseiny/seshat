import { Button, Dialog, Tooltip } from "@usememos/ui";
import { ScanIcon, XIcon, ZoomInIcon, ZoomOutIcon } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { MERMAID_VIEW_EVENT, type MermaidDiagramPayload } from "@/lib/mermaid-diagram";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/utils/i18n";

const MIN_ZOOM = 0.1;
const MAX_ZOOM = 8;
const FIT_PADDING = 32;
// A fit above this fills the screen with a small diagram's letters, which reads as a poster.
const MAX_FIT_ZOOM = 2;
const ZOOM_STEP = 1.25;
const WHEEL_SENSITIVITY = 0.0015;
const FIT_EPSILON = 0.005;

const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));

interface DiagramSize {
  width: number;
  height: number;
}

interface Transform {
  scale: number;
  x: number;
  y: number;
}

interface PinchGesture {
  distance: number;
  scale: number;
  centerX: number;
  centerY: number;
  midpointX: number;
  midpointY: number;
  panX: number;
  panY: number;
}

const distanceBetween = (first: { x: number; y: number }, second: { x: number; y: number }) =>
  Math.hypot(first.x - second.x, first.y - second.y);

/** The diagram's own coordinate box: Pele writes a viewBox, with width and height as the fallback. */
const readDiagramSize = (svg: string): DiagramSize => {
  if (typeof DOMParser === "undefined") {
    return { width: 800, height: 600 };
  }
  const root = new DOMParser().parseFromString(svg, "image/svg+xml").documentElement;
  const viewBox = root
    .getAttribute("viewBox")
    ?.trim()
    .split(/[\s,]+/)
    .map(Number);
  if (viewBox?.length === 4 && viewBox.every(Number.isFinite) && viewBox[2] > 0 && viewBox[3] > 0) {
    return { width: viewBox[2], height: viewBox[3] };
  }
  const width = Number.parseFloat(root.getAttribute("width") ?? "");
  const height = Number.parseFloat(root.getAttribute("height") ?? "");
  return {
    width: Number.isFinite(width) && width > 0 ? width : 800,
    height: Number.isFinite(height) && height > 0 ? height : 600,
  };
};

interface MermaidCanvasProps {
  svg: string;
}

/**
 * The diagram at full screen over a quiet dot grid. It opens fitted to the window; the
 * wheel, a pinch or the keys zoom about the pointer, dragging moves it, and the bar
 * returns to fit or to the diagram's own size.
 */
const MermaidCanvas = ({ svg }: MermaidCanvasProps) => {
  const t = useTranslate();
  const size = useMemo(() => readDiagramSize(svg), [svg]);
  const surfaceRef = useRef<HTMLDivElement>(null);
  const pointersRef = useRef(new Map<number, { x: number; y: number }>());
  const dragRef = useRef<{ pointerId: number; startX: number; startY: number; originX: number; originY: number } | null>(null);
  const pinchRef = useRef<PinchGesture | null>(null);
  const [transform, setTransform] = useState<Transform>({ scale: 1, x: 0, y: 0 });
  // While the view keeps itself fitted, resizing the window refits; any gesture hands control back.
  const [fitted, setFitted] = useState(true);
  const [interacting, setInteracting] = useState(false);

  const fitScale = useCallback(() => {
    const surface = surfaceRef.current;
    if (!surface) {
      return 1;
    }
    const scale = Math.min(
      (surface.clientWidth - FIT_PADDING * 2) / size.width,
      (surface.clientHeight - FIT_PADDING * 2) / size.height,
      MAX_FIT_ZOOM,
    );
    return clamp(Number.isFinite(scale) && scale > 0 ? scale : 1, MIN_ZOOM, MAX_ZOOM);
  }, [size]);

  const clampPan = useCallback(
    (pan: { x: number; y: number }, scale: number) => {
      const surface = surfaceRef.current;
      if (!surface) {
        return pan;
      }
      const maxX = Math.max(0, (size.width * scale - surface.clientWidth) / 2);
      const maxY = Math.max(0, (size.height * scale - surface.clientHeight) / 2);
      return { x: clamp(pan.x, -maxX, maxX), y: clamp(pan.y, -maxY, maxY) };
    },
    [size],
  );

  const fit = useCallback(() => {
    setTransform({ scale: fitScale(), x: 0, y: 0 });
    setFitted(true);
  }, [fitScale]);

  useLayoutEffect(() => {
    fit();
  }, [fit]);

  useEffect(() => {
    const surface = surfaceRef.current;
    if (!surface) {
      return;
    }
    const observer = new ResizeObserver(() => {
      if (fitted) {
        fit();
      }
    });
    observer.observe(surface);
    return () => observer.disconnect();
  }, [fit, fitted]);

  const zoomAt = useCallback(
    (factor: number, clientX: number, clientY: number) => {
      const rect = surfaceRef.current?.getBoundingClientRect();
      setTransform((current) => {
        const scale = clamp(current.scale * factor, MIN_ZOOM, MAX_ZOOM);
        if (scale === current.scale) {
          return current;
        }
        if (!rect) {
          return { ...current, scale };
        }
        // Keep the point under the pointer still: the offset it gains is the offset the zoom takes.
        const pointerX = clientX - (rect.left + rect.width / 2);
        const pointerY = clientY - (rect.top + rect.height / 2);
        const ratio = scale / current.scale;
        return {
          scale,
          ...clampPan(
            {
              x: pointerX - (pointerX - current.x) * ratio,
              y: pointerY - (pointerY - current.y) * ratio,
            },
            scale,
          ),
        };
      });
      setFitted(false);
    },
    [clampPan],
  );

  const zoomFromCenter = useCallback(
    (factor: number) => {
      const rect = surfaceRef.current?.getBoundingClientRect();
      if (!rect) {
        return;
      }
      zoomAt(factor, rect.left + rect.width / 2, rect.top + rect.height / 2);
    },
    [zoomAt],
  );

  // React's wheel listener is passive, so a native one is the only way to keep the page still.
  useEffect(() => {
    const surface = surfaceRef.current;
    if (!surface) {
      return;
    }
    const handleWheel = (event: WheelEvent) => {
      event.preventDefault();
      const factor = clamp(Math.exp(-event.deltaY * WHEEL_SENSITIVITY), 0.5, 2);
      zoomAt(factor, event.clientX, event.clientY);
    };
    surface.addEventListener("wheel", handleWheel, { passive: false });
    return () => surface.removeEventListener("wheel", handleWheel);
  }, [zoomAt]);

  const beginPinch = () => {
    const [first, second] = [...pointersRef.current.values()];
    if (!first || !second) {
      return;
    }
    const rect = surfaceRef.current?.getBoundingClientRect();
    const centerX = rect ? rect.left + rect.width / 2 : 0;
    const centerY = rect ? rect.top + rect.height / 2 : 0;
    pinchRef.current = {
      distance: distanceBetween(first, second),
      scale: transform.scale,
      centerX,
      centerY,
      midpointX: (first.x + second.x) / 2 - centerX,
      midpointY: (first.y + second.y) / 2 - centerY,
      panX: transform.x,
      panY: transform.y,
    };
    dragRef.current = null;
    setInteracting(true);
    setFitted(false);
  };

  const updatePinch = () => {
    const pinch = pinchRef.current;
    const [first, second] = [...pointersRef.current.values()];
    if (!pinch || !first || !second || pinch.distance === 0) {
      return;
    }
    const scale = clamp(pinch.scale * (distanceBetween(first, second) / pinch.distance), MIN_ZOOM, MAX_ZOOM);
    const ratio = scale / pinch.scale;
    const midpointX = (first.x + second.x) / 2 - pinch.centerX;
    const midpointY = (first.y + second.y) / 2 - pinch.centerY;
    setTransform({
      scale,
      ...clampPan(
        {
          x: midpointX - (pinch.midpointX - pinch.panX) * ratio,
          y: midpointY - (pinch.midpointY - pinch.panY) * ratio,
        },
        scale,
      ),
    });
  };

  const handlePointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) {
      return;
    }
    event.currentTarget.setPointerCapture(event.pointerId);
    pointersRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
    setInteracting(true);
    if (pointersRef.current.size >= 2) {
      beginPinch();
      return;
    }
    dragRef.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      originX: transform.x,
      originY: transform.y,
    };
  };

  const handlePointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!pointersRef.current.has(event.pointerId)) {
      return;
    }
    pointersRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
    if (pointersRef.current.size >= 2 && pinchRef.current) {
      updatePinch();
      return;
    }
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) {
      return;
    }
    const x = drag.originX + event.clientX - drag.startX;
    const y = drag.originY + event.clientY - drag.startY;
    if (Math.abs(x - drag.originX) > 2 || Math.abs(y - drag.originY) > 2) {
      setFitted(false);
    }
    setTransform((current) => ({ ...current, ...clampPan({ x, y }, current.scale) }));
  };

  const handlePointerEnd = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!pointersRef.current.has(event.pointerId)) {
      return;
    }
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    pointersRef.current.delete(event.pointerId);
    if (pointersRef.current.size < 2) {
      pinchRef.current = null;
    }
    const [remainingId, remaining] = [...pointersRef.current.entries()][0] ?? [];
    if (remainingId !== undefined && remaining) {
      // A pinch that loses a finger becomes a drag from where the remaining finger is now.
      dragRef.current = {
        pointerId: remainingId,
        startX: remaining.x,
        startY: remaining.y,
        originX: transform.x,
        originY: transform.y,
      };
      return;
    }
    dragRef.current = null;
    setInteracting(false);
  };

  const resetToActualSize = () => {
    setTransform({ scale: 1, x: 0, y: 0 });
    setFitted(false);
  };

  const handleDoubleClick = () => {
    if (Math.abs(transform.scale - fitScale()) <= FIT_EPSILON) {
      resetToActualSize();
    } else {
      fit();
    }
  };

  const handleKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.metaKey || event.ctrlKey || event.altKey) {
      return;
    }
    if (event.key === "+" || event.key === "=") {
      event.preventDefault();
      zoomFromCenter(ZOOM_STEP);
    } else if (event.key === "-" || event.key === "_") {
      event.preventDefault();
      zoomFromCenter(1 / ZOOM_STEP);
    } else if (event.key === "0") {
      event.preventDefault();
      fit();
    } else if (event.key === "1") {
      event.preventDefault();
      resetToActualSize();
    }
  };

  const zoomPercent = Math.round(transform.scale * 100);

  return (
    <div className="relative flex h-full w-full flex-col bg-mu-canvas text-mu-text">
      <header className="flex shrink-0 items-start justify-between gap-3 border-b border-mu-line/60 px-3 py-2 sm:px-4">
        <div className="min-w-0">
          <Dialog.Title className="truncate mu-label">{t("mermaid.title")}</Dialog.Title>
          <Dialog.Description className="mt-0.5 truncate mu-caption text-mu-text-secondary">{t("mermaid.hint")}</Dialog.Description>
        </div>
        <Dialog.Close render={<Button variant="ghost" aria-label={t("common.close")} icon={<XIcon />} />} />
      </header>

      <div className="min-h-0 flex-1 px-3 pb-20 pt-4 sm:px-6 sm:pb-24">
        <div
          ref={surfaceRef}
          role="group"
          aria-label={t("mermaid.title")}
          tabIndex={0}
          className={cn(
            "mermaid-surface relative flex h-full w-full touch-none select-none items-center justify-center overflow-hidden rounded-mu-lg border border-mu-line/60 mu-focus",
            interacting ? "cursor-grabbing" : "cursor-grab",
          )}
          onDoubleClick={handleDoubleClick}
          onKeyDown={handleKeyDown}
          onPointerDown={handlePointerDown}
          onPointerMove={handlePointerMove}
          onPointerUp={handlePointerEnd}
          onPointerCancel={handlePointerEnd}
        >
          <div
            className="mermaid-stage relative shrink-0"
            style={{
              width: size.width,
              height: size.height,
              transform: `translate3d(${transform.x}px, ${transform.y}px, 0) scale(${transform.scale})`,
              transformOrigin: "center center",
            }}
            // Pele's SVG is sanitized diagram output, not arbitrary memo HTML; it is the reason this view exists.
            dangerouslySetInnerHTML={{ __html: svg }}
          />
        </div>
      </div>

      <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 flex justify-center px-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-6">
        <div className="pointer-events-auto flex items-center gap-1 rounded-full border border-mu-line bg-mu-surface px-2 py-1">
          <Tooltip.Root>
            <Tooltip.Trigger
              render={
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label={t("mermaid.zoom-out")}
                  onClick={() => zoomFromCenter(1 / ZOOM_STEP)}
                  disabled={transform.scale <= MIN_ZOOM}
                  icon={<ZoomOutIcon />}
                />
              }
            />
            <Tooltip.Popup>{t("mermaid.zoom-out")}</Tooltip.Popup>
          </Tooltip.Root>
          <span aria-live="polite" className="min-w-12 px-1 text-center mu-label-sm tabular-nums text-mu-text-secondary">
            {zoomPercent}%
          </span>
          <Tooltip.Root>
            <Tooltip.Trigger
              render={
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label={t("mermaid.zoom-in")}
                  onClick={() => zoomFromCenter(ZOOM_STEP)}
                  disabled={transform.scale >= MAX_ZOOM}
                  icon={<ZoomInIcon />}
                />
              }
            />
            <Tooltip.Popup>{t("mermaid.zoom-in")}</Tooltip.Popup>
          </Tooltip.Root>
          <span aria-hidden="true" className="mx-1 h-5 w-px bg-mu-line" />
          <Button size="sm" variant="ghost" onClick={fit} icon={<ScanIcon />}>
            {t("mermaid.fit")}
          </Button>
          <Tooltip.Root>
            <Tooltip.Trigger
              render={
                <Button size="sm" variant="ghost" aria-label={t("mermaid.actual-size")} onClick={resetToActualSize}>
                  1:1
                </Button>
              }
            />
            <Tooltip.Popup>{t("mermaid.actual-size")}</Tooltip.Popup>
          </Tooltip.Root>
        </div>
      </div>
    </div>
  );
};

/**
 * Opens the diagram a memo rendered in a full-screen reader. It listens for the event the
 * memo's view raises, so every diagram surface gets the same viewer without the editor
 * knowing about the app's overlays.
 */
const MermaidViewer = () => {
  const t = useTranslate();
  const [diagram, setDiagram] = useState<MermaidDiagramPayload | null>(null);

  useEffect(() => {
    const handleOpen = (event: Event) => {
      const detail = (event as CustomEvent<MermaidDiagramPayload>).detail;
      if (!detail?.svg || !detail.source) {
        return;
      }
      setDiagram(detail);
    };
    window.addEventListener(MERMAID_VIEW_EVENT, handleOpen);
    return () => window.removeEventListener(MERMAID_VIEW_EVENT, handleOpen);
  }, []);

  return (
    <Dialog.Root
      open={diagram !== null}
      onOpenChange={(open) => {
        if (!open) {
          setDiagram(null);
        }
      }}
    >
      <Dialog.Popup variant="bare" fullScreen closeLabel={t("common.close")}>
        {diagram && <MermaidCanvas key={diagram.source} svg={diagram.svg} />}
      </Dialog.Popup>
    </Dialog.Root>
  );
};

export default MermaidViewer;
