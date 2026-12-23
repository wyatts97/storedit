// What shows of a photo: all of it or what is left without its background, and
// on that the strokes of the eraser. Strokes are kept as lines, not as pixels,
// so that they are as sharp in the finished picture as they were on the screen.

/** One pull of the brush over a photo, in parts of it. */
export interface Stroke {
  /** Brings the photo back instead of erasing it. */
  back?: true;
  /** How wide it is, as a part of the photo's width. */
  size: number;
  /** How much of that fades out towards the edge, 0 to 1. */
  soft: number;
  /** Where it went: x, y, x, y... */
  at: number[];
}

/**
 * A soft stroke is drawn as several on top of each other, each narrower than the one before.
 * Together they fade evenly from the edge to the middle, however often the line crosses itself.
 */
export function rings(size: number, soft: number): [width: number, alpha: number][] {
  const n = Math.max(1, Math.min(20, Math.ceil((size * soft) / 3)));
  return Array.from({ length: n }, (_, j) => [size * (1 - (soft * j) / n), 1 / (n - j)]);
}

function draw(g: CanvasRenderingContext2D, s: Stroke) {
  const { width: w, height: h } = g.canvas, p = new Path2D(), one = s.at.length < 4;
  if (!one) for (let i = 0; i < s.at.length; i += 2) p.lineTo(s.at[i] * w, s.at[i + 1] * h);
  g.globalCompositeOperation = s.back ? "source-over" : "destination-out";
  g.lineCap = g.lineJoin = "round";
  for (const [width, alpha] of rings(s.size * w, s.soft)) {
    g.globalAlpha = alpha;
    g.lineWidth = width;
    if (one) { g.beginPath(); g.arc(s.at[0] * w, s.at[1] * h, width / 2, 0, 7); g.fill(); } else g.stroke(p);
  }
  g.globalAlpha = 1;
}

const sheet = (w: number, h: number) => {
  const c = document.createElement("canvas");
  c.width = w;
  c.height = h;
  return c.getContext("2d")!;
};

/** A photo with parts of it erased. */
export class Erased {
  readonly canvas: HTMLCanvasElement;
  private photo: CanvasImageSource;
  private cutout: CanvasImageSource | undefined;
  private shown: CanvasRenderingContext2D;
  private mask: CanvasRenderingContext2D;
  /** The strokes the mask has. The last one is only on what is shown, as it may still be growing. */
  private had: readonly Stroke[] = [];
  private last: readonly Stroke[] | undefined;

  constructor(photo: CanvasImageSource, w: number, h: number, cutout?: CanvasImageSource) {
    this.photo = photo;
    this.cutout = cutout;
    this.shown = sheet(w, h);
    this.mask = sheet(w, h);
    this.canvas = this.shown.canvas;
    this.start();
  }

  private start() {
    const { mask: g, cutout } = this, { width: w, height: h } = this.canvas;
    this.had = [];
    g.globalCompositeOperation = "copy";
    g.imageSmoothingQuality = "high";
    if (cutout) g.drawImage(cutout, 0, 0, w, h); else g.fillRect(0, 0, w, h);
  }

  /** Draws it with these strokes, and says whether that changed anything. */
  draw(strokes: readonly Stroke[] = []): boolean {
    if (this.last === strokes || (this.last && !this.last.length && !strokes.length)) return false;
    this.last = strokes;
    const done = strokes.slice(0, -1), { width: w, height: h } = this.canvas, g = this.shown;
    if (this.had.length > done.length || this.had.some((s, n) => s !== done[n])) this.start();
    for (const s of done.slice(this.had.length)) draw(this.mask, s);
    this.had = done;
    g.globalCompositeOperation = "copy";
    g.drawImage(this.mask.canvas, 0, 0);
    if (strokes.length) draw(g, strokes[strokes.length - 1]);
    g.globalCompositeOperation = "source-in";
    g.drawImage(this.photo, 0, 0, w, h);
    return true;
  }
}
