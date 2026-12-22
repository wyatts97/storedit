import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { apply, auto, back, copies, equal, fit, look, mirror, shaped, split, tidy, turnRight, type Box, type Recipe } from "./recipe.ts";

interface Sample { recipe: Recipe; looks: number[][]; points: number[][] }
const samples: Sample[] = JSON.parse(readFileSync(new URL("../../../internal/edit/testdata/looks.json", import.meta.url), "utf8"));
const colours = [[0, 0, 0], [20, 40, 90], [128, 128, 128], [200, 120, 60], [240, 250, 235], [255, 255, 255]];
const spots = [[0, 0], [1, 0], [0.25, 0.5], [1, 1]];
const from = (m: number[], [x, y]: number[]) => [m[0] * x + m[1] * y + m[2], m[3] * x + m[4] * y + m[5]];

test("the browser and the server agree", () => {
  assert.ok(samples.length > 10);
  for (const s of samples) {
    const p = new Uint8ClampedArray(colours.flatMap((c) => [...c, 255]));
    apply(look(s.recipe), p);
    // One step of 255 is rounding: the server counts with fewer decimals.
    s.looks.flat().forEach((v, i) => assert.ok(Math.abs(p[i + Math.floor(i / 3)] - v) <= 1, `${JSON.stringify(s.recipe)}: ${p[i + Math.floor(i / 3)]}, server ${v}`));
    const m = back(s.recipe, 400, 300);
    // The server moves a crop onto whole pixels.
    s.points.forEach((want, i) => from(m, spots[i]).forEach((v, k) => assert.ok(Math.abs(v - want[k]) < 1 / 300, `${JSON.stringify(s.recipe)} ${spots[i]}: ${v}, server ${want[k]}`)));
  }
});

test("turning four times or mirroring twice changes nothing", () => {
  const r: Recipe = { turn: 1, tilt: 7, crop: [0.2, 0.3, 0.4, 0.5] };
  const near = (a: Recipe, b: Recipe) => { const p = back(a, 400, 300), q = back(b, 400, 300); p.forEach((v, i) => assert.ok(Math.abs(v - q[i]) < 1e-9)); };
  near(turnRight(turnRight(turnRight(turnRight(r)))), r);
  near(mirror(mirror(r)), r);
  // The right edge of the mirrored picture is the left edge of this one.
  const a = from(back(mirror(r), 400, 300), [1, 0.25]), b = from(back(r, 400, 300), [0, 0.25]);
  a.forEach((v, i) => assert.ok(Math.abs(v - b[i]) < 1e-9));
  // After a turn to the right, the top left corner used to be at the bottom left.
  const c = from(back(turnRight(r), 400, 300), [0, 0]), d = from(back(r, 400, 300), [0, 1]);
  c.forEach((v, i) => assert.ok(Math.abs(v - d[i]) < 1e-9));
});

test("a video is copied unless its picture changes", () => {
  for (const r of [{}, { turn: 1, mute: true }, { parts: [[1, 2]], exposure: 0, filter: "mono", strength: 0 }] as Recipe[]) assert.ok(copies(r), JSON.stringify(r));
  for (const r of [{ warmth: 5 }, { filter: "mono", strength: 40 }, { speed: 2 }, { flip: true }] as Recipe[]) assert.ok(!copies(r), JSON.stringify(r));
});

test("a tilted picture always covers its crop", () => {
  for (const tilt of [-45, -20, -1, 3, 30, 45]) for (const turn of [0, 1]) for (const crop of [[0, 0, 1, 1], [0.6, 0.7, 0.4, 0.3], [0, 0.4, 0.1, 0.2], [0.9, 0, 0.1, 0.1]] as Box[]) {
    const w = turn ? 300 : 400, h = turn ? 400 : 300, c = fit(crop, tilt, w, h), m = back({ tilt, turn, crop: c }, 400, 300);
    assert.ok(c[2] > 0 && c[3] > 0 && c[2] <= crop[2] + 1e-9);
    for (const p of [[0, 0], [0, 1], [1, 0], [1, 1]]) for (const v of from(m, p)) assert.ok(v > -1e-6 && v < 1 + 1e-6, `${tilt} ${crop} ${v}`);
  }
  const square = shaped(1, 400, 300, 0);
  assert.ok(Math.abs(square[2] * 400 - square[3] * 300) < 1e-9 && square[3] === 1);
});

test("edits that change nothing are empty", () => {
  assert.ok(equal({ exposure: 0, crop: [0, 0, 1, 1], speed: 1, filter: "warm", strength: 0, exact: true }, {}));
  assert.deepEqual(tidy({ parts: [[1, 2]], exact: true }), { exact: true, parts: [[1, 2]] });
  assert.deepEqual(split([[0, 4], [6, 9]], 7), [[0, 4], [6, 7], [7, 9]]);
  assert.deepEqual(split([[0, 4]], 5), [[0, 4]]);
});

test("auto brightens a dark picture and leaves a good one nearly alone", () => {
  const dark = new Uint8ClampedArray(4000).map((_, i) => (i / 4000) * 80), good = new Uint8ClampedArray(4000).map((_, i) => (i / 4000) * 250);
  assert.ok(auto(dark).exposure! > 30);
  assert.ok(Math.abs(auto(good).exposure!) < 15);
});
