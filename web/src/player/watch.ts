import type { Repack } from "./repack.ts";
import { SIGNED_OUT } from "../api.ts";

/** Why a video will not play, in words for the person watching. */
export interface Trouble { text: string; again: boolean; /** This browser cannot show its kind of picture. */ never?: boolean }

interface Told {
  onWait: (on: boolean) => void;
  onTrouble: (t: Trouble | null) => void;
  /** It plays, but not quite as it should. */
  onNote: (text: string) => void;
}

/** Seconds to jump over a damaged spot, more each time. */
const past = [0, 2, 6, 15];

/** Whether the browser plays a file's picture but none of its sound. It does not say so by itself. */
function silent(v: HTMLVideoElement) {
  const x = v as HTMLVideoElement & { webkitAudioDecodedByteCount?: number; mozHasAudio?: boolean; audioTracks?: { length: number } };
  if (x.webkitAudioDecodedByteCount !== undefined) return x.webkitAudioDecodedByteCount === 0;
  if (x.mozHasAudio !== undefined) return !x.mozHasAudio;
  return x.audioTracks?.length === 0;
}

/**
 * Plays a file. The browser gets to try it first, as nothing is quicker. When it
 * fails, or leaves out the picture or the sound, the file is repacked on the way in.
 */
export function watch(v: HTMLVideoElement, url: string, at: number, told: Told): () => void {
  const c = new AbortController(), on = { signal: c.signal };
  let mine: Repack | null = null, busy = false, heard = false, tries = 0, mute = false, over = false, last = 0;
  let play = v.autoplay; // what the person watching wants; loading pauses it too

  const explain = async (e: unknown) => {
    const { Unplayable } = await import("./repack.ts").catch(() => ({ Unplayable: null }));
    if (Unplayable && e instanceof Unplayable) return { text: e.message, again: false, never: true };
    // Whether the file can be had at all tells the rest apart.
    const r = await fetch(url, { headers: { Range: "bytes=0-0" }, signal: c.signal, cache: "no-store" }).catch(() => null);
    void r?.body?.cancel();
    if (r?.status === 401) dispatchEvent(new Event(SIGNED_OUT));
    if (r?.status === 404) return { text: "This file is no longer there.", again: false };
    return r?.ok ? { text: "This video could not be played. The file may be damaged.", again: true } : { text: "This video did not load. Check the connection and try again.", again: true };
  };
  const stop = async (e: unknown) => {
    over = true;
    const t = await explain(e);
    if (c.signal.aborted) return;
    v.pause();
    told.onWait(false);
    told.onTrouble(t);
  };

  /** Goes on with the repacked file, unless the browser turns out to be doing as well as it can. */
  const repack = async (why: "failed" | "picture" | "sound") => {
    if (busy || over || c.signal.aborted) return;
    busy = true;
    if (why !== "sound") told.onWait(true);
    let next: Repack | null = null;
    try {
      const { open } = await import("./repack.ts");
      next = await open(url, mute);
      if (c.signal.aborted) return next.close();
      if (why === "sound" && next.sound !== "convert") {
        if (next.sound === "lost") told.onNote(`No sound: this browser cannot play ${next.soundName}`);
        return next.close();
      }
      if (next.sound === "lost") told.onNote(mute ? "The sound could not be played" : `No sound: this browser cannot play ${next.soundName}`);
      const keep = next, from = (v.readyState || mine ? v.currentTime : at) + (v.error ? past[tries] : 0), rate = v.playbackRate;
      mine?.close();
      mine = keep;
      heard = true;
      v.autoplay = play;
      v.addEventListener("loadedmetadata", () => { v.playbackRate = rate; told.onWait(false); }, { ...on, once: true });
      await keep.start(v, from, (e) => { if (mine === keep) void again(e); });
    } catch (e) {
      next?.close();
      if (c.signal.aborted) return;
      if (why === "sound") return; // the picture still plays
      if (why === "picture" && (e as Error).name === "NoPicture") return told.onWait(false); // just sound, then
      void stop(e);
    } finally {
      busy = false;
      if (v.error && !over && !c.signal.aborted) void (mine ? again(v.error) : repack("failed")); // it broke meanwhile
    }
  };

  /** A damaged spot may stop it. Try to get past that a few times. */
  const again = async (e: unknown) => {
    if (busy || over || c.signal.aborted) return;
    last = v.currentTime;
    if ((e as Error)?.name === "SoundFailed") mute = true;
    else if (++tries > 3) return void stop(v.error ?? e);
    await repack("failed");
  };

  // Heard before the player does, so that its own error window stays away.
  const failed = (e: Event) => {
    if (e.target !== v) return;
    e.stopImmediatePropagation();
    if (busy) return;
    if (mine) void again(v.error);
    else void repack("failed");
  };
  document.addEventListener("error", failed, { capture: true, signal: c.signal });
  v.addEventListener("play", () => { play = true; }, on);
  v.addEventListener("pause", () => { if (!v.error && v.readyState) play = false; }, on);
  v.addEventListener("loadedmetadata", () => { if (!mine && !v.videoWidth) void repack("picture"); }, on);
  v.addEventListener("timeupdate", () => {
    if (tries && v.currentTime > last + 60) tries = 0;
    if (heard || v.paused || v.seeking || v.currentTime < at + 0.7) return;
    heard = true;
    if (silent(v)) void repack("sound");
  }, on);

  told.onTrouble(null);
  told.onWait(false);
  if (at) v.addEventListener("loadedmetadata", () => { if (!mine) v.currentTime = at; }, { ...on, once: true });
  v.src = url;
  return () => {
    c.abort();
    mine?.close();
    v.removeAttribute("src"); // or it goes on loading until it is thrown away
    v.load();
  };
}
