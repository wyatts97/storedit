import assert from "node:assert/strict";
import { test } from "node:test";
import type { Facts, Item } from "./api.ts";
import { brief, picture, rate, shape, sizeOf } from "./facts.ts";

const item = (x: Partial<Item>) => ({ name: "IMG_1.MOV", kind: 2, w: 3840, h: 2160, size: 412e6, durationMs: 72_400, edit: 0, ...x }) as Item;
const facts: Facts = { size: 0, codec: "hevc", fps: 59.94, hdr: true, bits: 0, camera: "", taken: 0, live: false };

test("names the usual sizes of videos, upright too", () => {
  assert.equal(shape(3840, 2160, true), "4K");
  assert.equal(shape(1080, 1920, true), "1080p");
  assert.equal(shape(1920, 886, true), "1920 × 886");
  assert.equal(shape(1080, 1080, true), "1080 × 1080");
  assert.equal(shape(3840, 2160, false), "3840 × 2160");
  assert.equal(shape(0, 0, true), "");
});

test("says what a file is", () => {
  assert.equal(picture(item({}), facts), "4K, 60 fps, HEVC, HDR");
  assert.equal(picture(item({}), null), "4K");
  assert.equal(picture(item({ kind: 1, name: "a.jpg", w: 4032, h: 3024 }), null), "4032 × 3024, JPEG");
  assert.equal(picture(item({ kind: 1, name: "a.jpg", w: 40, h: 30, edit: 3 }), null), "40 × 30");
  assert.equal(brief(item({})), "412 MB, 4K, 1:12");
  assert.equal(brief(item({ kind: 1, name: "a.jpg", w: 40, h: 30, size: 2400 })), "2.4 KB, 40 × 30");
});

test("an edited video has a size of its own", () => {
  assert.equal(sizeOf(item({ edit: 1 }), null), "");
  assert.equal(sizeOf(item({ edit: 1 }), { ...facts, size: 5e6 }), "5.0 MB");
});

test("rates", () => {
  assert.deepEqual([rate(812_400), rate(3_000_000), rate(9_450_000), rate(45_800_000)], ["812 kbit/s", "3 Mbit/s", "9.4 Mbit/s", "46 Mbit/s"]);
});
