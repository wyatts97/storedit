import assert from "node:assert/strict";
import { test } from "node:test";
import { far, MOST, zoomed } from "./near.ts";

const size: [number, number] = [800, 450], room: [number, number] = [800, 600];

test("the spot under the pointer stays there", () => {
  const spot: [number, number] = [200, -100], n = zoomed(far, 2, spot, [0, 0], size, room), m = zoomed(n, 1.5, spot, [0, 0], size, room);
  for (const { z, x, y } of [n, m]) assert.deepEqual([(spot[0] - x) / z, (spot[1] - y) / z].map(Math.round), spot);
});

test("a picture cannot be moved out of sight", () => {
  const n = zoomed(zoomed(far, 2, [0, 0], [0, 0], size, room), 1, [0, 0], [5000, -5000], size, room);
  assert.deepEqual(n, { z: 2, x: 400, y: -150 });
  assert.equal(zoomed(n, 1, [0, 0], [5000, 0], size, room, 40).x, 440);
});

test("it is never smaller than its room, nor closer than makes sense", () => {
  assert.deepEqual(zoomed({ z: 1.2, x: 50, y: 0 }, 0.5, [0, 0], [0, 0], size, room), far);
  assert.equal(zoomed(far, 100, [0, 0], [0, 0], size, room).z, MOST);
});
