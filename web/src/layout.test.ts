import assert from "node:assert/strict";
import { test } from "node:test";
import { GAP, layout, moved, rowAt, rowOf, runs } from "./layout.ts";

const DAY = 86400;
function library(n: number, perDay: number) {
  const t = Array.from({ length: n }, (_, i) => (20000 - Math.floor(i / perDay)) * DAY + 500);
  const r = Array.from({ length: n }, (_, i) => [1500, 667, 1778, 1000][i % 4]);
  return { lib: { t, r }, order: Int32Array.from({ length: n }, (_, i) => i) };
}

test("every picture appears once, in order, and full rows reach both edges", () => {
  const { lib, order } = library(997, 23);
  const l = layout(lib, order, 1000, 180);
  let next = 0, bottom = 0;
  for (let i = 0; i < l.count; i++) {
    assert.ok(l.top[i] >= bottom, "rows must not overlap");
    bottom = l.top[i] + l.height[i];
    if (l.start[i] === l.end[i]) continue;
    assert.equal(l.start[i], next);
    next = l.end[i];
    let w = GAP * (l.end[i] - l.start[i] - 1);
    for (let k = l.start[i]; k < l.end[i]; k++) w += (lib.r[k] / 1000) * l.height[i];
    assert.ok(w <= 1000.1, `row is ${w} wide`);
    if (l.height[i] < 180) assert.ok(w > 999.9, `full row is only ${w} wide`);
  }
  assert.equal(next, 997);
});

test("finding rows by position and by picture agrees with a plain search", () => {
  const { lib, order } = library(500, 11);
  const l = layout(lib, order, 700, 150);
  for (let y = 0; y < l.total; y += 37) {
    const r = rowAt(l, y);
    assert.ok(l.top[r] <= y && (r === l.count - 1 || l.top[r + 1] > y));
  }
  for (let i = 0; i < 500; i++) {
    const r = rowOf(l, i);
    assert.ok(l.start[r] <= i && i < l.end[r], `picture ${i} is not in row ${r}`);
  }
});

test("an empty library and a very narrow window are fine", () => {
  const { lib, order } = library(5, 5);
  assert.equal(layout(lib, new Int32Array(0), 800, 180).total, 0);
  assert.equal(layout(lib, order, 60, 180).count, 6);
});

test("another picture size keeps the spot between the fingers", () => {
  const { lib, order } = library(800, 17);
  const from = layout(lib, order, 900, 250);
  for (const target of [100, 150, 325, 425]) {
    const to = layout(lib, order, 900, target);
    for (let y = 0; y < from.total; y += 53) {
      const r = rowAt(from, y), there = moved(from, to, 450, y), n = rowAt(to, there);
      if (from.start[r] === from.end[r]) { assert.equal(to.start[n], from.start[r]); assert.ok(Math.abs(there - to.top[n] - y + from.top[r]) < 1e-6); continue; }
      let x = 0, k = from.start[r];
      while (k < from.end[r] - 1 && (x += (lib.r[k] / 1000) * from.height[r] + GAP) <= 450) k++;
      assert.ok(to.start[n] <= k && k < to.end[n], `picture ${k} is not where it was`);
    }
  }
});

test("days with few pictures share a row, and every date has room", () => {
  // Days of 1, 2, 1, 30, 1, 1 and 3 pictures, over and over.
  const t: number[] = [], sizes = [1, 2, 1, 30, 1, 1, 3];
  for (let d = 0; d < 70; d++) for (let k = 0; k < sizes[d % 7]; k++) t.push((20000 - d) * DAY + 500 - k);
  const lib = { t, r: t.map((_, i) => [1500, 667, 1778, 1000][i % 4]) }, order = Int32Array.from(t, (_, i) => i);
  const share = { label: 200, gap: 24, first: 760, least: 0.8 }, l = layout(lib, order, 1200, 250, undefined, share), day = (k: number) => Math.floor(t[k] / DAY);
  assert.ok(l.total < layout(lib, order, 1200, 250).total * 0.85);
  let next = 0, shared = 0;
  for (let r = 0; r < l.count; r++) {
    if (l.start[r] !== l.end[r]) {
      assert.equal(l.start[r], next);
      next = l.end[r];
      for (let k = l.start[r]; k < l.end[r]; k++) {
        const right = l.x[k] + (lib.r[k] / 1000) * l.height[r];
        assert.ok(right <= 1200.1, `picture ${k} ends at ${right}`);
        if (k + 1 < l.end[r]) assert.ok(l.x[k + 1] >= right + GAP - 0.1, `pictures ${k} and ${k + 1} overlap`);
      }
      continue;
    }
    const all = runs(l, r);
    if (all.length > 1) shared++;
    all.forEach(([from, to], n) => {
      assert.equal(from, n ? all[n - 1][1] : l.start[r]);
      for (let k = from; k < to; k++) assert.equal(day(k), day(from));
      assert.notEqual(day(from), to < t.length ? day(to) : -1);
      if (n) assert.ok(l.x[from] - l.x[all[n - 1][0]] >= share.label + share.gap - 0.1);
      assert.ok(l.x[from] + share.label <= (r ? 1200 : n ? share.first : 1200));
    });
  }
  assert.equal(next, t.length);
  assert.ok(shared > 5);
  for (let k = 0; k < t.length; k++) { const r = rowOf(l, k); assert.ok(l.start[r] <= k && k < l.end[r]); }
  // The same spot in another size is the same picture.
  const to = layout(lib, order, 1200, 100, undefined, share);
  for (let r = 0; r < l.count; r++) for (let k = l.start[r]; k < l.end[r]; k++) {
    const n = rowAt(to, moved(l, to, l.x[k] + 1, l.top[r] + 5));
    assert.ok(to.start[n] <= k && k < to.end[n]);
  }
});
