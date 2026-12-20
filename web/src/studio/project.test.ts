import assert from "node:assert/strict";
import { test } from "node:test";
import { change, detach, empty, end, find, layers, length, loud, pace, put, rate, remove, shift, snap, sounds, split, trim, type Clip, type Project } from "./project.ts";

const clip = (id: string, at: number, len: number, more: Partial<Clip> = {}): Clip => ({ id, kind: "video", file: 1, name: id, at, len, from: 2, source: 20, w: 1920, h: 1080, ...more });
const of = (...l: [Clip, number][]) => l.reduce((p, [c, t]) => put(p, c, t), empty());
const shape = (p: Project) => p.tracks.map((t) => t.clips.map((c) => `${c.id}:${c.at}-${end(c)}`).join(" "));
const set = (...l: string[]) => new Set(l);

test("a clip without room gets a track above, and nothing else moves", () => {
  const p = of([clip("a", 0, 60), 0], [clip("b", 60, 30), 0], [clip("c", 30, 60), 0]);
  assert.deepEqual(shape(p), ["c:30-90", "a:0-60 b:60-90"]);
});

test("sound always lies under pictures", () => {
  let p = of([clip("s", 0, 60, { kind: "sound" }), 0], [clip("a", 0, 60), 5]);
  assert.deepEqual(p.tracks.map((t) => t.kind), ["picture", "sound"]);
  p = put(p, clip("t", 10, 20, { kind: "sound" }), 0);
  assert.deepEqual(shape(p), ["a:0-60", "t:10-30", "s:0-60"]);
});

test("moving the last clip away removes its track", () => {
  const p = of([clip("a", 0, 60), 0], [clip("b", 0, 60), 0]);
  assert.deepEqual(shape(put(p, find(p, "b")!, 1, 60)), ["a:0-60 b:60-120"]);
});

test("trimming stops at the file and at the clip beside it", () => {
  let p = of([clip("a", 90, 60), 0], [clip("b", 200, 60), 0]);
  assert.equal(find(trim(p, "a", "end", 999), "a")!.len, 110); // the next clip
  assert.equal(end(find(trim(p, "b", "end", 9999), "b")!), 200 + 18 * 30); // the file
  const a = find(trim(p, "a", "start", 0), "a")!;
  assert.deepEqual([a.at, a.len, a.from], [30, 120, 0]); // two seconds were left before it
  p = trim(p, "a", "start", 105);
  assert.deepEqual([find(p, "a")!.from, find(p, "a")!.len], [2.5, 45]);
  assert.equal(find(trim(p, "a", "start", 900), "a")!.len, 1);
});

test("both halves of a split show what was there", () => {
  const p = split(of([clip("a", 30, 90, { speed: 2, fadeIn: 5, fadeOut: 6 }), 0]), set("a"), 60), [a, b] = p.tracks[0].clips;
  assert.deepEqual([a.at, a.len, a.from, a.fadeIn, a.fadeOut], [30, 30, 2, 5, undefined]);
  assert.deepEqual([b.at, b.len, b.from, b.fadeIn, b.fadeOut], [60, 60, 4, undefined, 6]);
  assert.deepEqual(shape(split(p, set("a"), 30)), shape(p)); // at its edge there is nothing to cut
});

test("removing can close the gap, on that track only", () => {
  const p = of([clip("a", 0, 30), 0], [clip("b", 30, 30), 0], [clip("c", 70, 30), 0], [clip("d", 40, 30), 0]);
  assert.deepEqual(shape(remove(p, set("b"))), ["d:40-70", "a:0-30 c:70-100"]);
  assert.deepEqual(shape(remove(p, set("b"), true)), ["d:40-70", "a:0-30 c:40-70"]);
});

test("several clips move together or not at all", () => {
  const p = of([clip("a", 10, 30), 0], [clip("b", 60, 30), 0], [clip("c", 100, 30), 0]);
  assert.deepEqual(shape(shift(p, set("a", "b"), -50)), ["a:0-30 b:50-80 c:100-130"]);
  assert.equal(shift(p, set("a", "b"), 20), p);
});

test("slower makes a clip longer and what follows moves along", () => {
  const p = pace(of([clip("a", 0, 60), 0], [clip("b", 70, 30), 0]), "a", 0.5);
  assert.deepEqual(shape(p), ["a:0-120 b:120-150"]);
  assert.deepEqual(shape(pace(p, "a", 2)), ["a:0-30 b:120-150"]);
});

test("a detached sound lies under its video at the same place", () => {
  const p = detach(of([clip("a", 12, 60, { speed: 2 }), 0]), "a"), [v, s] = p.tracks.map((t) => t.clips[0]);
  assert.equal(v.volume, 0);
  assert.deepEqual([s.kind, s.at, s.len, s.from, s.speed, s.w], ["sound", 12, 60, 2, 2, undefined]);
});

test("a blend shows both clips, and goes away when they part", () => {
  const p = change(of([clip("a", 0, 60), 0], [clip("b", 60, 60), 0]), "b", { blend: { kind: "fade", len: 10 } });
  assert.deepEqual(layers(p, 59).map((l) => l.clip.id), ["a"]);
  assert.deepEqual(layers(p, 64).map((l) => [l.clip.id, l.alpha]), [["a", 1], ["b", 0.45]]);
  assert.deepEqual(layers(p, 70).map((l) => l.clip.id), ["b"]);
  assert.equal(find(put(p, find(p, "b")!, 0, 80), "b")!.blend, undefined);
  assert.equal(find(change(p, "a", { len: 4, at: 56 }), "b")!.blend!.len, 4);
});

test("the top track is drawn last, and hidden ones are not drawn", () => {
  const p = of([clip("a", 0, 60), 0], [clip("b", 0, 60), 0]);
  assert.deepEqual(layers(p, 5).map((l) => l.clip.id), ["a", "b"]);
  assert.deepEqual(layers({ ...p, tracks: p.tracks.map((t, i) => ({ ...t, off: i === 0 })) }, 5).map((l) => l.clip.id), ["a"]);
});

test("snapping picks the nearest edge, loudness follows the fades", () => {
  const p = of([clip("a", 0, 60), 0], [clip("b", 100, 30), 0]);
  assert.deepEqual(snap(p, [64, 94], 8, set("c")), { by: -4, to: 60 });
  assert.equal(snap(p, [75], 8, set()), null);
  const c = clip("a", 0, 60, { volume: 0.5, fadeIn: 10, fadeOut: 20 });
  assert.deepEqual([0, 5, 30, 50, 60].map((f) => loud(c, f)), [0, 0.25, 0.5, 0.25, 0]);
  assert.equal(length(p), 130);
});

test("sounds cross over while pictures blend", () => {
  const p = change(of([clip("a", 0, 60), 0], [clip("b", 60, 60, { volume: 0.5 }), 0], [clip("m", 0, 200, { kind: "sound" }), 0]), "b", { blend: { kind: "fade", len: 10 } });
  assert.deepEqual(sounds(p, 62.5).map((s) => [s.clip.id, s.volume]), [["a", 0.75], ["b", 0.125], ["m", 1]]);
  assert.deepEqual(sounds(p, 150).map((s) => s.clip.id), ["m"]);
});

test("another frame rate keeps every moment, and clips that touched still touch", () => {
  const p = rate(of([clip("a", 0, 31), 0], [clip("b", 31, 45, { blend: { kind: "fade", len: 10 }, fadeOut: 15 }), 0]), 25);
  assert.deepEqual(shape(p), ["a:0-26 b:26-63"]);
  assert.equal(find(p, "b")!.blend!.len, 8);
  assert.equal(find(p, "b")!.fadeOut, 13);
  assert.equal(p.fps, 25);
});

test("a clip can be given a track of its own between two others", () => {
  const p = of([clip("a", 0, 60), 0], [clip("b", 0, 60), 0]);
  assert.deepEqual(shape(put(p, clip("c", 90, 30), 1, 90, true)), ["b:0-60", "c:90-120", "a:0-60"]);
  assert.deepEqual(shape(put(p, find(p, "b")!, 2, 0, true)), ["a:0-60", "b:0-60"]);
});
