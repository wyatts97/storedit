import assert from "node:assert/strict";
import { test } from "node:test";
import { GAP, layout, moved, rowAt, rowOf } from "./layout.ts";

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
      const r = rowAt(from, y), there = moved(lib, from, to, 450, y), n = rowAt(to, there);
      if (from.start[r] === from.end[r]) { assert.equal(to.start[n], from.start[r]); assert.ok(Math.abs(there - to.top[n] - y + from.top[r]) < 1e-6); continue; }
      let x = 0, k = from.start[r];
      while (k < from.end[r] - 1 && (x += (lib.r[k] / 1000) * from.height[r] + GAP) <= 450) k++;
      assert.ok(to.start[n] <= k && k < to.end[n], `picture ${k} is not where it was`);
    }
  }
});
