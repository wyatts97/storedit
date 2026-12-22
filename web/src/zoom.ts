/** How large the pictures in the grid can be, next to their normal size. */
export const SIZES = [0.4, 0.6, 0.8, 1, 1.3, 1.7];
const NORMAL = 3;

/** The size chosen on this device, as a place in SIZES. */
export function zoomKept(): number {
  try {
    const n = Number(localStorage.getItem("zoom") ?? NORMAL);
    return n in SIZES ? n : NORMAL;
  } catch { return NORMAL; }
}
export function keepZoom(n: number) { try { localStorage.setItem("zoom", String(n)); } catch { /* private window: lasts until closed */ } }
