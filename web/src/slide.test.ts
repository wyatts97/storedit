import assert from "node:assert/strict";
import { test } from "node:test";
import type { Library } from "./api.ts";
import { layout } from "./layout.ts";
import { shift, spots } from "./slide.ts";

const DAY = 86400;
const drawn = (files: [id: number, day: number][]) => {
  const lib = { id: files.map((f) => f[0]), t: files.map((f) => f[1] * DAY), r: files.map(() => 1000) } as Library;
  return { lib, l: layout(lib, Int32Array.from(files, (_, i) => i), 400, 100) };
};
// Three and a bit to a row: four square pictures fill one.
const old = drawn([...Array(4)].map((_, k): [number, number] => [k + 1, 9]).concat([...Array(40)].map((_, k): [number, number] => [k + 10, 5])));

test("what someone looks at stays where it is when files arrive above it", () => {
  const now = drawn([[100, 9], ...old.lib.id.map((id, k): [number, number] => [id, old.lib.t[k] / DAY])]);
  const y = old.l.top[6], by = shift(old, now, y, 300), was = spots(old, y, y + 1), id = [...was.keys()].find((k) => typeof k === "number")!;
  assert.ok(by > 0);
  assert.equal(spots(now, 0, 1e6).get(id)!.y, was.get(id)!.y + by);
});

test("files that arrive below it move nothing", () => {
  const now = drawn([...old.lib.id.map((id, k): [number, number] => [id, old.lib.t[k] / DAY]), [100, 1]]);
  assert.equal(shift(old, now, 0, 300), 0);
});

test("if the first one went away, the next one stays", () => {
  const files = old.lib.id.map((id, k): [number, number] => [id, old.lib.t[k] / DAY]);
  assert.equal(shift(old, drawn(files.filter((f) => f[0] !== 1)), 0, 300), 0);
  assert.equal(shift(old, drawn([[500, 9]]), 0, 300), 0);
});

test("headings go by their day", () => {
  const s = spots(old, 0, 1e6);
  assert.ok(s.has("day 9") && s.has("day 5") && s.size === 46);
});
