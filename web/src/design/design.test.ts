import assert from "node:assert/strict";
import { test } from "node:test";
import { add, cropTo, empty, find, onPhoto, original, remove, reorder, resize, size, sizeOf, sprite, step, under, wide, type Item } from "./design.ts";
import { rings } from "./erase.ts";

const photo = (id: string, w = 4000, h = 3000): Item => ({ id, kind: "photo", name: id, file: 1, w, h });
const close = (a: number, b: number) => assert.ok(Math.abs(a - b) < 1e-6, `${a} is not ${b}`);

test("a photo fits the frame, and its size follows the crop", () => {
  const d = empty(1280, 720), p = photo("a");
  assert.deepEqual(size(d, p), [960, 720]);
  assert.deepEqual(size(d, { ...p, scale: 2, crop: [0.25, 0, 0.25, 0.5] }), [960, 720]);
});

test("layers are listed top first and move as asked", () => {
  let d = empty();
  for (const k of ["a", "b", "c"]) d = add(d, photo(k));
  assert.deepEqual(d.items.map((i) => i.id), ["c", "b", "a"]);
  assert.deepEqual(reorder(d, "c", 2).items.map((i) => i.id), ["b", "a", "c"]);
  assert.deepEqual(step(d, new Set(["a"]), -1).items.map((i) => i.id), ["c", "a", "b"]);
  assert.deepEqual(step(d, new Set(["c", "b"]), 1).items.map((i) => i.id), ["a", "c", "b"]);
  assert.equal(step(d, new Set(["c"]), -1).items[0].id, "c", "the top one stays on top");
  assert.deepEqual(remove(d, new Set(["b"])).items.map((i) => i.id), ["c", "a"]);
});

test("cropping a side keeps the rest of the photo where it was", () => {
  const d = empty(1280, 720), p = { ...photo("a"), x: 0.5, y: 0.5 }, [w] = size(d, p);
  const left = 0.5 * d.w - w / 2, right = 0.5 * d.w + w / 2;
  const c = { ...p, ...cropTo(d, p, 0, 0.25) }, [cw] = size(d, c);
  close((c.x ?? 0.5) * d.w + cw / 2, right);
  close(cw, w * 0.75);
  const turned = { ...p, turn: 90 }, t = { ...turned, ...cropTo(d, turned, 0, 0.25) };
  close((t.x ?? 0.5) * d.w, 0.5 * d.w);
  close((t.y ?? 0.5) * d.h - 0.5 * d.h, (w * 0.25) / 2);
  assert.equal(cropTo(d, c, 0, 0).crop, undefined);
  assert.equal(cropTo(d, p, 2, 0.99).crop![2], 0.95, "a twentieth stays");
  void left;
});

test("another size keeps layers in proportion to the short side", () => {
  let d = add(empty(1280, 720), photo("a"));
  d = add(d, { id: "s", kind: "shape", name: "s", w: 360, h: 72 });
  const r = resize(d, 1080, 1920);
  close(size(r, find(r, "a")!)[0] / 1080, size(d, find(d, "a")!)[0] / 720);
  assert.deepEqual([find(r, "s")!.w, find(r, "s")!.h], [540, 108]);
  assert.deepEqual([resize(d, 1, 99999).w, resize(d, 1, 99999).h], [16, 8000]);
});

test("a photo that fills the design still does in another size, and comes back as it was", () => {
  const d = add(empty(...sizeOf(photo("a"))), photo("a"));
  assert.deepEqual([d.w, d.h], [4000, 3000]);
  assert.deepEqual(sizeOf({ w: 12000, h: 9000 }), [8000, 6000]);
  const t = resize(d, 1280, 720);
  size(t, t.items[0]).forEach((v, n) => close(v, [1280, 960][n]));
  assert.deepEqual(original(t), [4000, 3000]);
  size(resize(t, 4000, 3000), resize(t, 4000, 3000).items[0]).forEach((v, n) => close(v, [4000, 3000][n]));
  const low = { ...t, items: [{ ...t.items[0], y: 1 - 960 / 720 / 2 }] }, s = resize(low, 1080, 1080), [w, h] = size(s, s.items[0]); // moved down to its lower edge
  assert.ok(w >= 1080 - 1e-6 && h >= 1080 - 1e-6);
  close(s.items[0].y! * 1080 + h / 2, 1080);
});

test("a point lies on a layer by its turned box", () => {
  const d = empty(1000, 1000), s: Item = { id: "s", kind: "shape", name: "s", w: 400, h: 100, turn: 90 };
  assert.ok(under(d, s, 500, 690));
  assert.ok(!under(d, s, 690, 500));
});

test("the eraser finds its place on a photo that is moved, turned and cropped", () => {
  const d = empty(1000, 1000), p: Item = { ...photo("a", 400, 200), scale: 0.5, x: 0.6, y: 0.4 };
  assert.equal(wide(d, p), 500);
  onPhoto(d, p, 600, 400).forEach((v) => close(v, 0.5));
  onPhoto(d, p, 350, 275).forEach((v) => close(v, 0));
  const turned = onPhoto(d, { ...p, turn: 90 }, 600, 650); // its right side is down now
  close(turned[0], 1);
  close(turned[1], 0.5);
  const c = { ...p, ...cropTo(d, p, 0, 0.5) }; // what is left stays where it was
  const [x, y] = onPhoto(d, c, 600, 400);
  close(x, 0.5);
  close(y, 0.5);
  assert.equal(wide(d, c), 500);
});

test("the rings of a soft stroke fade evenly and leave nothing in the middle", () => {
  assert.deepEqual(rings(50, 0), [[50, 1]]);
  const l = rings(100, 0.6);
  let left = 1;
  l.forEach(([w, a], n) => { left *= 1 - a; close(left, 1 - (n + 1) / l.length); assert.ok(w <= 100 && w > 40); });
  close(left, 0);
});

test("a sprite carries the crop, the mask in pixels and hiding", () => {
  const d = empty(1280, 720), p: Item = { ...photo("a"), crop: [0.1, 0, 0.3, 0.5], mask: { shape: "round", corner: 0.1, fade: { to: "down", length: 0.5 } } };
  const s = sprite(d, p);
  [0.1, 0, 0.6, 0.5].forEach((v, k) => close(s.part![k], v));
  close(s.cut!.corner!, 0.1 * Math.min(s.w, s.h));
  assert.deepEqual([s.cut!.fade!.x, s.cut!.fade!.y], [0, 1]);
  assert.equal(sprite(d, { ...p, hidden: true }).alpha, 0);
  const shape = sprite(d, { id: "s", kind: "shape", name: "s", w: 10, h: 10, fill: "#ff0000", lineWidth: 0.01 });
  assert.equal(shape.pic, undefined);
  close(shape.lineWidth!, 7.2);
});
