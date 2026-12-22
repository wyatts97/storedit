export const spans = (b: TimeRanges) => Array.from({ length: b.length }, (_, i): [number, number] => [b.start(i), b.end(i)]);

/** Seconds ready to be shown from a moment on. */
export function ready(list: [number, number][], t: number): number {
  const s = list.find(([a, b]) => a <= t + 0.1 && b > t);
  return s ? s[1] - t : 0;
}

/** The start of what is ready, when it is only just past a moment where nothing is. */
export function hop(list: [number, number][], t: number): number | null {
  if (ready(list, t) > 0) return null;
  const s = list.find(([a]) => a > t && a - t < 1);
  return s ? s[0] + 0.01 : null;
}

/** The last complete picture at or before a moment. */
export const lastKey = (keys: number[], t: number): number | null => keys.findLast((k) => k <= t) ?? null;
