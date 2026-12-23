// Draws the Storedit icon (three drawers whose handles are sliders, each set differently)
// and writes icon.svg, favicon.svg, icon-192.png and icon-512.png to web/public.
// No dependencies: shapes are rasterized here and encoded with node:zlib.
// Run with: node web/scripts/make-icons.mjs
import { writeFileSync } from "node:fs";
import { deflateSync } from "node:zlib";
import { fileURLToPath } from "node:url";

const out = (name) => fileURLToPath(new URL(`../public/${name}`, import.meta.url));

// Each colour is [dark, light]. Installed icons are always dark; the favicon follows the device.
const colours = {
  tile: ["#161618", "#e58360"],
  drawer: ["#e58360", "#1c100a"],
  empty: ["#a9502f", "#6b3a28"], // the track past the knob
  full: ["#161618", "#e58360"], // the track up to it
  ring: ["#161618", "#1c100a"],
  knob: ["#f6f0e7", "#f6f0e7"],
};

// Everything is laid out on a 512 grid, inside the maskable safe zone.
const tile = { kind: "rect", x: 0, y: 0, w: 512, h: 512, r: 0, part: "tile" };
const mark = [[110, 312], [212, 212], [314, 272]].flatMap(([y, knob]) => [
  { kind: "rect", x: 104, y, w: 304, h: 88, r: 26, part: "drawer" },
  { kind: "rect", x: 142, y: y + 35, w: 228, h: 18, r: 9, part: "empty" },
  { kind: "rect", x: 142, y: y + 35, w: knob - 142, h: 18, r: 9, part: "full" },
  { kind: "circle", cx: knob, cy: y + 44, r: 35, part: "ring" },
  { kind: "circle", cx: knob, cy: y + 44, r: 27, part: "knob" },
]);

function svgShape(s, themed) {
  const paint = `${themed ? ` class="${s.part}"` : ""} fill="${colours[s.part][0]}"/>`;
  return s.kind === "circle"
    ? `<circle cx="${s.cx}" cy="${s.cy}" r="${s.r}"${paint}`
    : `<rect x="${s.x}" y="${s.y}" width="${s.w}" height="${s.h}"${s.r ? ` rx="${s.r}"` : ""}${paint}`;
}

/** Themed adds the light colours, for browsers that show a favicon to match the device. */
function svg(shapes, viewBox, themed = false) {
  const light = Object.entries(colours).map(([part, c]) => `.${part}{fill:${c[1]}}`).join("");
  const style = themed ? `<style>@media (prefers-color-scheme: light){${light}}</style>` : "";
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${viewBox}">${style}${shapes.map((s) => svgShape(s, themed)).join("")}</svg>\n`;
}

function inside(s, x, y) {
  if (s.kind === "circle") return (x - s.cx) ** 2 + (y - s.cy) ** 2 <= s.r ** 2;
  const dx = Math.abs(x - (s.x + s.w / 2)) - (s.w / 2 - s.r);
  const dy = Math.abs(y - (s.y + s.h / 2)) - (s.h / 2 - s.r);
  if (dx > s.r || dy > s.r) return false;
  return Math.max(dx, 0) ** 2 + Math.max(dy, 0) ** 2 <= s.r ** 2;
}

const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));

function raster(shapes, size, box, light = false) {
  const n = 4; // n×n samples per pixel
  const scale = box.size / size;
  const px = Buffer.alloc(size * size * 4);
  const fills = shapes.map((s) => rgb(colours[s.part][+light]));
  for (let j = 0; j < size; j++) {
    for (let i = 0; i < size; i++) {
      let r = 0, g = 0, b = 0, a = 0;
      for (let sj = 0; sj < n; sj++) {
        for (let si = 0; si < n; si++) {
          const x = box.x + (i + (si + 0.5) / n) * scale;
          const y = box.y + (j + (sj + 0.5) / n) * scale;
          for (let k = shapes.length - 1; k >= 0; k--) {
            if (inside(shapes[k], x, y)) {
              r += fills[k][0]; g += fills[k][1]; b += fills[k][2]; a += 1;
              break;
            }
          }
        }
      }
      const o = (j * size + i) * 4;
      if (a) {
        px[o] = Math.round(r / a); px[o + 1] = Math.round(g / a); px[o + 2] = Math.round(b / a);
        px[o + 3] = Math.round((255 * a) / (n * n));
      }
    }
  }
  return px;
}

const crcTable = Array.from({ length: 256 }, (_, n) => {
  let c = n;
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c >>> 0;
});
function crc32(buf) {
  let c = 0xffffffff;
  for (const byte of buf) c = crcTable[(c ^ byte) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}
function chunk(type, data) {
  const head = Buffer.alloc(8);
  head.writeUInt32BE(data.length, 0);
  head.write(type, 4, "ascii");
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(Buffer.concat([head.subarray(4), data])), 0);
  return Buffer.concat([head, data, crc]);
}
function png(px, size) {
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8; ihdr[9] = 6; // 8-bit RGBA
  const rows = Buffer.alloc(size * (size * 4 + 1));
  for (let y = 0; y < size; y++) px.copy(rows, y * (size * 4 + 1) + 1, y * size * 4, (y + 1) * size * 4);
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(rows, { level: 9 })),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

const full = [tile, ...mark];
// The favicon rounds the tile and crops close to the drawers so it reads at 16px.
const crop = { x: 72, y: 72, size: 368 };
const small = [{ ...tile, x: crop.x, y: crop.y, w: crop.size, h: crop.size, r: 69 }, ...mark];

writeFileSync(out("icon.svg"), svg(full, "0 0 512 512"));
writeFileSync(out("favicon.svg"), svg(small, `${crop.x} ${crop.y} ${crop.size} ${crop.size}`, true));
for (const size of [192, 512]) {
  writeFileSync(out(`icon-${size}.png`), png(raster(full, size, { x: 0, y: 0, size: 512 }), size));
}
if (process.argv.includes("--preview")) {
  const dir = process.argv[process.argv.indexOf("--preview") + 1];
  for (const size of [16, 32, 48]) {
    for (const theme of ["dark", "light"]) {
      writeFileSync(`${dir}/favicon-${theme}-${size}.png`, png(raster(small, size, crop, theme === "light"), size));
    }
  }
}
console.log("icons written");
