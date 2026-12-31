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
  /** For each place in the order: how far from the left it is, and whether a run begins there. */
  x: Float32Array;
  fresh: Uint8Array;
}

export const GAP = 6;
export const HEADING = 64;
const DAY = 86400;

/** Lets days with only a few pictures stand beside each other in one row. */
export interface Share {
  /** The least room for a date, and between two days. */
  label: number;
  gap: number;
  /** How far the dates of the very first row can go, as something may float beside them. */
  first: number;
  /** How much of the normal height such a row keeps at least, when it is made lower for one more day. */
  least: number;
}

interface Few { from: number; to: number; ratio: number }

/** How high these runs can be beside each other, or 0 if they do not fit. */
function beside(days: Few[], width: number, first: number, target: number, { label, gap, least }: Share): number {
  const fits = (h: number) => {
    let left = 0;
    for (const d of days) {
      if (left && left + label > first) return false;
      left += Math.max(d.ratio * h + GAP * (d.to - d.from - 1), label) + gap;
    }
    return left - gap <= width;
  };
  if (fits(target)) return target;
  let low = target * least, high = target;
  if (!fits(low)) return 0;
  for (let k = 0; k < 10; k++) { const h = (low + high) / 2; if (fits(h)) low = h; else high = h; }
  return low;
}

/** Fill each row edge to edge, keeping every picture's shape. `order` holds library positions. A heading goes above each run with the same `part`, which is the day unless given.
 *  With `share`, runs that leave most of a row empty share one, under one heading row: see `runs`. */
export function layout(lib: Pick<Library, "t" | "r">, order: Int32Array, width: number, target: number, part = (i: number) => Math.floor(lib.t[i] / DAY), share?: Share): Layout {
  const cap = order.length * 2 + 1;
  const top = new Float64Array(cap), height = new Float32Array(cap);
  const start = new Int32Array(cap), end = new Int32Array(cap);
  const x = new Float32Array(order.length), fresh = new Uint8Array(order.length);
  let n = 0, y = 0;
  const push = (h: number, a: number, b: number) => {
    top[n] = y; height[n] = h; start[n] = a; end[n] = b;
    n++;
    y += h + (a === b ? 0 : GAP);
  };
  /** Puts pictures beside each other from `left` on, and says where they end. */
  const line = (a: number, b: number, h: number, left = 0) => {
    for (let k = a; k < b; k++) { x[k] = left; left += (lib.r[order[k]] / 1000) * h + GAP; }
    return left - GAP;
  };
  /** The run from i, if it does not fill a row: where it ends and how wide its pictures are for their height. */
  const small = (i: number): Few | null => {
    const here = part(order[i]);
    let ratio = 0, to = i;
    for (; to < order.length && part(order[to]) === here; to++) {
      ratio += lib.r[order[to]] / 1000;
      if (ratio * target + GAP * (to - i) >= width) return null;
    }
    return { from: i, to, ratio };
  };
  for (let i = 0; i < order.length; ) {
    fresh[i] = 1;
    push(HEADING, i, i);
    const alone = share && small(i);
    if (alone) {
      const days = [alone], room = n === 1 ? share.first : width;
      let h = target;
      for (let next; days.at(-1)!.to < order.length && (next = small(days.at(-1)!.to)); ) {
        const now = beside([...days, next], width, room, target, share);
        if (!now) break;
        h = now;
        days.push(next);
      }
      let left = 0;
      for (const d of days) {
        fresh[d.from] = 1;
        left += Math.max(line(d.from, d.to, h, left) - left, share.label) + share.gap;
      }
      push(h, i, days.at(-1)!.to);
      i = days.at(-1)!.to;
      continue;
    }
    const here = part(order[i]);
    let sum = 0, a = i;
    for (; i < order.length && part(order[i]) === here; i++) {
      sum += lib.r[order[i]] / 1000;
      const room = width - GAP * (i - a);
      if (sum * target >= room) {
        line(a, i + 1, room / sum);
        push(room / sum, a, i + 1);
        a = i + 1;
        sum = 0;
      }
    }
    if (a < i) { line(a, i, target); push(target, a, i); } // a short last row keeps the normal height
  }
  return { top, height, start, end, count: n, total: y, order, width, target, x, fresh };
}

/** The runs under the heading in row r, by their places in the shown order. There is more than one when they share a row. */
export function runs(l: Layout, r: number): [from: number, to: number][] {
  const end = runEnd(l, r), out: [number, number][] = [];
  for (let k = l.start[r]; k < end; k++) {
    if (l.fresh[k]) out.push([k, end]);
    if (l.fresh[k] && out.length > 1) out[out.length - 2][1] = k;
  }
  return out;
}

/** Where a spot in one layout is in another of the same files. x and y are its place in the first; the answer is its y in the second. */
export function moved(from: Layout, to: Layout, x: number, y: number): number {
  const r = rowAt(from, y), into = y - from.top[r];
  let k = from.start[r];
  if (k === from.end[r]) return to.top[rowOf(to, k) - 1] + into; // on a heading, which goes before its first row
  while (k < from.end[r] - 1 && x >= from.x[k + 1]) k++;
  const n = rowOf(to, k);
  return to.top[n] + Math.min(1, into / from.height[r]) * to.height[n];
}

/** Where what is under the heading in row r ends in the shown order. It starts at `start`. */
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
