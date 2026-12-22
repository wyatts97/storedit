import type { Library } from "./api.ts";

/** Everything needed to draw any part of the grid, worked out once per width. */
export interface Layout {
  /** Rows top to bottom. A row is a heading when `end === start`. */
  top: Float64Array;
  height: Float32Array;
  start: Int32Array;
  end: Int32Array;
  count: number;
  total: number;
  /** Library positions in the order shown. */
  order: Int32Array;
  width: number;
  /** The row height it aims for. */
  target: number;
}

export const GAP = 6;
export const HEADING = 64;
const DAY = 86400;

/** Fill each row edge to edge, keeping every picture's shape. `order` holds library positions. A heading goes above each run with the same `part`, which is the day unless given. */
export function layout(lib: Pick<Library, "t" | "r">, order: Int32Array, width: number, target: number, part = (i: number) => Math.floor(lib.t[i] / DAY)): Layout {
  const cap = order.length * 2 + 1;
  const top = new Float64Array(cap), height = new Float32Array(cap);
  const start = new Int32Array(cap), end = new Int32Array(cap);
  let n = 0, y = 0;
  const push = (h: number, a: number, b: number) => {
    top[n] = y; height[n] = h; start[n] = a; end[n] = b;
    n++;
    y += h + (a === b ? 0 : GAP);
  };
  for (let i = 0; i < order.length; ) {
    const here = part(order[i]);
    push(HEADING, i, i);
    let sum = 0, a = i;
    for (; i < order.length && part(order[i]) === here; i++) {
      sum += lib.r[order[i]] / 1000;
      const room = width - GAP * (i - a);
      if (sum * target >= room) {
        push(room / sum, a, i + 1);
        a = i + 1;
        sum = 0;
      }
    }
    if (a < i) push(target, a, i); // a short last row keeps the normal height
  }
  return { top, height, start, end, count: n, total: y, order, width, target };
}

/** Where a spot in one layout is in another of the same files. x and y are its place in the first; the answer is its y in the second. */
export function moved(lib: Pick<Library, "r">, from: Layout, to: Layout, x: number, y: number): number {
  const r = rowAt(from, y), into = y - from.top[r];
  let k = from.start[r];
  if (k === from.end[r]) return to.top[rowOf(to, k) - 1] + into; // on a heading, which goes before its first row
  for (let right = 0; k < from.end[r] - 1; k++) {
    right += (lib.r[from.order[k]] / 1000) * from.height[r] + GAP;
    if (x < right) break;
  }
  const n = rowOf(to, k);
  return to.top[n] + Math.min(1, into / from.height[r]) * to.height[n];
}

/** Where the run under the heading in row r ends in the shown order. It starts at `start`. */
export function runEnd(l: Layout, r: number): number {
  let next = r + 1;
  while (next < l.count && l.start[next] !== l.end[next]) next++;
  return l.end[next - 1];
}

/** The last row that starts at or above y. */
export function rowAt(l: Layout, y: number): number {
  let lo = 0, hi = l.count - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (l.top[mid] <= y) lo = mid;
    else hi = mid - 1;
  }
  return lo;
}

/** The row holding the picture at `index` in the shown order. */
export function rowOf(l: Layout, index: number): number {
  let lo = 0, hi = l.count - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (l.start[mid] <= index) lo = mid;
    else hi = mid - 1;
  }
  return lo;
}
