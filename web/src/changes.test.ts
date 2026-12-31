import assert from "node:assert/strict";
import { test } from "node:test";
import type { Library } from "./api.ts";
import { withChanges } from "./changes.ts";

interface One { id: number; t: number; v: number; dir: string }

/** As the server puts it together. */
function list(files: One[]): Library {
  const l: Library = { id: [], t: [], r: [], k: [], d: [], f: [], v: [], dirs: [] };
  for (const o of [...files].sort((a, b) => b.t - a.t || b.id - a.id)) {
    if (!l.dirs.includes(o.dir)) l.dirs.push(o.dir);
    l.id.push(o.id); l.t.push(o.t); l.r.push(1500); l.k.push(1 + o.id % 2); l.d.push(0); l.f.push(l.dirs.indexOf(o.dir)); l.v.push(o.v);
  }
  return l;
}

test("changes give the same list as fetching all of it", () => {
  let seed = 7;
  const any = (n: number) => (seed = seed * 48271 % 2147483647) % n;
  let files: One[] = Array.from({ length: 60 }, (_, i) => ({ id: i + 1, t: any(20), v: 1, dir: `d${any(5)}` })), next = 61;
  let page = list(files);
  for (let round = 0; round < 200; round++) {
    const gone: number[] = [], set: One[] = [];
    for (let k = any(4); k >= 0; k--) {
      const o = files[any(files.length)], how = any(4);
      if (how === 0) set.push({ id: next++, t: any(22), v: 1, dir: `d${any(9)}` });
      else if (o && !gone.includes(o.id) && !set.some((s) => s.id === o.id)) {
        if (how === 1) gone.push(o.id);
        else set.push({ ...o, t: how === 2 ? any(22) : o.t, v: o.v + 1, dir: `d${any(9)}` });
      }
    }
    files = [...files.filter((o) => !gone.includes(o.id) && !set.some((s) => s.id === o.id)), ...set];
    page = withChanges(page, { tag: "", gone, set: list(set) });
    assert.deepEqual(page, list(files));
  }
});

test("changes can fill an empty library and empty a full one", () => {
  const one = list([{ id: 1, t: 5, v: 1, dir: "a" }]), none = list([]);
  assert.deepEqual(withChanges(none, { tag: "", gone: [], set: one }), one);
  assert.deepEqual(withChanges(one, { tag: "", gone: [1], set: none }), none);
});
