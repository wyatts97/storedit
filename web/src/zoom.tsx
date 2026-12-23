import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type RefObject } from "react";
import { MagnifyingGlassMinusIcon, MagnifyingGlassPlusIcon } from "./icons.tsx";
import { far, MOST, zoomed, type Near } from "./near.ts";
import { Button } from "./ui.tsx";

export interface Zoom extends Near {
  /** Larger or smaller by this much, around a spot on the screen or else the middle. */
  by: (k: number, at?: { clientX: number; clientY: number }) => void;
  reset: () => void;
  /** Whether two fingers are on it or it is being dragged, when nothing else may listen to them. */
  busy: RefObject<boolean>;
}

interface Options {
  /** The room of the picture on the screen, when that is not the element itself. */
  room?: (el: HTMLElement) => HTMLElement;
  /** The size of the picture when all of it is seen. */
  size: (room: [number, number]) => [number, number];
  /** How far past its edges it may be moved. */
  edge?: number;
  /** Whether dragging here moves the picture. Buttons and sliders never do. */
  drags?: (on: Element, e: PointerEvent) => boolean;
  /** Two fingers take over from whatever one was doing. */
  onTake?: () => void;
}

/** Two fingers or the wheel make a picture larger, and dragging then moves it. what is the picture: with another one it starts anew. */
export function useZoom(el: RefObject<HTMLElement | null>, what: unknown, options: Options): Zoom {
  const [near, setNear] = useState<Near>(far), [of, setOf] = useState(what);
  if (of !== what) { setOf(what); setNear(far); }
  const now = useRef({ near, options }), busy = useRef(false);
  useLayoutEffect(() => { now.current = { near, options }; });
  const [move] = useState(() => (k: number, at?: { clientX: number; clientY: number }, dx = 0, dy = 0) => {
    const { near, options: o } = now.current, box = (o.room?.(el.current!) ?? el.current!).getBoundingClientRect(), room: [number, number] = [box.width, box.height];
    const spot: [number, number] = at ? [at.clientX - box.left - box.width / 2, at.clientY - box.top - box.height / 2] : [0, 0];
    now.current.near = zoomed(near, k, spot, [dx, dy], o.size(room), room, o.edge);
    setNear(now.current.near);
  });

  useEffect(() => {
    const box = el.current!, c = new AbortController(), on = { signal: c.signal, capture: true, passive: false };
    const fingers = new Map<number, { clientX: number; clientY: number }>();
    let from: { x: number; y: number } | null = null, moved = false;
    const middle = () => { const [a, b] = [...fingers.values()]; return { clientX: (a.clientX + b.clientX) / 2, clientY: (a.clientY + b.clientY) / 2, apart: Math.max(20, Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY)) }; };
    box.addEventListener("pointerdown", (e) => {
      if (e.isPrimary) { fingers.clear(); busy.current = false; }
      if (e.pointerType === "mouse" ? e.button : fingers.size > 1) return;
      const t = e.target as Element;
      fingers.set(e.pointerId, e);
      moved = false;
      from = null;
      if (fingers.size === 2) { busy.current = true; now.current.options.onTake?.(); e.stopPropagation(); return; }
      if (now.current.near.z > 1 && !t.closest("button, a, input, [role=slider], [role=menu]") && (now.current.options.drags?.(t, e) ?? true)) {
        from = { x: e.clientX, y: e.clientY };
        if (t.closest(".cropper")) e.stopPropagation();
      }
    }, on);
    // Heard everywhere, as a finger may leave the picture or be held by something on it.
    addEventListener("pointermove", (e) => {
      const was = fingers.get(e.pointerId);
      if (!was) return;
      if (fingers.size === 2) {
        const a = middle();
        fingers.set(e.pointerId, e);
        const b = middle();
        moved = true;
        move(b.apart / a.apart, b, b.clientX - a.clientX, b.clientY - a.clientY);
      } else if (from) {
        if (!busy.current && Math.hypot(e.clientX - from.x, e.clientY - from.y) < 5) { e.stopPropagation(); return; }
        busy.current = moved = true;
        fingers.set(e.pointerId, e);
        move(1, undefined, e.clientX - was.clientX, e.clientY - was.clientY);
      } else { fingers.set(e.pointerId, e); if (!busy.current) return; }
      e.stopPropagation();
    }, on);
    const up = (e: PointerEvent) => {
      if (!fingers.delete(e.pointerId)) return;
      if (busy.current) e.stopPropagation();
      from = null;
      if (!fingers.size) busy.current = false;
    };
    addEventListener("pointerup", up, on);
    addEventListener("pointercancel", up, on);
    box.addEventListener("click", (e) => { if (moved) { moved = false; e.stopPropagation(); e.preventDefault(); } }, on); // letting go is no click
    box.addEventListener("wheel", (e) => {
      if ((e.target as Element).closest("[role=menu]")) return;
      e.preventDefault();
      if (e.buttons) now.current.options.onTake?.();
      move(Math.exp(-e.deltaY * (e.deltaMode ? 24 : 1) * (e.ctrlKey ? 0.01 : 0.002)), e); // a trackpad's pinch comes as Ctrl and small steps
    }, on);
    const stay = (e: Event) => { if (e.cancelable) e.preventDefault(); };
    box.addEventListener("gesturestart", stay, on); // the page itself stays as it is on an iPhone
    box.addEventListener("touchmove", (e) => { if (busy.current || e.touches.length > 1) stay(e); }, on);
    return () => c.abort();
  }, [el, move]);
  return { ...near, by: move, reset: () => { now.current.near = far; setNear(far); }, busy };
}

/** For a picture that fills its room: style.css moves it with these. */
export const placed = ({ z, x, y }: Near) => (z > 1 ? { "--z": z, "--zx": `${x}px`, "--zy": `${y}px` } as CSSProperties : undefined);

/** The buttons for it. Pressing the number shows the whole picture again. */
export function Zoomer({ zoom, className = "" }: { zoom: Zoom; className?: string }) {
  return (
    <div className={`zoomer ${className}`} role="group" aria-label="Zoom" data-near={zoom.z > 1 || undefined}>
      <Button look="small icon" aria-label="Zoom out" title="Zoom out (-)" disabled={zoom.z <= 1} onClick={() => zoom.by(1 / 1.5)}><MagnifyingGlassMinusIcon /></Button>
      <Button look="small" aria-label={`${zoom.z.toFixed(1)} times as large. Show all of it`} title="Show all of it (0)" disabled={zoom.z <= 1} onClick={zoom.reset}>{zoom.z.toFixed(1)}×</Button>
      <Button look="small icon" aria-label="Zoom in" title="Zoom in (+)" disabled={zoom.z >= MOST} onClick={() => zoom.by(1.5)}><MagnifyingGlassPlusIcon /></Button>
    </div>
  );
}

/** Whether a key was for the zoom. */
export function zoomKey(zoom: Zoom, key: string): boolean {
  if (key === "+" || key === "=") zoom.by(1.5);
  else if (key === "-") zoom.by(1 / 1.5);
  else if (key === "0" && zoom.z > 1) zoom.reset();
  else return false;
  return true;
}
