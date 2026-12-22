import assert from "node:assert/strict";
import { test } from "node:test";
import type { Details } from "./api.ts";
import { align, arrange, everything, heads, needsDetails, newest, passes, type By } from "./sorting.ts";

const DAY = 86400, day = (s: string) => Date.parse(s) / 1000;
// Newest first, as the server sends it.
const lib = { id: [5, 4, 3, 2, 1], t: [day("2026-03-02") + 50000, day("2026-03-01"), day("2025-12-31") + DAY - 1, day("2025-12-31"), day("2020-01-01")], k: [2, 1, 2, 1, 2], d: [900, 0, 100, 0, 900] };
// In another order, and with a file the page does not show.
const details: Details = { id: [1, 2, 3, 4, 5, 9], s: [2_000_000, 300, 45_000, 300, 700_000, 1], x: [2, 0, 1, 1, 2, 0], n: [4, 0, 3, 1, 2, 5], types: ["HEIC", "JPEG", "MP4"], a: [0b0001, 0b0010, 0b0100, 0, 0b0110, 0], autos: ["4K", "1080p", "HDR", "Edited"], starts: [{ letter: "0–9", at: 0 }, { letter: "I", at: 2 }] };
const x = align(lib, details), all = Int32Array.from([0, 1, 2, 3, 4]);
const ids = (by: By, up: boolean, order = all) => Array.from(arrange(lib, order, { by, up }, x), (i) => lib.id[i]);

test("every order goes both ways, and files that are alike stay newest first", () => {
  assert.deepEqual(ids("date", false), [5, 4, 3, 2, 1]);
  assert.deepEqual(ids("date", true), [1, 2, 3, 4, 5]);
  assert.deepEqual(ids("size", false), [1, 5, 3, 4, 2]);
  assert.deepEqual(ids("size", true), [4, 2, 3, 5, 1]);
  assert.deepEqual(ids("type", true), [2, 4, 3, 5, 1]);
  assert.deepEqual(ids("name", true), [2, 4, 5, 3, 1]);
  assert.deepEqual(ids("name", false), [1, 3, 5, 4, 2]);
  assert.deepEqual(ids("size", false, Int32Array.from([1, 4])), [1, 4], "of a part of the library");
  assert.deepEqual(ids("size", false, new Int32Array(0)), []);
});

test("photos come after videos by length, whichever way", () => {
  assert.deepEqual(ids("length", false), [5, 1, 3, 4, 2]);
  assert.deepEqual(ids("length", true), [3, 5, 1, 4, 2]);
});

test("videos of unknown length come between the others and the photos", () => {
  const l = { t: [5, 4, 3, 2], k: [2, 1, 2, 2], d: [0, 0, 100, 900] }, order = Int32Array.from([0, 1, 2, 3]);
  assert.deepEqual([...arrange(l, order, { by: "length", up: true }, null)], [2, 3, 0, 1]);
  assert.deepEqual([...arrange(l, order, { by: "length", up: false }, null)], [3, 2, 0, 1]);
  const h = heads(l, { by: "length", up: true }, null)!;
  assert.deepEqual([h.head(0), h.here(0), h.head(1)], ["Unknown length", "Unknown", "Photos"]);
  assert.equal(new Set([h.of(0), h.of(1), h.of(2)]).size, 3);
  const short = passes(l, { ...everything, shorter: "5" }, null)!;
  assert.deepEqual(l.d.map((_, i) => short(i)), [false, false, true, true]);
});

test("filters keep what lies between, ends included", () => {
  const kept = (f: Partial<typeof everything>) => { const ok = passes(lib, { ...everything, ...f }, x)!; return lib.id.filter((_, i) => ok(i)); };
  assert.equal(passes(lib, everything, x), null);
  assert.deepEqual(kept({ after: "2025-12-31", before: "2025-12-31" }), [3, 2]);
  assert.deepEqual(kept({ after: "2026-03-01" }), [5, 4]);
  assert.deepEqual(kept({ over: "45" }), [5, 3, 1]);
  assert.deepEqual(kept({ over: "0.1", under: "700" }), [5, 4, 3, 2]);
  assert.deepEqual(kept({ longer: "1.5" }), [5, 1]);
  assert.deepEqual(kept({ shorter: "1" }), [3], "photos have no length");
  assert.deepEqual(kept({ types: ["MP4", "HEIC"], under: "1000" }), [5, 2]);
  assert.deepEqual(kept({ autos: ["4K", "1080p"] }), [5, 2, 1], "any of the sizes");
  assert.deepEqual(kept({ autos: ["4K", "1080p", "HDR"] }), [5], "and all of the others");
  assert.deepEqual(kept({ autos: ["Edited"] }), []);
});

test("the library alone is enough for dates and lengths", () => {
  assert.ok(!needsDetails(newest, everything) && !needsDetails({ by: "length", up: true }, { ...everything, after: "2020-01-01", longer: "1" }));
  assert.ok(needsDetails({ by: "size", up: true }, everything) && needsDetails(newest, { ...everything, types: ["MP4"] }));
  assert.equal(arrange(lib, all, { by: "size", up: true }, null), all, "until the rest is here");
});

test("headings follow the order", () => {
  const said = (by: By) => { const h = heads(lib, { by, up: false }, x)!; return Array.from(arrange(lib, all, { by, up: false }, x), (i) => h.head(i)); };
  assert.deepEqual(said("size"), ["1 to 5 GB", "500 MB to 1 GB", "10 to 100 MB", "Under 1 MB", "Under 1 MB"]);
  assert.deepEqual(said("length"), ["1 to 5 minutes", "1 to 5 minutes", "Under a minute", "Photos", "Photos"]);
  assert.deepEqual(said("name"), ["I", "I", "I", "0–9", "0–9"]);
  assert.deepEqual(said("type"), ["MP4", "MP4", "JPEG", "JPEG", "HEIC"]);
  assert.equal(heads(lib, newest, x), null);
});
