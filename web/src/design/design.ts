// What a design is and how it is changed: photos, text and shapes in layers,
// making one picture. Nothing here draws. The browser draws the finished picture
// too, at full size, so what is saved is what was seen.
import type { Recipe } from "../edit/recipe.ts";
import type { Words } from "../studio/project.ts";
import type { Cut, Sprite } from "../studio/stage.ts";

export type Kind = "photo" | "text" | "shape";

/** How the edge of a layer is cut. Sizes are parts of the layer's short side. */
export interface Mask {
  shape?: "round" | "ellipse";
  corner?: number;
  /** How far in from the edge it fades. */
  soft?: number;
  /** Fades out towards a side, over a part of the layer. */
  fade?: { to: Side; length: number };
}
export type Side = "left" | "right" | "up" | "down";

export interface Item {
  id: string;
  kind: Kind;
  name: string;
  /** The library file of a photo. */
  file?: number;
  /** A photo's pixels, the room words take, or a shape's size in the frame. */
  w: number;
  h: number;
  /** Parts of the photo cut away: left, top, right, bottom. */
  crop?: [number, number, number, number];
  /** What is left of the photo without its background, as a data address of a picture that is see-through elsewhere. */
  cutout?: string;
  /** Middle of the layer, as parts of the frame. */
  x?: number;
  y?: number;
  /** For a photo, 1 fits it inside the frame. */
  scale?: number;
  /** Degrees clockwise. */
  turn?: number;
  opacity?: number;
  hidden?: boolean;
  look?: Recipe;
  words?: Words;
  mask?: Mask;
  /** Colours of a shape, as #rrggbb, and its outline's width as a part of the short side. */
  fill?: string;
  line?: string;
  lineWidth?: number;
}

/** Layers are listed as they are shown: the first one lies on top. A background of "" is see-through. */
export interface Design { design: 1; w: number; h: number; bg: string; items: Item[] }

export const empty = (w = 1280, h = 720): Design => ({ design: 1, w, h, bg: "#ffffff", items: [] });
export const find = (d: Design, id: string) => d.items.find((i) => i.id === id);

/** Sizes people often need. */
export const sizes: [key: string, name: string, w: number, h: number][] = [
  ["thumb", "Video thumbnail", 1280, 720], ["square", "Square post", 1080, 1080], ["portrait", "Portrait post", 1080, 1350], ["story", "Story", 1080, 1920],
  ["wide", "Wide, full HD", 1920, 1080], ["banner", "Banner", 1500, 500], ["pin", "Pin", 1000, 1500], ["a4", "A4 at 150 dpi", 1240, 1754],
];
export const LARGEST = 8000;

const cropOf = (i: Item) => i.crop ?? [0, 0, 0, 0];
/** How much bigger than its pixels a photo is drawn. */
const zoom = (d: Design, i: Item) => (i.kind === "photo" ? Math.min(d.w / i.w, d.h / i.h) : 1) * (i.scale ?? 1);

/** Size of a layer in the frame, in pixels, before it is turned. */
export function size(d: Design, i: Item): [number, number] {
  const k = zoom(d, i), [l, t, r, b] = cropOf(i);
  return [i.w * (1 - l - r) * k, i.h * (1 - t - b) * k];
}

export const change = (d: Design, id: string, to: Partial<Item>): Design => ({ ...d, items: d.items.map((i) => (i.id === id ? { ...i, ...to } : i)) });
/** Puts a layer on top, or at a place in the list. */
export const add = (d: Design, i: Item, at = 0): Design => ({ ...d, items: d.items.toSpliced(Math.max(0, Math.min(at, d.items.length)), 0, i) });
export const remove = (d: Design, ids: ReadonlySet<string>): Design => ({ ...d, items: d.items.filter((i) => !ids.has(i.id)) });

/** Moves a layer to a place in the list, 0 being the top. */
export function reorder(d: Design, id: string, to: number): Design {
  const from = d.items.findIndex((i) => i.id === id);
  if (from < 0) return d;
  const l = d.items.toSpliced(from, 1);
  return { ...d, items: l.toSpliced(Math.max(0, Math.min(to, l.length)), 0, d.items[from]) };
}

/** Moves layers one step up (by -1) or down, keeping their order among themselves. */
export function step(d: Design, ids: ReadonlySet<string>, by: -1 | 1): Design {
  const l = [...d.items], order = by < 0 ? l.keys() : [...l.keys()].reverse();
  for (const k of order) {
    const n = k + by;
    if (!ids.has(l[k].id) || n < 0 || n >= l.length || ids.has(l[n].id)) continue;
    [l[k], l[n]] = [l[n], l[k]];
  }
  return { ...d, items: l };
}

/**
 * Cuts a side of a photo to a new edge, given as a part of the photo, and keeps
 * the rest where it was on the frame. At least a twentieth of it stays.
 */
export function cropTo(d: Design, i: Item, side: 0 | 1 | 2 | 3, to: number): Partial<Item> {
  const c = [...cropOf(i)] as [number, number, number, number], other = c[(side + 2) % 4];
  const was = c[side];
  c[side] = Math.max(0, Math.min(1 - other - 0.05, to));
  const k = zoom(d, i), along = side % 2 === 0 ? i.w * k : i.h * k, by = ((c[side] - was) * along) / 2, sign = side < 2 ? 1 : -1;
  const a = ((i.turn ?? 0) * Math.PI) / 180, dx = side % 2 === 0 ? by * sign : 0, dy = side % 2 ? by * sign : 0;
  return {
    crop: c.every((v) => v === 0) ? undefined : c,
    x: (i.x ?? 0.5) + (dx * Math.cos(a) - dy * Math.sin(a)) / d.w,
    y: (i.y ?? 0.5) + (dx * Math.sin(a) + dy * Math.cos(a)) / d.h,
  };
}

/** Another size for the whole design: every layer keeps its place and size relative to the short side. */
export function resize(d: Design, w: number, h: number): Design {
  w = Math.round(Math.min(LARGEST, Math.max(16, w)));
  h = Math.round(Math.min(LARGEST, Math.max(16, h)));
  const k = Math.min(w, h) / Math.min(d.w, d.h);
  return { ...d, w, h, items: d.items.map((i) => {
    if (i.kind === "photo") { const was = Math.min(d.w / i.w, d.h / i.h), now = Math.min(w / i.w, h / i.h); return { ...i, scale: ((i.scale ?? 1) * was * k) / now }; }
    return i.kind === "shape" ? { ...i, w: i.w * k, h: i.h * k } : i; // words are measured against the short side already
  }) };
}

/** A photo as large as it needs to be to leave no empty edges. */
export const cover = (d: Design, w: number, h: number) => Math.max(d.w / w, d.h / h) / Math.min(d.w / w, d.h / h);

const sides: Record<Side, [number, number]> = { left: [-1, 0], right: [1, 0], up: [0, -1], down: [0, 1] };

/** How a layer is drawn, with its picture if it has one. */
export function sprite(d: Design, i: Item, pic?: Sprite["pic"]): Sprite {
  const [w, h] = size(d, i), short = Math.min(w, h), m = i.mask, [l, t, r, b] = cropOf(i);
  const cut: Cut | undefined = m && { shape: m.shape === "ellipse" ? 2 : m.shape === "round" ? 1 : 0, corner: (m.corner ?? 0) * short, soft: (m.soft ?? 0) * short,
    fade: m.fade && { x: sides[m.fade.to][0], y: sides[m.fade.to][1], length: m.fade.length } };
  return {
    key: i.id, x: (i.x ?? 0.5) * d.w, y: (i.y ?? 0.5) * d.h, w, h, turn: i.turn ?? 0, alpha: i.hidden ? 0 : i.opacity ?? 1, cut,
    ...(i.kind === "shape" ? { fill: i.fill, line: i.line, lineWidth: (i.lineWidth ?? 0) * Math.min(d.w, d.h) } : { pic, look: i.look, part: i.crop && [l, t, 1 - l - r, 1 - t - b] }),
  };
}

/** Whether a point of the frame, in pixels, lies on a layer. */
export function under(d: Design, i: Item, px: number, py: number): boolean {
  const [w, h] = size(d, i), a = (-(i.turn ?? 0) * Math.PI) / 180, dx = px - (i.x ?? 0.5) * d.w, dy = py - (i.y ?? 0.5) * d.h;
  return Math.abs(dx * Math.cos(a) - dy * Math.sin(a)) <= w / 2 && Math.abs(dx * Math.sin(a) + dy * Math.cos(a)) <= h / 2;
}

/** Shapes to begin with. */
export const shapes: [string, Partial<Item>][] = [
  ["Rectangle", { w: 0.5, h: 0.3 }],
  ["Rounded", { w: 0.5, h: 0.3, mask: { shape: "round", corner: 0.2 } }],
  ["Circle", { w: 0.4, h: 0.4, mask: { shape: "ellipse" } }],
  ["Bar", { w: 0.9, h: 0.04 }],
  ["Frame", { w: 0.6, h: 0.4, fill: "", line: "#ffffff", lineWidth: 0.012 }],
  ["Ring", { w: 0.4, h: 0.4, fill: "", line: "#ffffff", lineWidth: 0.012, mask: { shape: "ellipse" } }],
];
/** A shape of the list, sized for a design: its sizes there are parts of the short side. */
export function shapeOf(d: Design, name: string, s: Partial<Item>, id: string, fill = "#d97757"): Item {
  const short = Math.min(d.w, d.h);
  return { fill, ...s, id, kind: "shape", name, w: (s.w ?? 0.5) * short, h: (s.h ?? 0.5) * short };
}
