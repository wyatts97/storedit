// The locked album, as far as this page knows it. Its list is kept apart from the library and
// forgotten when it closes: with the lock button, when the page is hidden, or after a while
// without use. The server closes it by itself as well. See internal/server/locked.go.
import { useSyncExternalStore } from "react";
import { api, SIGNED_OUT, type Failed, type Library } from "./api.ts";

export interface Vault { /** Whether there is a PIN; null while that is not known. */ pin: boolean | null; open: boolean; lib: Library | null; /** Why it did not load. */ why: string }

const shut = { open: false, lib: null, why: "" };
const LONG = 5 * 60_000, OFTEN = 60_000; // closes after, and tells the server at most this often
let now: Vault = { pin: null, ...shut };
let used = 0, told = 0, timer = 0, turn = 0;
let looking = false; // whether its files are on the screen; using the library does not keep it open
let choosing = false; // a phone hides the page behind its photo picker

const heard = new Set<() => void>();
const set = (v: Partial<Vault>) => { now = { ...now, ...v }; for (const f of heard) f(); };
export const useVault = () => useSyncExternalStore((f) => { heard.add(f); return () => heard.delete(f); }, () => now);

const closed = (e: unknown) => (e as Failed).status === 403;

/** Finds out whether there is a PIN. */
export async function look() {
  try { set({ pin: (await api.locked()).pin, why: "" }); } catch (e) { set({ why: (e as Error).message }); }
}

export async function load() {
  if (!now.open) return;
  const n = ++turn;
  try {
    const lib = await api.filesIn("locked");
    if (n === turn && now.open) set({ lib, why: "" });
  } catch (e) {
    if (n !== turn || !now.open) return;
    if (closed(e)) close(); else set({ why: (e as Error).message });
  }
}

async function entered() {
  used = told = Date.now();
  clearInterval(timer);
  timer = window.setInterval(tick, 15_000);
  set({ pin: true, open: true });
  if (document.hidden) close();
  await load();
}

export async function enter(pin: string) {
  await api.openLocked(pin);
  await entered();
}

/** Sets the PIN, and opens the album with stay. */
export async function choose(old: string, pin: string, stay: boolean) {
  await api.setPin(old, pin);
  if (stay || now.open) { await entered(); return; }
  set({ pin: true });
  api.closeLocked();
}

export function close() {
  if (!now.open) return;
  clearInterval(timer);
  set(shut);
  api.closeLocked();
}

function tick() {
  const t = Date.now();
  if (looking && [...document.querySelectorAll("video")].some((v) => !v.paused)) used = t;
  if (t - used > LONG) { close(); return; }
  if (used > told && t - told > OFTEN) {
    told = t;
    api.stayOpen().catch((e) => { if (closed(e)) close(); });
  }
}

/** Says whether its files are on the screen. */
export const onScreen = (on: boolean) => { looking = on; used = Date.now(); };
export const picker = (on: boolean) => { choosing = on; };

const use = () => { if (looking) used = Date.now(); };
for (const e of ["pointerdown", "keydown", "wheel", "touchmove"]) addEventListener(e, use, { capture: true, passive: true });
addEventListener("pointerdown", () => { choosing = false; }, { capture: true, passive: true }); // the picker has gone, whatever it said
document.addEventListener("visibilitychange", () => { if (document.hidden && !choosing) close(); });
addEventListener(SIGNED_OUT, () => { clearInterval(timer); now = { pin: null, ...shut }; });
