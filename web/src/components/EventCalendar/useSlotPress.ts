import { useCallback, useEffect, useRef } from "react";

const HOLD_DELAY_MS = 500;
const MOVE_TOLERANCE_PX = 10;

/**
 * Press-and-hold support for calendar time slots. A mouse click or keyboard
 * activation creates at once; a touch or pen tap is ignored so scrolling never
 * creates an event by accident, while holding a slot for half a second does.
 * Moving the pointer more than a few pixels cancels the hold.
 */
export const useSlotPress = (onActivate: () => void) => {
  const timer = useRef<number | undefined>(undefined);
  const origin = useRef<{ x: number; y: number } | undefined>(undefined);
  const pointerType = useRef("mouse");
  const hadPointer = useRef(false);
  const fired = useRef(false);

  const cancel = useCallback(() => {
    if (timer.current !== undefined) {
      window.clearTimeout(timer.current);
      timer.current = undefined;
    }
    origin.current = undefined;
  }, []);

  useEffect(() => cancel, [cancel]);

  const onPointerDown = (event: React.PointerEvent<HTMLButtonElement>) => {
    if (event.pointerType === "mouse" && event.button !== 0) return;
    cancel();
    fired.current = false;
    hadPointer.current = true;
    pointerType.current = event.pointerType || "mouse";
    origin.current = { x: event.clientX, y: event.clientY };
    timer.current = window.setTimeout(() => {
      timer.current = undefined;
      origin.current = undefined;
      fired.current = true;
      onActivate();
    }, HOLD_DELAY_MS);
  };

  const onPointerMove = (event: React.PointerEvent<HTMLButtonElement>) => {
    const start = origin.current;
    if (!start) return;
    if (Math.hypot(event.clientX - start.x, event.clientY - start.y) > MOVE_TOLERANCE_PX) cancel();
  };

  const onClick = (event: React.MouseEvent<HTMLButtonElement>) => {
    const fromPointer = hadPointer.current;
    hadPointer.current = false;
    if (fired.current) {
      fired.current = false;
      event.preventDefault();
      return;
    }
    // A touch or pen tap is reserved for scrolling; creating needs a hold.
    if (fromPointer && (pointerType.current === "touch" || pointerType.current === "pen")) return;
    onActivate();
  };

  return {
    onPointerDown,
    onPointerMove,
    onPointerUp: cancel,
    onPointerCancel: cancel,
    onPointerLeave: cancel,
    onContextMenu: (event: React.MouseEvent<HTMLButtonElement>) => event.preventDefault(),
    onClick,
  };
};
