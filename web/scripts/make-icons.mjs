// Draws the Storedit icon (a two-drawer cabinet whose top handle is a slider)
// and writes icon.svg, favicon.svg, icon-192.png and icon-512.png to web/public.
// No dependencies: shapes are rasterized here and encoded with node:zlib.
// Run with: node web/scripts/make-icons.mjs
import { writeFileSync } from "node:fs";
import { deflateSync } from "node:zlib";
import { fileURLToPath } from "node:url";

const out = (name) => fileURLToPath(new URL(`../public/${name}`, import.meta.url));

const ink = "#161618";
const rust = "#d97757";
const deep = "#b45f3f";
const cream = "#f1ece4";

// Everything is laid out on a 512 grid, inside the maskable safe zone.
const tile = { kind: "rect", x: 0, y: 0, w: 512, h: 512, r: 0, fill: ink };
const mark = [
  { kind: "rect", x: 136, y: 140, w: 240, h: 108, r: 28, fill: rust },
  { kind: "rect", x: 136, y: 264, w: 240, h: 108, r: 28, fill: deep },
  { kind: "rect", x: 184, y: 184, w: 144, h: 20, r: 10, fill: ink },
  { kind: "circle", cx: 290, cy: 194, r: 25, fill: cream },
  { kind: "rect", x: 222, y: 308, w: 68, h: 20, r: 10, fill: ink },
];

function svgShape(s) {
  return s.kind === "circle"
    ? `<circle cx="${s.cx}" cy="${s.cy}" r="${s.r}" fill="${s.fill}"/>`
    : `<rect x="${s.x}" y="${s.y}" width="${s.w}" height="${s.h}"${s.r ? ` rx="${s.r}"` : ""} fill="${s.fill}"/>`;
}

function svg(shapes, viewBox) {
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${viewBox}">${shapes.map(svgShape).join("")}</svg>\n`;
}

function inside(s, x, y) {
  if (s.kind === "circle") return (x - s.cx) ** 2 + (y - s.cy) ** 2 <= s.r ** 2;
  const dx = Math.abs(x - (s.x + s.w / 2)) - (s.w / 2 - s.r);
  const dy = Math.abs(y - (s.y + s.h / 2)) - (s.h / 2 - s.r);
  if (dx > s.r || dy > s.r) return false;
  return Math.max(dx, 0) ** 2 + Math.max(dy, 0) ** 2 <= s.r ** 2;
}

const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));

function raster(shapes, size, box) {
  const n = 4; // n×n samples per pixel
  const scale = box.size / size;
  const px = Buffer.alloc(size * size * 4);
  const fills = shapes.map((s) => rgb(s.fill));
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
// The favicon drops the tile and crops tight to the cabinet so it reads at 16px.
const crop = { x: 128, y: 128, size: 256 };

writeFileSync(out("icon.svg"), svg(full, "0 0 512 512"));
writeFileSync(out("favicon.svg"), svg(mark, `${crop.x} ${crop.y} ${crop.size} ${crop.size}`));
for (const size of [192, 512]) {
  writeFileSync(out(`icon-${size}.png`), png(raster(full, size, { x: 0, y: 0, size: 512 }), size));
}
if (process.argv.includes("--preview")) {
  const dir = process.argv[process.argv.indexOf("--preview") + 1];
  for (const size of [16, 32, 48]) {
    writeFileSync(`${dir}/favicon-${size}.png`, png(raster(mark, size, crop), size));
  }
}
console.log("icons written");
