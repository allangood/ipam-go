import { useEffect, useRef, useState } from "react";

/** What to focus later: the focused element, or for a menu item (gone by then) the button of its menu. */
function focusOrigin(): HTMLElement | null {
  const el = document.activeElement;
  const button = el?.closest("[role=menu]")?.getAttribute("aria-labelledby");
  return (button ? document.getElementById(button) : el) as HTMLElement | null;
}

/**
 * Gives focus back when a window closes. Put it before a Modal or Drawer that is mounted only while open:
 * Mantine returns focus only when `opened` changes, which never happens there.
 */
export function ReturnFocus() {
  const [origin] = useState(focusOrigin); // read while rendering, before the window takes focus
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      queueMicrotask(() => {
        const now = document.activeElement;
        if (mounted.current || (now && now !== document.body)) return; // something else has focus already
        origin?.focus({ preventScroll: true });
        if (document.activeElement && document.activeElement !== document.body) return;
        // The origin is gone or disabled: stay in the window below, if there is one.
        [...document.querySelectorAll<HTMLElement>("[role=dialog]")].at(-1)?.focus({ preventScroll: true });
      });
    };
  }, [origin]);
  return null;
}
