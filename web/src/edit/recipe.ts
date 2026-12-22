// What an edit is, and the sums behind it. internal/edit does the same on the
// server, which makes the finished file. Both are tested against
// internal/edit/testdata/looks.json, so what you see is what is saved.

export type Box = [x: number, y: number, w: number, h: number];
export type Part = [from: number, to: number];
export type Slider = "exposure" | "contrast" | "highlights" | "shadows" | "warmth" | "colour";

export interface Recipe extends Partial<Record<Slider, number>> {
  filter?: string;
  strength?: number;
  flip?: boolean;
  /** Quarter turns clockwise. */
  turn?: number;
  /** Degrees clockwise. */
  tilt?: number;
  /** Parts of the turned picture, 0 to 1. */
  crop?: Box;
  /** What is kept of a video, in seconds. */
  parts?: Part[];
  mute?: boolean;
  speed?: number;
  exact?: boolean;
}

export const sliders: [Slider, string][] = [
  ["exposure", "Exposure"], ["contrast", "Contrast"], ["highlights", "Highlights"], ["shadows", "Shadows"], ["warmth", "Warmth"], ["colour", "Colour"],
];
export const LOOK = [...sliders.map(([k]) => k), "filter", "strength"] as const;

/** Without what changes nothing, so that two edits can be compared. */
export function tidy(r: Recipe): Recipe {
  const out: Record<string, unknown> = {};
  for (const k of Object.keys(r).sort() as (keyof Recipe)[]) {
    const v = r[k];
    if (v === undefined || v === 0 || v === false || v === "" || (k === "speed" && v === 1) || (Array.isArray(v) && !v.length)) continue;
    out[k] = v;
  }
  if (!out.filter || !out.strength) { delete out.filter; delete out.strength; }
  if (!out.parts) delete out.exact;
  const c = r.crop;
  if (c && c[0] < 1e-4 && c[1] < 1e-4 && c[2] > 1 - 1e-4 && c[3] > 1 - 1e-4) delete out.crop;
  return out;
}
export const equal = (a: Recipe, b: Recipe) => JSON.stringify(tidy(a)) === JSON.stringify(tidy(b));
export const lookOf = (r: Recipe): Recipe => tidy(Object.fromEntries(LOOK.map((k) => [k, r[k]])));

// Light and colour

interface Tone { exposure: number; contrast: number; highlights: number; shadows: number; warmth: number; colour: number; fade: number; split: number }
const filters: Record<string, Partial<Tone>> = {
  vivid: { contrast: 0.22, colour: 0.35, exposure: 0.04 },
  warm: { warmth: 0.45, colour: 0.08, exposure: 0.05 },
  cool: { warmth: -0.4, contrast: 0.08 },
  film: { fade: 0.35, split: 0.6, contrast: 0.12, colour: -0.12 },
  faded: { fade: 0.75, contrast: -0.15, colour: -0.25, warmth: 0.1 },
  drama: { contrast: 0.55, highlights: -0.45, shadows: 0.2, colour: -0.2 },
  mono: { colour: -1, contrast: 0.12 },
  ink: { colour: -1, contrast: 0.7, shadows: -0.3 },
};
export const filterNames: [string, string][] = [
  ["", "None"], ["vivid", "Vivid"], ["warm", "Warm"], ["cool", "Cool"], ["film", "Film"], ["faded", "Faded"], ["drama", "Drama"], ["mono", "Mono"], ["ink", "Ink"],
];

function toneOf(r: Recipe): Tone {
  const f = filters[r.filter ?? ""] ?? {}, k = (r.strength ?? 0) / 100;
  const one = (slider = 0, filter = 0) => Math.min(1, Math.max(-1, slider / 100 + filter * k));
  return {
    exposure: one(r.exposure, f.exposure), contrast: one(r.contrast, f.contrast), highlights: one(r.highlights, f.highlights), shadows: one(r.shadows, f.shadows),
    warmth: one(r.warmth, f.warmth), colour: one(r.colour, f.colour), fade: one(0, f.fade), split: one(0, f.split),
  };
}

function curve(t: Tone, v: number, warm: number): number {
  const k = 2 ** ((1.6 * t.exposure + 0.4 * t.warmth * warm) / 2.2);
  v = k > 1 ? (k * v) / Math.sqrt(1 + (k * k - 1) * v * v) : v * k;
  v += 0.13 * 6.75 * (t.highlights * v * v * (1 - v) + t.shadows * v * (1 - v) * (1 - v));
  const c = t.contrast;
  if (c > 0.001) v = 0.5 + Math.tanh(4 * c * (v - 0.5)) / (2 * Math.tanh(2 * c));
  else if (c < 0) v = 0.5 + (v - 0.5) * (1 + 0.5 * c);
  v += 0.06 * t.split * warm * (2 * v - 1) * (1 - Math.abs(2 * v - 1)) * 2;
  v += 0.16 * t.fade * (1 - v) * (1 - v);
  return Math.min(1, Math.max(0, v));
}

export interface Look { /** 256 steps of red, green, blue and nothing, 0 to 1. */ table: Float32Array; colour: number }
export function look(r: Recipe): Look {
  const t = toneOf(r), table = new Float32Array(1024);
  for (let i = 0; i < 256; i++) for (let c = 0; c < 3; c++) table[4 * i + c] = curve(t, i / 255, 1 - c);
  return { table, colour: 1 + t.colour };
}

/** Changes RGBA pixels in place. The large picture is drawn by the graphics card instead, in paint.ts. */
export function apply(l: Look, p: Uint8ClampedArray) {
  for (let i = 0; i < p.length; i += 4) {
    const r = l.table[4 * p[i]], g = l.table[4 * p[i + 1] + 1], b = l.table[4 * p[i + 2] + 2];
    const y = 0.2126 * r + 0.7152 * g + 0.0722 * b;
    p[i] = 255 * (y + (r - y) * l.colour);
    p[i + 1] = 255 * (y + (g - y) * l.colour);
    p[i + 2] = 255 * (y + (b - y) * l.colour);
  }
}

/** How often each of 64 levels of brightness occurs, the most frequent being 1. */
export function histogram(p: Uint8ClampedArray): Float32Array {
  const n = new Float32Array(64);
  for (let i = 0; i < p.length; i += 4) n[(0.2126 * p[i] + 0.7152 * p[i + 1] + 0.0722 * p[i + 2]) >> 2]++;
  // One flat area, such as a white wall, should not squash the rest.
  const top = [...n].sort((a, b) => b - a)[2] || 1;
  return n.map((v) => Math.min(1, v / top));
}

/** A fair first try at brightness and contrast, from the unedited pixels. */
export function auto(p: Uint8ClampedArray): Recipe {
  const l: number[] = [];
  for (let i = 0; i < p.length; i += 4) l.push((0.2126 * p[i] + 0.7152 * p[i + 1] + 0.0722 * p[i + 2]) / 255);
  l.sort((a, b) => a - b);
  const at = (q: number) => l[Math.floor(q * (l.length - 1))], mid = Math.max(0.02, at(0.5)), spread = at(0.97) - at(0.03);
  const clamp = (v: number, to: number) => Math.round(Math.min(to, Math.max(-to, v)));
  return {
    exposure: clamp(70 * Math.log2(0.46 / mid), 45), contrast: clamp(90 * (0.86 - spread), 30),
    shadows: at(0.1) < 0.08 ? 25 : 0, highlights: at(0.95) > 0.96 ? -25 : 0, colour: 8,
  };
}

// Shape

type Affine = [a: number, b: number, c: number, d: number, e: number, f: number];
const after = (m: Affine, n: Affine): Affine => [
  m[0] * n[0] + m[1] * n[3], m[0] * n[1] + m[1] * n[4], m[0] * n[2] + m[1] * n[5] + m[2],
  m[3] * n[0] + m[4] * n[3], m[3] * n[1] + m[4] * n[4], m[3] * n[2] + m[4] * n[5] + m[5],
];

/** The size of the picture once turned, before cropping. */
export const turned = (r: Recipe, w: number, h: number): [number, number] => ((r.turn ?? 0) % 2 ? [h, w] : [w, h]);

/** Where each point of the view comes from in the original. Both go from 0 to 1. */
export function back(r: Recipe, w: number, h: number, view: Box = r.crop ?? [0, 0, 1, 1]): Affine {
  const [tw, th] = turned(r, w, h);
  let m: Affine = [view[2] * tw, 0, (view[0] - 0.5) * tw, 0, view[3] * th, (view[1] - 0.5) * th];
  const a = ((r.tilt ?? 0) * Math.PI) / 180, sin = Math.sin(a), cos = Math.cos(a);
  m = after([cos, sin, 0, -sin, cos, 0], m);
  for (let i = 0; i < (r.turn ?? 0); i++) m = after([0, 1, 0, -1, 0, 0], m);
  if (r.flip) m = after([-1, 0, 0, 0, 1, 0], m);
  return after([1 / w, 0, 0.5, 0, 1 / h, 0.5], m);
}

/** The CSS matrix that puts the original, drawn at its own size, where it belongs in a view of cw by ch. */
export function place(r: Recipe, w: number, h: number, view: Box, cw: number, ch: number): [number, number, number, number, number, number] {
  const m = back(r, w, h, view);
  const A = (m[0] * w) / cw, B = (m[1] * w) / ch, C = m[2] * w, D = (m[3] * h) / cw, E = (m[4] * h) / ch, F = m[5] * h, det = A * E - B * D;
  const a = E / det, b = -D / det, c = -B / det, d = A / det;
  return [a, b, c, d, -(a * C + c * F), -(b * C + d * F)];
}

/** A quarter turn clockwise of what is on screen, crop included. */
export function turnRight(r: Recipe): Recipe {
  const c = r.crop;
  return { ...r, turn: ((r.turn ?? 0) + 1) % 4, crop: c && [1 - c[1] - c[3], c[0], c[3], c[2]] };
}
/** Swaps left and right of what is on screen. */
export function mirror(r: Recipe): Recipe {
  const c = r.crop;
  return { ...r, flip: !r.flip, turn: (4 - (r.turn ?? 0)) % 4, tilt: -(r.tilt ?? 0), crop: c && [1 - c[0] - c[2], c[1], c[2], c[3]] };
}

/** How far a crop's corners may be from the middle, so that a tilted picture still covers it. Returns the crop, made smaller if it has to be. */
export function fit(c: Box, tilt: number, w: number, h: number): Box {
  if (!tilt) return c;
  const a = (tilt * Math.PI) / 180, sin = Math.sin(a), cos = Math.cos(a);
  // In pixels around the middle of the picture: the crop's middle first has to be inside, then the corners.
  const back = (x: number, y: number) => [x * cos + y * sin, -x * sin + y * cos], there = (x: number, y: number) => [x * cos - y * sin, x * sin + y * cos];
  let [mx, my] = back((c[0] + c[2] / 2 - 0.5) * w, (c[1] + c[3] / 2 - 0.5) * h);
  mx = Math.min(0.45 * w, Math.max(-0.45 * w, mx));
  my = Math.min(0.45 * h, Math.max(-0.45 * h, my));
  let k = 1;
  for (const [sx, sy] of [[1, 1], [1, -1]]) {
    const [dx, dy] = back((sx * c[2] * w) / 2, (sy * c[3] * h) / 2);
    // Opposite corners are mirrored, so each limits both sides.
    k = Math.min(k, (w / 2 - Math.abs(mx)) / Math.abs(dx || 1e-9), (h / 2 - Math.abs(my)) / Math.abs(dy || 1e-9));
  }
  const [x, y] = there(mx, my), cw = c[2] * k * (1 - 1e-6), ch = c[3] * k * (1 - 1e-6);
  return [x / w + 0.5 - cw / 2, y / h + 0.5 - ch / 2, cw, ch];
}

/** The largest crop of this shape (width over height, in pixels) around the same middle, no larger than now if it fits. */
export function shaped(shape: number, w: number, h: number, tilt: number): Box {
  const s = (shape * h) / w; // width over height, in parts of the picture
  const cw = Math.min(1, s), ch = cw / s;
  return fit([0.5 - cw / 2, 0.5 - ch / 2, cw, ch], tilt, w, h);
}

// Videos

export const kept = (r: Recipe, length: number): Part[] => (r.parts?.length ? r.parts : [[0, length]]);
export const lasts = (r: Recipe, length: number) => kept(r, length).reduce((n, [a, b]) => n + b - a, 0) / (r.speed || 1);
/** Whether the server can copy the video instead of encoding it again. */
export const copies = (r: Recipe) => !r.exact && !tidy(r).crop && !r.flip && (r.speed || 1) === 1 && !Object.keys(lookOf(r)).length;

/** Parts that touch become one: a split alone changes nothing. */
export const joined = (l: Part[]) => l.reduce<Part[]>((out, [a, b]) => {
  const last = out.at(-1);
  if (last && a - last[1] < 0.002) out[out.length - 1] = [last[0], b]; else out.push([a, b]);
  return out;
}, []);

/** Cuts the part under this moment in two. */
export function split(parts: Part[], at: number): Part[] {
  return parts.flatMap(([a, b]): Part[] => (at > a + 0.05 && at < b - 0.05 ? [[a, at], [at, b]] : [[a, b]]));
}
