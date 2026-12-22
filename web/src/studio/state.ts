import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { api } from "../api.ts";
import { fail, say } from "../ui.tsx";
import { write, ready } from "./words.ts";
import { change, end, find, id as newID, length, put, type Clip, type Project, type Words } from "./project.ts";

/** A library file as the studio needs it. Standin: a lighter copy is there to work with. */
export interface Medium { id: number; name: string; kind: 1 | 2 | 3; w: number; h: number; seconds: number; v: number; making: boolean; standin: boolean; missing?: boolean; edited?: boolean; uploaded: boolean }

export interface Steps<T> {
  p: T;
  /** Changes with the same name in a row, such as one slider moving, are undone together. */
  set: (f: (p: T) => T, name?: string) => void;
  /** Puts something right that is no step of its own. */
  fix: (f: (p: T) => T) => void;
  undo?: () => void;
  redo?: () => void;
}
export type History = Steps<Project>;

const MOST = 300;
export function useHistory<T>(first: T): Steps<T> {
  const [s, setS] = useState(() => ({ list: [first], at: 0, name: "", when: 0 }));
  const set = useCallback((f: (p: T) => T, name = "") => setS((s) => {
    const was = s.list[s.at], next = f(was);
    if (next === was || JSON.stringify(next) === JSON.stringify(was)) return s;
    const now = performance.now(), same = name && name === s.name && now - s.when < 900 && s.at > 0;
    const list = [...s.list.slice(0, same ? s.at : s.at + 1), next].slice(-MOST);
    return { list, at: list.length - 1, name, when: now };
  }), []);
  const fix = useCallback((f: (p: T) => T) => setS((s) => ({ ...s, list: s.list.map((p, i) => (i === s.at ? f(p) : p)) })), []);
  const go = (by: number) => () => setS((s) => ({ ...s, at: Math.min(s.list.length - 1, Math.max(0, s.at + by)), name: "" }));
  return { p: s.list[s.at], set, fix, undo: s.at > 0 ? go(-1) : undefined, redo: s.at < s.list.length - 1 ? go(1) : undefined };
}

/** Projects that were deleted here, so that leaving them does not save them again. */
export const gone = new Set<string>();

export type Saved = "saved" | "saving" | "failed";
/**
 * Saves a moment after every change. When another window has saved in the meantime, both are kept: this one goes on as a copy, and
 * copied hears its new id and name. Kept: what it starts with is saved already. Kind is where it opens: studio for a video, design for a design.
 */
export function useSaving(id: string, p: object, name: string, rev: number, kept: boolean, copied: (id: string, name: string) => void, kind: "studio" | "design" = "studio"): Saved {
  const [state, setState] = useState<Saved>("saved");
  const text = JSON.stringify(p), now = useRef({ id, text, name, rev, kept: kept ? name + text : "", busy: false, again: 0, sent: new Set<string>(), copied });
  now.current.copied = copied;
  const save = useCallback(async () => {
    const n = now.current, { name, text } = n, key = name + text;
    if (n.busy || gone.has(n.id) || key === n.kept) return;
    n.busy = true;
    setState("saving");
    let more = false;
    try {
      n.sent.add(text);
      n.rev = (await api.saveProject(n.id, name, n.rev, text, kind === "design" ? "design" : "video")).rev;
      n.sent.clear();
      n.kept = key;
      if (location.hash.startsWith(`#/${kind}/new`)) history.replaceState(null, "", `#/${kind}/${n.id}`); // a reload opens it again
      setState(n.kept === n.name + n.text ? "saved" : "saving");
      more = n.kept !== n.name + n.text;
    } catch (e) {
      const is = (e as Error).message.includes("another window") ? await api.project<object>(n.id).catch(() => null) : null;
      more = !!is;
      if (is && n.sent.has(JSON.stringify(is.body))) n.rev = is.rev; // it was saved from here, only the answer got lost
      else if (is) {
        const old = n.id;
        n.id = newID();
        n.rev = 0;
        n.name = `${n.name} (copy)`;
        if (location.hash === `#/${kind}/${old}`) history.replaceState(null, "", `#/${kind}/${n.id}`);
        n.copied(n.id, n.name);
        say({ title: "Saved as a copy", description: `${is.name} was changed in another window. Your version is now ${n.name}.`, duration: 12_000 });
      } else {
        setState("failed");
        clearTimeout(n.again);
        n.again = window.setTimeout(() => void save(), 4000);
      }
      if (is) n.sent.clear();
    }
    n.busy = false;
    if (more) void save();
  }, [kind]);
  useEffect(() => {
    const n = now.current;
    n.text = text;
    n.name = name;
    if (n.kept === name + text) return;
    const t = setTimeout(() => void save(), 600);
    return () => clearTimeout(t);
  }, [text, name, save]);
  useEffect(() => {
    const leave = (e: BeforeUnloadEvent) => { const n = now.current; if (n.kept !== n.name + n.text) { void save(); e.preventDefault(); } };
    addEventListener("beforeunload", leave);
    return () => { removeEventListener("beforeunload", leave); void save(); };
  }, [save]);
  return state;
}

/** What is known about the files in use. Asks again while lighter copies are being made. */
export function useMedia(p: Project): { media: ReadonlyMap<number, Medium>; learn: (ids: number[]) => Promise<Medium[]> } {
  const [media, setMedia] = useState<ReadonlyMap<number, Medium>>(new Map());
  const learn = useCallback(async (ids: number[]) => {
    const l = ids.length ? await api.studioMedia(ids) : [];
    setMedia((m) => { const n = new Map(m); for (const x of l) n.set(x.id, x); return n; });
    return l;
  }, []);
  const used = [...new Set(p.tracks.flatMap((t) => t.clips.flatMap((c) => c.file ?? [])))], need = used.filter((i) => !media.has(i)).join(), making = used.filter((i) => media.get(i)?.making).join();
  useEffect(() => { if (need) void learn(need.split(",").map(Number)).catch(fail); }, [need, learn]);
  useEffect(() => {
    if (!making) return;
    const t = setInterval(() => void learn(making.split(",").map(Number)).catch(() => {}), 2000);
    return () => clearInterval(t);
  }, [making, learn]);
  return { media, learn };
}

const PHOTO = 4; // seconds
export function clipOf(m: Medium, fps: number): Clip {
  const kind = m.kind === 1 ? "photo" : m.kind === 2 ? "video" : "sound";
  return {
    id: newID(), kind, file: m.id, name: m.name, at: 0, len: Math.max(1, kind === "photo" ? PHOTO * fps : Math.floor(m.seconds * fps + 0.01)),
    ...(kind !== "photo" && { from: 0, source: m.seconds }), ...(kind !== "sound" && { w: m.w, h: m.h }),
  };
}

/** Where a clip goes that was not dragged to a place: at the playhead if there is room, otherwise after the rest. */
export function append(p: Project, c: Clip, frame: number): Project {
  if (c.kind === "sound") return put(p, c, p.tracks.length - 1, frame);
  if (c.kind === "text") return put(p, c, 0, frame, true);
  const sounds = p.tracks.findIndex((t) => t.kind === "sound"), main = (sounds < 0 ? p.tracks.length : sounds) - 1, t = p.tracks[main];
  if (!t) return put(p, c, 0, 0);
  const room = t.clips.every((x) => end(x) <= frame || x.at >= frame + c.len);
  return put(p, c, main, room && frame < length(p) ? frame : end(t.clips[t.clips.length - 1]));
}

export const fonts: [string, string][] = [
  ["Hanken Grotesk Variable", "Hanken Grotesk"], ["Anton", "Anton"], ["Bebas Neue", "Bebas Neue"], ["Playfair Display Variable", "Playfair Display"], ["Caveat Variable", "Caveat"], ["Permanent Marker", "Permanent Marker"],
];
/** Fonts with only one weight. */
export const single = new Set(["Anton", "Bebas Neue", "Permanent Marker"]);

const plain: Words = { text: "", font: fonts[0][0], size: 0.09, weight: 700, colour: "#ffffff", align: "center" };
/** Looks to begin with. */
export const styles: [string, Words][] = ([
  ["Title", { size: 0.13, weight: 800 }],
  ["Subtitle", { size: 0.065, weight: 500, shadow: true }],
  ["Caption", { size: 0.07, weight: 800, outline: "#000000" }],
  ["Label", { size: 0.055, weight: 650, box: "#d97757", colour: "#190d07" }],
  ["Poster", { font: "Anton", size: 0.17, weight: 400 }],
  ["Headline", { font: "Bebas Neue", size: 0.15, weight: 400, shadow: true }],
  ["Elegant", { font: "Playfair Display Variable", size: 0.11, weight: 600 }],
  ["Handwritten", { font: "Caveat Variable", size: 0.13, weight: 700, shadow: true }],
  ["Marker", { font: "Permanent Marker", size: 0.1, weight: 400, colour: "#ffd84d", outline: "#000000" }],
] as [string, Partial<Words>][]).map(([name, w]) => [name, { ...plain, ...w, text: name }]);

/** The room words take in the frame. It may change once the browser has the font. */
export function measure(p: { w: number; h: number }, words: Words): { w: number; h: number } {
  const c = write(words, Math.min(p.w, p.h));
  return { w: c.width, h: c.height };
}
/** Gives a text clip other words, and the right size at once and when the font has arrived. */
export function setWords(h: History, clip: string, words: Words) {
  h.set((p) => change(p, clip, { words, ...measure(p, words) }), `words ${clip}`);
  fitWords(h, clip, words);
}
/** Measures words again if the browser did not have their font yet. */
export function fitWords(h: History, clip: string, words: Words) {
  if (!document.fonts.check(`${words.weight} 40px "${words.font}"`)) {
    void ready(words).then(() => h.fix((p) => { const c = find(p, clip); return c?.words && JSON.stringify(c.words) === JSON.stringify(words) ? change(p, clip, measure(p, words)) : p; }));
  }
}

export const shapes: [key: string, name: string, w: number, h: number][] = [["16:9", "Wide 16:9", 1920, 1080], ["9:16", "Tall 9:16", 1080, 1920], ["1:1", "Square 1:1", 1080, 1080], ["4:5", "Portrait 4:5", 1080, 1350]];

/** Tells those who draw it which frame is shown, without React drawing everything 60 times a second. */
export class Beat {
  at = 0;
  private heard = new Set<() => void>();
  on = (f: () => void) => { this.heard.add(f); return () => { this.heard.delete(f); }; };
  tell = (frame: number) => { this.at = frame; for (const f of this.heard) f(); };
}
/** Something that follows from the frame. Draws again only when that changes. */
export const useBeat = <T extends string | number | boolean>(b: Beat, f: (frame: number) => T): T => useSyncExternalStore(b.on, () => f(b.at));

export const timecode = (f: number, fps: number) => {
  f = Math.max(0, Math.floor(f + 1e-6));
  const s = Math.floor(f / fps), two = (n: number) => String(n).padStart(2, "0"), h = Math.floor(s / 3600);
  return `${h ? `${h}:${two(Math.floor(s / 60) % 60)}` : Math.floor(s / 60)}:${two(s % 60)}.${two(f % fps)}`;
};
