// What a studio project is and how it is changed. Nothing here draws or plays.
// internal/clip/timeline.go reads the same on the server, which makes the finished video.
//
// Places on the timeline are whole frames, so the preview and the finished video
// cut at the same picture. Places inside a file are seconds, as files have frame
// rates of their own.
import type { Recipe } from "../edit/recipe.ts";

export type Kind = "video" | "photo" | "text" | "sound";
export type Blend = "fade" | "black" | "slide" | "push";

export interface Words {
  text: string;
  font: string;
  /** Height of a line, as a part of the frame's short side. */
  size: number;
  weight: number;
  colour: string;
  align: "left" | "center" | "right";
  /** Colour of the box behind the words, if any. */
  box?: string;
  shadow?: boolean;
  outline?: string;
}

export interface Clip {
  id: string;
  kind: Kind;
  /** The library file. Text has none. */
  file?: number;
  name: string;
  /** First frame on the timeline, and how many frames it lasts. */
  at: number;
  len: number;
  /** Where in the file it starts, and how long the file is, in seconds. */
  from?: number;
  source?: number;
  /** Size of the picture in the file. */
  w?: number;
  h?: number;
  speed?: number;
  /** 1 is as recorded. */
  volume?: number;
  /** Frames of sound and picture fading. */
  fadeIn?: number;
  fadeOut?: number;
  /** Middle of the picture, as parts of the frame. */
  x?: number;
  y?: number;
  /** 1 fits the picture inside the frame. */
  scale?: number;
  /** Degrees clockwise. */
  turn?: number;
  opacity?: number;
  look?: Recipe;
  words?: Words;
  /** How it takes over from the clip that ends where it starts. */
  blend?: { kind: Blend; len: number };
}

export interface Track { id: string; kind: "picture" | "sound"; off?: boolean; clips: Clip[] }
/** Tracks are listed as they are shown: the first one lies on top. */
export interface Project { studio: 1; w: number; h: number; fps: number; tracks: Track[] }

export const id = () => Array.from(crypto.getRandomValues(new Uint8Array(6)), (b) => b.toString(16).padStart(2, "0")).join("");
export const empty = (w = 1920, h = 1080, fps = 30): Project => ({ studio: 1, w, h, fps, tracks: [] });
export const end = (c: Clip) => c.at + c.len;
export const length = (p: Project) => p.tracks.reduce((m, t) => t.clips.reduce((n, c) => Math.max(n, end(c)), m), 0);
export const find = (p: Project, clip: string) => { for (const t of p.tracks) for (const c of t.clips) if (c.id === clip) return c; };
export const trackOf = (p: Project, clip: string) => p.tracks.findIndex((t) => t.clips.some((c) => c.id === clip));
const home = (c: Clip): Track["kind"] => (c.kind === "sound" ? "sound" : "picture");
export const timed = (c: Clip) => c.kind === "video" || c.kind === "sound";

/** The second of the file shown at a frame of the timeline. */
export const inside = (c: Clip, frame: number, fps: number) => (c.from ?? 0) + ((frame - c.at) / fps) * (c.speed ?? 1);
/** How many frames the rest of the file can fill from where the clip starts. */
export const most = (c: Clip, fps: number) => (timed(c) ? Math.max(1, Math.floor(((c.source ?? Infinity) - (c.from ?? 0)) / (c.speed ?? 1) * fps + 0.01)) : Infinity);

/** Clips in order, tracks without clips left out, and no blend where nothing comes before. */
function settle(p: Project): Project {
  const tracks = p.tracks.filter((t) => t.clips.length).map((t) => {
    const clips = [...t.clips].sort((a, b) => a.at - b.at);
    return { ...t, clips: clips.map((c, i) => {
      if (!c.blend) return c;
      const before = clips[i - 1];
      if (!before || end(before) !== c.at) { const { blend, ...rest } = c; return rest; }
      const len = Math.min(c.blend.len, c.len, before.len);
      return len === c.blend.len ? c : { ...c, blend: { ...c.blend, len } };
    }) };
  });
  return { ...p, tracks };
}

export const free = (t: Track, at: number, len: number, not: ReadonlySet<string>) => t.clips.every((c) => not.has(c.id) || end(c) <= at || c.at >= at + len);

/**
 * Puts a clip at a place, on a track. Where there is no room it gets a track of
 * its own just above, so nothing that is there is ever cut or moved.
 * A track number that is no track, or of the other kind, makes a new one too, and
 * so does fresh.
 */
export function put(p: Project, clip: Clip, track: number, at = clip.at, fresh = false): Project {
  const c = { ...clip, at: Math.max(0, Math.round(at)) }, kind = home(c);
  const tracks = p.tracks.map((t) => ({ ...t, clips: t.clips.filter((x) => x.id !== c.id) }));
  const t = tracks[track];
  if (!fresh && t?.kind === kind && free(t, c.at, c.len, new Set())) t.clips.push(c);
  else {
    const first = tracks.findIndex((x) => x.kind === "sound"), sounds = first < 0 ? tracks.length : first;
    const low = kind === "sound" ? sounds : 0, high = kind === "sound" ? tracks.length : sounds;
    tracks.splice(Math.min(high, Math.max(low, track)), 0, { id: id(), kind, clips: [c] });
  }
  return settle({ ...p, tracks });
}

/** Moves several clips by the same time, as far as there is room for all of them. */
export function shift(p: Project, ids: ReadonlySet<string>, by: number): Project {
  by = Math.round(by);
  const all = p.tracks.flatMap((t) => t.clips.filter((c) => ids.has(c.id)));
  by = Math.max(by, -Math.min(...all.map((c) => c.at)));
  for (const t of p.tracks) for (const c of t.clips) if (ids.has(c.id) && !free(t, c.at + by, c.len, ids)) return p;
  return settle({ ...p, tracks: p.tracks.map((t) => ({ ...t, clips: t.clips.map((c) => (ids.has(c.id) ? { ...c, at: c.at + by } : c)) })) });
}

export const change = (p: Project, clip: string, to: Partial<Clip>): Project =>
  settle({ ...p, tracks: p.tracks.map((t) => (t.clips.some((c) => c.id === clip) ? { ...t, clips: t.clips.map((c) => (c.id === clip ? { ...c, ...to } : c)) } : t)) });

/** Moves one end of a clip, no further than its file or the clip beside it. */
export function trim(p: Project, clip: string, side: "start" | "end", to: number): Project {
  const t = p.tracks[trackOf(p, clip)], i = t.clips.findIndex((c) => c.id === clip), c = t.clips[i];
  to = Math.round(to);
  if (side === "end") {
    const high = Math.min(t.clips[i + 1]?.at ?? Infinity, c.at + most(c, p.fps));
    return change(p, clip, { len: Math.max(1, Math.min(high, to) - c.at) });
  }
  const back = timed(c) ? Math.floor(((c.from ?? 0) / (c.speed ?? 1)) * p.fps + 0.01) : Infinity;
  const at = Math.min(end(c) - 1, Math.max(to, i ? end(t.clips[i - 1]) : 0, c.at - back));
  return change(p, clip, { at, len: end(c) - at, ...(timed(c) ? { from: Math.max(0, inside(c, at, p.fps)) } : {}) });
}

/** Cuts every one of the clips that lies under the frame in two. */
export function split(p: Project, ids: ReadonlySet<string>, frame: number): Project {
  return settle({ ...p, tracks: p.tracks.map((t) => ({ ...t, clips: t.clips.flatMap((c) => {
    if (!ids.has(c.id) || frame <= c.at || frame >= end(c)) return [c];
    const { fadeOut, ...a } = c, { fadeIn, blend, ...b } = c;
    return [{ ...a, len: frame - c.at }, { ...b, id: id(), at: frame, len: end(c) - frame, ...(timed(c) ? { from: inside(c, frame, p.fps) } : {}) }];
  }) })) });
}

/** Takes clips away. With close, what comes after them on the same track moves up. */
export function remove(p: Project, ids: ReadonlySet<string>, close = false): Project {
  return settle({ ...p, tracks: p.tracks.map((t) => {
    let gone = 0;
    return { ...t, clips: t.clips.flatMap((c) => {
      if (ids.has(c.id)) { gone += c.len; return []; }
      return [close && gone ? { ...c, at: c.at - gone } : c];
    }) };
  }) });
}

/** Another speed keeps the same part of the file, so the clip gets longer or shorter. Room is made for it. */
export function pace(p: Project, clip: string, speed: number): Project {
  const t = p.tracks[trackOf(p, clip)], c = find(p, clip)!;
  const len = Math.max(1, Math.round((c.len * (c.speed ?? 1)) / speed)), next = t.clips.find((x) => x.at >= end(c));
  const push = next ? Math.max(0, c.at + len - next.at) : 0;
  return settle({ ...p, tracks: p.tracks.map((x) => (x !== t ? x : { ...x, clips: x.clips.map((k) => (k === c ? { ...c, speed, len } : k.at >= end(c) ? { ...k, at: k.at + push } : k)) })) });
}

/** Another frame rate: everything stays at the same moment, and what touched still does. */
export function rate(p: Project, fps: number): Project {
  const k = fps / p.fps, to = (f: number) => Math.round(f * k);
  return settle({ ...p, fps, tracks: p.tracks.map((t) => ({ ...t, clips: t.clips.map((c) => ({
    ...c, at: to(c.at), len: Math.max(1, Math.min(to(end(c)) - to(c.at), most(c, fps))),
    ...(c.fadeIn && { fadeIn: to(c.fadeIn) }), ...(c.fadeOut && { fadeOut: to(c.fadeOut) }), ...(c.blend && { blend: { ...c.blend, len: Math.max(1, to(c.blend.len)) } }),
  })) })) });
}

/** Puts the sound of a video on a track of its own. */
export function detach(p: Project, clip: string): Project {
  const c = find(p, clip);
  if (c?.kind !== "video") return p;
  const { x, y, scale, turn, opacity, look, blend, w, h, ...rest } = c;
  return put(change(p, clip, { volume: 0 }), { ...rest, id: id(), kind: "sound" }, p.tracks.length);
}

/** The nearest edge within reach of any of the places, as the distance to move. */
export function snap(p: Project, places: number[], reach: number, not: ReadonlySet<string>, more: number[] = []): { by: number; to: number } | null {
  let best: { by: number; to: number } | null = null;
  const edges = [0, ...more, ...p.tracks.flatMap((t) => t.clips.flatMap((c) => (not.has(c.id) ? [] : [c.at, end(c)])))];
  for (const to of edges) for (const x of places) if (Math.abs(to - x) <= reach && (!best || Math.abs(to - x) < Math.abs(best.by))) best = { by: to - x, to };
  return best;
}

export interface Layer { clip: Clip; /** 0 to 1 */ alpha: number; /** Moved aside, as parts of the frame's width. */ aside: number; frame: number }

/**
 * What is seen at a frame, the lowest first. While one clip takes over from
 * another, the one before goes on past its end, or stands still if its file ends.
 */
export function layers(p: Project, frame: number): Layer[] {
  const out: Layer[] = [];
  for (const t of p.tracks.toReversed()) {
    if (t.kind !== "picture" || t.off) continue;
    const i = t.clips.findIndex((c) => frame >= c.at && frame < end(c));
    if (i < 0) continue;
    const c = t.clips[i], b = c.blend, k = frame - c.at, fades = !t.clips[i + 1]?.blend;
    let alpha = c.opacity ?? 1, aside = 0;
    if (c.fadeIn && k < c.fadeIn) alpha *= k / c.fadeIn;
    if (c.fadeOut && fades && c.len - k < c.fadeOut) alpha *= (c.len - k) / c.fadeOut;
    if (b && k < b.len) {
      const before = t.clips[i - 1], done = (k + 0.5) / b.len;
      let old = before.opacity ?? 1, gone = 0;
      if (b.kind === "fade") alpha *= done;
      else if (b.kind === "black") { old *= Math.max(0, 1 - 2 * done); alpha *= Math.max(0, 2 * done - 1); }
      else { aside = 1 - done; if (b.kind === "push") gone = -done; }
      if (old > 0) out.push({ clip: before, alpha: old, aside: gone, frame });
    }
    if (alpha > 0) out.push({ clip: c, alpha, aside, frame });
  }
  return out;
}

/** How loud a clip is at a frame, by its own volume and fades. */
export function loud(c: Clip, frame: number): number {
  const k = frame - c.at;
  return (c.volume ?? 1) * Math.max(0, Math.min(1, c.fadeIn ? k / c.fadeIn : 1, c.fadeOut ? (c.len - k) / c.fadeOut : 1));
}

/** What is heard at a frame, which need not be whole. Sounds cross over while pictures blend. */
export function sounds(p: Project, frame: number): { clip: Clip; volume: number }[] {
  const out: { clip: Clip; volume: number }[] = [];
  for (const t of p.tracks) {
    if (t.off) continue;
    const i = t.clips.findIndex((c) => frame >= c.at && frame < end(c)), c = t.clips[i];
    if (!c) continue;
    const done = c.blend ? Math.min(1, (frame - c.at) / c.blend.len) : 1;
    if (done < 1 && timed(t.clips[i - 1])) out.push({ clip: t.clips[i - 1], volume: (t.clips[i - 1].volume ?? 1) * (1 - done) });
    const { fadeOut, ...rest } = c; // a blend takes the place of fading out
    if (timed(c)) out.push({ clip: c, volume: loud(t.clips[i + 1]?.blend ? rest : c, frame) * done });
  }
  return out;
}

/** Size of a picture in the frame, in pixels, before it is turned. */
export function size(p: Project, c: Clip): [number, number] {
  const w = c.w || p.w, h = c.h || p.h, k = (c.kind === "text" ? 1 : Math.min(p.w / w, p.h / h)) * (c.scale ?? 1);
  return [w * k, h * k];
}
