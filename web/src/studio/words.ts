// Draws the words of a text clip. The finished video uses the very same picture,
// so the server needs no fonts of its own.
import type { Words } from "./project.ts";

const LINE = 1.22;

/** The words as a picture for a frame of this height, as large as they need. */
export function write(t: Words, height: number, canvas = document.createElement("canvas")): HTMLCanvasElement {
  const g = canvas.getContext("2d")!, px = t.size * height, pad = Math.ceil(px * (t.box ? 0.34 : 0.22));
  const font = `${t.weight} ${px}px "${t.font}", system-ui, sans-serif`, lines = t.text.split("\n");
  g.font = font;
  const widths = lines.map((l) => g.measureText(l).width), wide = Math.max(1, ...widths);
  canvas.width = Math.ceil(wide + 2 * pad);
  canvas.height = Math.ceil(lines.length * px * LINE + 2 * pad * (t.box ? 0.6 : 1));
  if (t.box) {
    g.fillStyle = t.box;
    g.beginPath();
    g.roundRect(0, 0, canvas.width, canvas.height, px * 0.22);
    g.fill();
  }
  g.font = font;
  g.textBaseline = "middle";
  g.lineJoin = "round";
  const top = (canvas.height - lines.length * px * LINE) / 2;
  lines.forEach((l, i) => {
    const x = pad + (t.align === "left" ? 0 : t.align === "right" ? wide - widths[i] : (wide - widths[i]) / 2), y = top + (i + 0.52) * px * LINE;
    if (t.shadow) { g.shadowColor = "rgb(0 0 0 / 0.6)"; g.shadowBlur = px * 0.14; g.shadowOffsetY = px * 0.03; }
    if (t.outline) { g.strokeStyle = t.outline; g.lineWidth = px * 0.12; g.strokeText(l, x, y); g.shadowColor = "transparent"; }
    g.fillStyle = t.colour;
    g.fillText(l, x, y);
    g.shadowColor = "transparent";
  });
  return canvas;
}

/** Waits until the browser has the font, as a picture drawn before that would have another one. */
export const ready = (t: Words) => document.fonts.load(`${t.weight} 40px "${t.font}"`, t.text || "a").then(() => {}, () => {});
