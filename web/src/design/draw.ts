// Pictures for the layers of a design, and the finished picture at full size.
import { Stage, type Picture } from "../studio/stage.ts";
import type { Medium } from "../studio/state.ts";
import { ready, write } from "../studio/words.ts";
import { size, sprite, type Design, type Item } from "./design.ts";
import { Erased } from "./erase.ts";

/** How tall the frame is that words are drawn for, given pixels drawn per pixel of the design. */
const height = (d: Design, i: Item, k: number, most: number) => {
  const short = Math.min(d.w, d.h), want = short * (i.scale ?? 1) * k;
  return Math.min(want, (most / Math.max(i.w * (i.scale ?? 1) * k, i.h * (i.scale ?? 1) * k, 1)) * want, short * 8);
};

const open = async (src: string) => {
  const img = new Image();
  img.decoding = "async";
  img.src = src;
  await img.decode();
  return img;
};

let made = 0; // so that every change to a picture is known as another one

/** Keeps the pictures the screen needs: photos at screen size, and words drawn about as large as they are shown. */
export class Pictures {
  private images = new Map<string, HTMLImageElement | null>(); // null is on its way
  private erased = new Map<string, { src: string; cutout?: string; of: Erased; n: number }>(); // by layer
  private shown = new Map<string, { src: string; pic: Picture }>(); // what a layer looked like last
  private texts = new Map<string, { canvas: HTMLCanvasElement; key: string }>();
  constructor(private onLoad: () => void) {}

  private image(src: string): HTMLImageElement | null {
    const had = this.images.get(src);
    if (had !== undefined) return had;
    this.images.set(src, null);
    open(src).then((img) => { this.images.set(src, img); this.onLoad(); }, () => {});
    return null;
  }

  photo(m: Medium | undefined, i: Item): Picture | undefined {
    if (!m || m.missing) return;
    const { id, cutout, strokes } = i, src = `/api/studio/file/${m.id}?v=${m.v}`, img = this.image(src), without = cutout ? this.image(cutout) : undefined;
    if (!img || without === null) { const was = this.shown.get(id); return was?.src === src ? was.pic : undefined; }
    let pic: Picture = { of: img, stamp: src, still: true };
    if (cutout || strokes?.length) {
      let e = this.erased.get(id);
      if (e?.src !== src || e.cutout !== cutout) this.erased.set(id, e = { src, cutout, of: new Erased(img, img.naturalWidth, img.naturalHeight, without), n: made++ });
      if (e.of.draw(strokes)) e.n = made++;
      pic = { of: e.of.canvas, stamp: `${src} ${e.n}`, still: true };
    } else this.erased.delete(id);
    this.shown.set(id, { src, pic });
    return pic;
  }

  words(d: Design, i: Item, k: number): Picture | undefined {
    if (!i.words) return;
    // Steps of a quarter of a doubling, so that a size changing smoothly does not draw the words every time.
    const h = 2 ** (Math.round(4 * Math.log2(Math.max(16, height(d, i, k, 4096)))) / 4), loaded = document.fonts.check(`${i.words.weight} 40px "${i.words.font}"`);
    if (!loaded) void ready(i.words).then(this.onLoad);
    const key = `${JSON.stringify(i.words)} ${h} ${loaded}`;
    let t = this.texts.get(i.id);
    if (!t || t.key !== key) this.texts.set(i.id, t = { canvas: write(i.words, h, t?.canvas), key });
    return { of: t.canvas, stamp: key, still: true };
  }
}

/** Sends a photo at full size, or smaller where it is not shown that large. */
async function full(d: Design, i: Item, m: Medium, k: number, most: number): Promise<ImageBitmap> {
  const r = await fetch(`/api/file/${m.id}?v=${m.v}`);
  if (!r.ok) throw new Error(`${m.name} could not be read.`);
  const blob = await r.blob(), [w] = size(d, i), [l, , rr] = i.crop ?? [0, 0, 0, 0];
  const want = Math.min(most, Math.ceil((w * k) / Math.max(0.05, 1 - l - rr)));
  const first = await createImageBitmap(blob);
  if (first.width <= want && first.height <= most) return first;
  const s = Math.min(want / first.width, most / first.height), w0 = first.width, h0 = first.height;
  first.close(); // a closed picture has no size left
  return createImageBitmap(blob, { resizeWidth: Math.max(1, Math.round(w0 * s)), resizeHeight: Math.max(1, Math.round(h0 * s)), resizeQuality: "high" });
}

const TILE = 2048;
/** The design drawn k times its size, ready to be saved. */
export async function render(d: Design, k: number, media: ReadonlyMap<number, Medium>): Promise<HTMLCanvasElement> {
  const canvas = document.createElement("canvas"), stage = new Stage(canvas, { seeThrough: !d.bg, keep: true }), opened: ImageBitmap[] = [];
  try {
    const sprites = [];
    for (const i of d.items.toReversed()) {
      if (i.hidden) continue;
      if (i.kind === "photo") {
        const m = media.get(i.file!);
        if (!m || m.missing) throw new Error(`${i.name} is no longer in the library. Remove it from the design first.`);
        const b = await full(d, i, m, k, stage.most);
        opened.push(b);
        let of: ImageBitmap | HTMLCanvasElement = b;
        if (i.cutout || i.strokes?.length) {
          const e = new Erased(b, b.width, b.height, i.cutout ? await open(i.cutout) : undefined);
          e.draw(i.strokes);
          of = e.canvas;
        }
        sprites.push(sprite(d, i, { of, stamp: m.id, still: true }));
      } else if (i.kind === "text") {
        await ready(i.words!);
        sprites.push(sprite(d, i, { of: write(i.words!, height(d, i, k, stage.most)), stamp: i.id, still: true }));
      } else sprites.push(sprite(d, i));
    }
    // In pieces, as browsers quietly make a large WebGL canvas smaller than asked. Each is read at once: the card may let it go once this task is over.
    const out = document.createElement("canvas"), W = out.width = Math.round(d.w * k), H = out.height = Math.round(d.h * k), g = out.getContext("2d")!;
    for (let y = 0; y < H; y += TILE) for (let x = 0; x < W; x += TILE) {
      const w = Math.min(TILE, W - x), h = Math.min(TILE, H - y), fx = d.w / W, fy = d.h / H;
      stage.paint(w * fx, h * fy, sprites.map((s) => ({ ...s, x: s.x - x * fx, y: s.y - y * fy })), w, h, d.bg);
      g.drawImage(canvas, x, y);
    }
    return out;
  } finally {
    for (const b of opened) b.close();
    stage.close();
  }
}

export const types = { jpg: "image/jpeg", png: "image/png", webp: "image/webp" } as const;
export type Format = keyof typeof types;

export const blob = (c: HTMLCanvasElement, f: Format) =>
  new Promise<Blob>((ok, no) => c.toBlob((b) => (b ? ok(b) : no(new Error("The picture could not be made. It may be too large for this browser."))), types[f], 0.92));
