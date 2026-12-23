// Pictures for the layers of a design, and the finished picture at full size.
import { Stage, type Picture } from "../studio/stage.ts";
import type { Medium } from "../studio/state.ts";
import { ready, write } from "../studio/words.ts";
import { size, sprite, type Design, type Item } from "./design.ts";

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

/** A photo with its background taken away. */
function without(of: CanvasImageSource, w: number, h: number, cutout: CanvasImageSource): HTMLCanvasElement {
  const c = document.createElement("canvas"), g = c.getContext("2d")!;
  c.width = w;
  c.height = h;
  g.drawImage(of, 0, 0, w, h);
  g.globalCompositeOperation = "destination-in";
  g.imageSmoothingQuality = "high";
  g.drawImage(cutout, 0, 0, w, h);
  return c;
}

/** Keeps the pictures the screen needs: photos at screen size, and words drawn about as large as they are shown. */
export class Pictures {
  private photos = new Map<string, { src: string; img?: HTMLImageElement | HTMLCanvasElement }>(); // by address, or by cutout
  private texts = new Map<string, { canvas: HTMLCanvasElement; key: string }>();
  constructor(private onLoad: () => void) {}

  photo(m: Medium | undefined, cutout?: string): Picture | undefined {
    if (!m || m.missing) return;
    const src = `/api/studio/file/${m.id}?v=${m.v}`;
    let p = this.photos.get(cutout ?? src);
    if (p?.src !== src) {
      const it: typeof p = p = { src };
      this.photos.set(cutout ?? src, p);
      void Promise.all([open(src), cutout ? open(cutout) : null]).then(([img, c]) => {
        it.img = c ? without(img, img.naturalWidth, img.naturalHeight, c) : img;
        this.onLoad();
      }, () => {});
    }
    return p.img && { of: p.img, stamp: cutout ? `${src} cutout` : src, still: true };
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

/** The same without its background, if that was removed. */
async function finished(b: ImageBitmap, cutout: string | undefined): Promise<ImageBitmap> {
  if (!cutout) return b;
  try { return await createImageBitmap(without(b, b.width, b.height, await open(cutout))); } finally { b.close(); }
}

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
        const b = await finished(await full(d, i, m, k, stage.most), i.cutout);
        opened.push(b);
        sprites.push(sprite(d, i, { of: b, stamp: m.id, still: true }));
      } else if (i.kind === "text") {
        await ready(i.words!);
        sprites.push(sprite(d, i, { of: write(i.words!, height(d, i, k, stage.most)), stamp: i.id, still: true }));
      } else sprites.push(sprite(d, i));
    }
    stage.paint(d.w, d.h, sprites, Math.round(d.w * k), Math.round(d.h * k), d.bg);
    // Read now: the card may let the picture go once this task is over.
    const out = document.createElement("canvas");
    out.width = canvas.width;
    out.height = canvas.height;
    out.getContext("2d")!.drawImage(canvas, 0, 0);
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
