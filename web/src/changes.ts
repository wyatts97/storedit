// Puts what changed into the library the page already has, so that one file does not mean
// fetching a list of all of them. See internal/server/library.go.
import type { Library } from "./api.ts";

/** gone: files that went. set: files that are new or different, as they are now. */
export interface Changes { tag: string; gone: number[]; set: Library }

/** A new library, the same as the server would send whole. */
export function withChanges(lib: Library, { gone, set }: Changes): Library {
  const out: Library = { id: [], t: [], r: [], k: [], d: [], f: [], v: [], dirs: [] };
  const left = new Set([...gone, ...set.id]), folders = new Map<string, number>();
  // Folders are numbered in the order they come up, so one without files is no longer there.
  const put = (from: Library, known: Int32Array, i: number) => {
    let f = known[from.f[i]];
    if (f < 0) {
      const name = from.dirs[from.f[i]];
      f = folders.get(name) ?? -1;
      if (f < 0) { folders.set(name, f = out.dirs.length); out.dirs.push(name); }
      known[from.f[i]] = f;
    }
    out.id.push(from.id[i]); out.t.push(from.t[i]); out.r.push(from.r[i]); out.k.push(from.k[i]); out.d.push(from.d[i]); out.f.push(f); out.v.push(from.v[i]);
  };
  const old = new Int32Array(lib.dirs.length).fill(-1), fresh = new Int32Array(set.dirs.length).fill(-1);
  let n = 0;
  for (let i = 0; i < lib.id.length; i++) {
    if (left.has(lib.id[i])) continue;
    // Both have the newest first, and of the same second the highest number.
    while (n < set.id.length && (set.t[n] - lib.t[i] || set.id[n] - lib.id[i]) > 0) put(set, fresh, n++);
    put(lib, old, i);
  }
  while (n < set.id.length) put(set, fresh, n++);
  return out;
}
