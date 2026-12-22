// The order the library is shown in, and what is left out of it. Dates and lengths
// come with the library. The rest is fetched when it is first needed: see Details.
import { bytes, clock, type Details, type Library } from "./api.ts";

export type By = "date" | "size" | "length" | "type" | "name";
export interface Sort { by: By; /** Smallest, oldest or A first. */ up: boolean }
/** As typed: days, MB and minutes. Empty is no limit. */
export interface Filters { after: string; before: string; over: string; under: string; longer: string; shorter: string; types: string[]; /** Automatic tags. */ autos: string[] }

export const newest: Sort = { by: "date", up: false };
export const everything: Filters = { after: "", before: "", over: "", under: "", longer: "", shorter: "", types: [], autos: [] };
/** What each is called, the way it starts out, and what both ways are called. */
export const ways: Record<By, { name: string; up: boolean; said: [down: string, up: string] }> = {
  date: { name: "Date", up: false, said: ["Newest first", "Oldest first"] },
  size: { name: "Size", up: false, said: ["Largest first", "Smallest first"] },
  length: { name: "Length", up: false, said: ["Longest first", "Shortest first"] },
  type: { name: "Type", up: true, said: ["Z to A", "A to Z"] },
  name: { name: "Name", up: true, said: ["Z to A", "A to Z"] },
};

/** How many kinds of filter are on. */
export const filtering = (f: Filters) => [f.after || f.before, f.over || f.under, f.longer || f.shorter, f.types.length, f.autos.length].filter(Boolean).length;
export const needsDetails = (s: Sort, f: Filters) => s.by === "size" || s.by === "type" || s.by === "name" || !!(f.over || f.under || f.types.length || f.autos.length);

/** Details in the order of the library. A file that is not in them yet counts as 0. */
export interface Extra { size: Float64Array; type: Int32Array; name: Int32Array; types: string[]; starts: Details["starts"]; tags: Int32Array; autos: string[] }
export function align(lib: Pick<Library, "id">, d: Details): Extra {
  const at = new Map<number, number>(), n = lib.id.length;
  for (let k = 0; k < d.id.length; k++) at.set(d.id[k], k);
  const x: Extra = { size: new Float64Array(n), type: new Int32Array(n), name: new Int32Array(n), types: d.types, starts: d.starts, tags: new Int32Array(n), autos: d.autos };
  for (let i = 0; i < n; i++) {
    const k = at.get(lib.id[i]);
    if (k === undefined) continue;
    x.size[i] = d.s[k]; x.type[i] = d.x[k]; x.name[i] = d.n[k]; x.tags[i] = d.a[k] ?? 0;
  }
  return x;
}

const DAY = 86400;
const isSize = (tag: string) => /^\d/.test(tag); // 4K, 1080p
const number = (s: string, none: number) => { const v = parseFloat(s); return Number.isFinite(v) ? v : none; };

/** A test for each library position, or null when everything passes. */
export function passes(lib: Pick<Library, "t" | "d" | "k">, f: Filters, x: Extra | null): ((i: number) => boolean) | null {
  if (!filtering(f)) return null;
  const day = (s: string, none: number) => { const v = Date.parse(s); return Number.isNaN(v) ? none : v / 1000; };
  const after = day(f.after, -Infinity), before = day(f.before, Infinity) + DAY; // the last day counts too
  const over = number(f.over, -Infinity) * 1000, under = number(f.under, Infinity) * 1000;
  const timed = !!(f.longer || f.shorter), longer = number(f.longer, 0) * 600, shorter = number(f.shorter, Infinity) * 600;
  const types = x && f.types.length ? x.types.map((t) => f.types.includes(t)) : null;
  // Any of the sizes will do, as a file has only one. It has to have all of the others.
  let sizes = 0, others = 0;
  for (const t of f.autos) {
    const n = x ? x.autos.indexOf(t) : -1;
    if (n >= 0) { if (isSize(t)) sizes |= 1 << n; else others |= 1 << n; }
  }
  return (i) => lib.t[i] >= after && lib.t[i] < before
    && (!timed || (lib.k[i] === 2 && lib.d[i] > 0 && lib.d[i] >= longer && lib.d[i] <= shorter)) // a photo has no length, and not every video says
    && (!x || (x.size[i] >= over && x.size[i] <= under))
    && (!types || types[x!.type[i]])
    && (!sizes || (x!.tags[i] & sizes) !== 0) && (x === null || (x.tags[i] & others) === others);
}

/** Puts library positions, given newest first, in another order. Those that are alike stay newest first. */
export function arrange(lib: Pick<Library, "d" | "k">, order: Int32Array, s: Sort, x: Extra | null): Int32Array {
  if (s.by === "date") return s.up ? order.toReversed() : order;
  const key = s.by === "length" ? (i: number) => lib.d[i] : x && (s.by === "size" ? (i: number) => x.size[i] : s.by === "type" ? (i: number) => x.type[i] : (i: number) => x.name[i]);
  if (!key) return order; // still on its way
  // The place goes in with the key, as sorting plain numbers is many times faster than calling back for each pair.
  const n = order.length, keys = new Float64Array(n);
  let most = 0;
  for (const i of order) most = Math.max(most, key(i));
  for (let k = 0; k < n; k++) {
    const i = order[k], v = key(i);
    const last = s.by !== "length" || v > 0 ? 0 : lib.k[i] === 2 ? 1 : 2; // videos that do not say and then photos, whichever way
    keys[k] = (last ? most + last : s.up ? v : most - v) * n + k;
  }
  keys.sort();
  return Int32Array.from(keys, (v) => order[v % n]);
}

/** Headings in the grid when it is not sorted by date. */
export interface Heads {
  /** Files next to each other with the same number share a heading. */
  of: (i: number) => number;
  head: (i: number) => string;
  /** Down the side: for the heading, and for one file. */
  mark: (i: number) => string;
  here: (i: number) => string;
  /** Shown on each picture, in place of the length. */
  size?: Float64Array;
}

const sizes: [from: number, head: string, mark: string][] = [ // thousands of bytes
  [0, "Under 1 MB", "< 1 MB"], [1e3, "1 to 10 MB", "1 MB"], [1e4, "10 to 100 MB", "10 MB"], [1e5, "100 to 500 MB", "100 MB"],
  [5e5, "500 MB to 1 GB", "500 MB"], [1e6, "1 to 5 GB", "1 GB"], [5e6, "Over 5 GB", "5 GB"],
];
const lengths: typeof sizes = [ // tenths of a second
  [0, "Under a minute", "< 1 min"], [600, "1 to 5 minutes", "1 min"], [3000, "5 to 20 minutes", "5 min"], [12000, "20 minutes to an hour", "20 min"], [36000, "Over an hour", "1 hour"],
];
const step = (l: typeof sizes, v: number) => { let k = l.length - 1; while (k > 0 && v < l[k][0]) k--; return k; };

export function heads(lib: Pick<Library, "d" | "k">, s: Sort, x: Extra | null): Heads | null {
  if (s.by === "length") {
    const of = (i: number) => (lib.d[i] > 0 ? step(lengths, lib.d[i]) : lib.k[i] === 2 ? -2 : -1), none = (i: number) => (lib.k[i] === 2 ? "Unknown" : "Photos");
    return { of, head: (i) => lengths[of(i)]?.[1] ?? (lib.k[i] === 2 ? "Unknown length" : "Photos"), mark: (i) => lengths[of(i)]?.[2] ?? none(i), here: (i) => (lib.d[i] > 0 ? clock(lib.d[i] / 10) : none(i)) };
  }
  if (s.by === "date" || !x) return null;
  if (s.by === "size") {
    const of = (i: number) => step(sizes, x.size[i]);
    return { of, head: (i) => sizes[of(i)][1], mark: (i) => sizes[of(i)][2], here: (i) => bytes(x.size[i] * 1000), size: x.size };
  }
  if (s.by === "type") {
    const said = (i: number) => x.types[x.type[i]] ?? "";
    return { of: (i) => x.type[i], head: said, mark: said, here: said };
  }
  const of = (i: number) => { // the last letter that starts at or before this name
    let lo = 0, hi = x.starts.length - 1;
    while (lo < hi) { const mid = (lo + hi + 1) >> 1; if (x.starts[mid].at <= x.name[i]) lo = mid; else hi = mid - 1; }
    return lo;
  };
  const said = (i: number) => x.starts[of(i)]?.letter ?? "";
  return { of, head: said, mark: said, here: said };
}
