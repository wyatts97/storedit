import { useSyncExternalStore } from "react";
import { api, SIGNED_OUT } from "./api.ts";
import { sample, Sum } from "./sums.ts";

// Pieces stay under the 100 MB a Cloudflare tunnel lets through, and small
// enough that a dropped phone connection costs little.
const PIECE = 16 * 1024 * 1024;
const AT_ONCE = 3;
const TRIES = 8;

export const ACCEPT = "image/jpeg,image/png,image/gif,image/webp,image/heic,image/heif,.heic,.heif,.hif,.dng,.cr2,.cr3,.nef,.nrw,.arw,.raf,.orf,.rw2,.pef,.srw,video/mp4,video/quicktime,video/webm,video/x-matroska,.m4v,.mkv";
export const SOUNDS = ".mp3,.m4a,.aac,.wav,.flac,.ogg,.opus"; // only the studio shows these
const known = /\.(jpe?g|png|gif|webp|heic|heif|hif|dng|cr2|cr3|nef|nrw|arw|raf|orf|rw2|pef|srw|mp4|mov|m4v|mkv|webm|mp3|m4a|aac|wav|flac|ogg|opus)$/i;
/** Whether Storedit takes a file with this name. */
export const canSend = (name: string) => known.test(name);

/** How one file went: the file it became, or why it did not. */
export type Outcome = { file: number; duplicate: boolean } | { error: string };
export interface Job {
  id: number; file: File; album: string; /** Goes into the locked album. */ locked: boolean; /** Goes into this private album, or 0. */ own: number; sent: number; error: string; stop: AbortController;
  /** Checking: finding out whether the server has it. */
  state: "checking" | "waiting" | "sending" | "done" | "failed";
  /** The library file it became. */
  got?: number;
  /** The library had it, so it was not sent. */
  already?: boolean;
  /** It arrived, but is not in its album. */
  stray?: boolean;
  /** When it ended, among the others. */
  end?: number;
  /** See sums.ts. */
  sample?: string;
  then?: (o: Outcome) => void;
}
export interface Extra {
  /** What to do when a file has arrived or failed. */
  then?: (file: File, o: Outcome) => void;
  /** Leaves files that are in the trash there. Otherwise sending one again takes it out. */
  backup?: boolean;
  /** Puts them in the locked album. */
  locked?: boolean;
  /** Puts them in this private album. */
  own?: number;
  /** Without the upload screen, where a page shows the progress itself. */
  quiet?: boolean;
}
export interface Progress {
  total: number; done: number; already: number; failed: { name: string; error: string }[]; /** Arrived, but not in their album. */ stray: number; again: boolean; bytes: number; sent: number;
  active: boolean; waiting: boolean; checking: number; sending: number;
  /** Seconds, once that can be told. */
  left: number | null;
  /** Whether the upload screen is open, or minimised. */
  open: boolean;
}

let jobs: Job[] = [];
let offline = false; // waiting to try again
let open = false;
let view: Progress | null = null;
const watchers = new Set<() => void>();
let frame = 0, count = 0;

// How fast it goes, over the last quarter of a minute.
let moved = 0;
let marks: { at: number; moved: number }[] = [];
function speed() {
  const at = Date.now(), last = marks.at(-1);
  if (!last || at - last.at >= 1000) marks = [...marks.filter((m) => at - m.at < 15_000), { at, moved }];
  const a = marks[0], b = marks.at(-1)!;
  return b.at - a.at >= 3000 ? ((b.moved - a.moved) * 1000) / (b.at - a.at) : 0;
}

function changed() {
  cancelAnimationFrame(frame);
  frame = requestAnimationFrame(publish);
  if (document.hidden) publish(); // no frames are drawn there
}
function publish() {
  if (!jobs.length) { view = null; open = false; }
  else {
    const v: Progress = { total: jobs.length, done: 0, already: 0, failed: [], stray: 0, again: false, bytes: 0, sent: 0, active: false, waiting: offline, checking: 0, sending: 0, left: null, open };
    for (const j of jobs) {
      if (j.state === "failed") { v.failed.push({ name: j.file.name, error: j.error }); v.again ||= known.test(j.file.name); continue; }
      if (j.stray) { v.stray++; v.again = true; }
      if (j.state === "done") v.done++;
      else v.active = true;
      if (j.state === "checking") v.checking++;
      if (j.state === "sending") v.sending++;
      if (j.already) { v.already++; if (!j.sent) continue; }
      v.bytes += j.file.size;
      v.sent += j.sent;
    }
    const s = v.active ? speed() : 0;
    if (s > 0) v.left = (v.bytes - v.sent) / s;
    view = v;
  }
  for (const w of watchers) w();
}
export const useUploads = () => useSyncExternalStore((w) => { watchers.add(w); return () => watchers.delete(w); }, () => view);
export const show = (on: boolean) => { open = on; changed(); };

// Failed ones on top, then what is being sent, what waits, and what is done, the last first.
const place = { failed: 0, sending: 1, checking: 2, waiting: 2, done: 3 };
let ordered: Job[] | null = null;
export const queue = (): readonly Job[] => (ordered ??= [...jobs].sort((a, b) => place[a.state] - place[b.state] || (b.end ?? 0) - (a.end ?? 0) || a.id - b.id));
function turn(j: Job, state: Job["state"]) {
  j.state = state;
  if (state === "done") j.end = ++count;
  ordered = null;
}

let finished: (all: boolean) => void = () => {};
/** What to do when files have arrived: now and then while there are more, and once at the end. */
export const onArrival = (f: (all: boolean) => void) => { finished = f; };
const PAUSE = 3000;
let fresh = false, due = 0; // whether something arrived since the end was last told
function tell() {
  if (!fresh) return;
  if (jobs.some(active)) {
    due ||= window.setTimeout(() => {
      due = 0;
      if (document.hidden && jobs.some(active)) tell(); else if (jobs.some(active)) finished(false); else tell();
    }, PAUSE);
    return;
  }
  clearTimeout(due);
  due = 0;
  fresh = false;
  finished(true);
}

const active = (j: Job) => j.state === "checking" || j.state === "waiting" || j.state === "sending";

export function add(list: File[], album: string, extra: Extra = {}) {
  if (!jobs.some(active)) { jobs = []; marks = []; }
  const fresh: Job[] = [];
  for (const file of list) {
    const ok = known.test(file.name), error = ok ? "" : "Storedit cannot show this kind of file.";
    const then = extra.then && ((o: Outcome) => extra.then!(file, o));
    const j: Job = { id: ++count, file, album, locked: !!extra.locked, own: extra.own ?? 0, sent: 0, state: ok ? "checking" : "failed", error, stop: new AbortController(), then };
    jobs.push(j);
    if (ok) fresh.push(j); else then?.({ error });
  }
  ordered = null;
  if (!extra.quiet) open = true;
  changed();
  void check(fresh, !!extra.backup);
}

const BATCH = 40; // small, so that sending starts at once

/** Finds out what the server has, and lets the rest be sent. */
async function check(list: Job[], backup: boolean) {
  for (let i = 0; i < list.length; i += BATCH) {
    const part = list.slice(i, i + BATCH), gone = (j: Job) => j.stop.signal.aborted;
    if (part.every(gone)) return; // cancelled
    await Promise.all(part.map(async (j) => { j.sample = await sample(j.file).catch(() => ""); })); // unreadable: found by name and date instead
    const ask = part.filter((j) => j.sample && !gone(j));
    // One picked twice is sent once.
    const twice = new Set(ask.filter((j) => jobs.some((o) => o.id < j.id && o.state !== "failed" && o.sample === j.sample && o.file.size === j.file.size)));
    let have = new Map<Job, number>();
    try {
      const { file } = await api.have(ask.map((j) => ({ size: j.file.size, sample: j.sample! })));
      have = new Map(ask.map((j, k): [Job, number] => [j, file[k]]).filter(([j, id]) => id > 0 && !gone(j) && !twice.has(j)));
      if (have.size && !backup) await api.restore([...have.values()]);
      const { album, locked, own } = list[0];
      if (have.size && locked) await api.lock([...have.values()]);
      if (have.size && own) await api.hide({ id: own }, [...have.values()]);
      if (have.size && album) await api.put("albums", album, [...have.values()]);
      if (have.size && (album || locked || own || !backup)) fresh = true;
    } catch { have = new Map(); } // sending finds out as well, only later
    jobs = jobs.filter((j) => !twice.has(j));
    for (const j of part) {
      if (gone(j)) continue;
      const id = have.get(j);
      if (twice.has(j)) j.then?.({ file: 0, duplicate: true });
      else if (id) { j.got = id; j.already = true; turn(j, "done"); j.then?.({ file: id, duplicate: true }); }
      else turn(j, "waiting");
    }
    ordered = null;
    changed();
    next();
    tell();
  }
}
/** Puts a file that has arrived in its album. A server that is just starting again gets another try. */
async function shelve(j: Job) {
  for (let left = 2; ; left--) {
    try {
      await api.put("albums", j.album, [j.got!]);
      j.stray = false;
      j.error = "";
      return;
    } catch (e) {
      j.error = (e as Error).message;
      if (left === 0) break;
      await sleep(2000, j.stop.signal);
      if (j.stop.signal.aborted) return;
    }
  }
  j.stray = true;
}

export function retry() {
  for (const j of jobs) if (j.stray) { j.stray = false; void shelve(j).then(() => { fresh = true; changed(); tell(); }); }
  for (const j of jobs) if (j.state === "failed" && known.test(j.file.name)) { turn(j, "waiting"); j.error = ""; j.sent = 0; j.stop = new AbortController(); }
  changed();
  next();
}
export function cancel() {
  for (const j of jobs) j.stop.abort();
  jobs = [];
  ordered = null;
  offline = false;
  changed();
  tell();
  void stayAwake(false);
}
export const clear = cancel;

function next() {
  let sending = jobs.filter((j) => j.state === "sending").length;
  for (const j of jobs) {
    if (sending >= AT_ONCE) break;
    if (j.state === "waiting") { sending++; turn(j, "sending"); void work(j); }
  }
  void stayAwake(sending > 0);
}

async function work(j: Job) {
  try {
    const got = await send(j);
    turn(j, "done");
    j.sent = j.file.size;
    j.got = got.file;
    j.already = got.duplicate;
    j.then?.(got);
    fresh = true;
    if (j.album) await shelve(j);
  } catch (e) {
    if (j.stop.signal.aborted) return;
    if (j.state !== "done") { turn(j, "failed"); j.then?.({ error: (e as Error).message }); }
    j.error = (e as Error).message;
  }
  changed();
  next();
  tell();
}

const sleep = (ms: number, s: AbortSignal) => new Promise<void>((ok) => { const t = setTimeout(ok, ms); s.addEventListener("abort", () => { clearTimeout(t); ok(); }, { once: true }); });

class Refused extends Error {}

/**
 * Send one file, carrying on from wherever the server got to. The server finds
 * it again by its sample, even when a phone gives it another name or date. The
 * last piece carries the sum of the whole file; if the server's differs, the
 * file changed on the way and is sent again.
 */
async function send(j: Job): Promise<{ file: number; duplicate: boolean }> {
  const s = j.stop.signal;
  j.sample ??= await sample(j.file).catch(() => ""); // unreadable: found by name and date instead
  const sum = new Sum(j.file);
  try {
    for (let failures = 0; ;) {
      try {
        const r = await fetch("/api/uploads", { method: "POST", signal: s, body: JSON.stringify({ name: j.file.name, size: j.file.size, modified: j.file.lastModified, sample: j.sample, locked: j.locked || undefined, private: j.own || undefined }) });
        if (!r.ok) throw await refusal(r.status, await r.text());
        let { id, offset } = (await r.json()) as { id: string; offset: number };
        offline = false;
        for (;;) {
          j.sent = offset;
          changed();
          sum.to(offset);
          const last = offset + PIECE >= j.file.size;
          const a = await piece(j, id, offset, last ? await sum.whole() : "");
          if (a.done) return a as { file: number; duplicate: boolean };
          if (a.offset > offset) failures = 0;
          offset = a.offset;
        }
      } catch (e) {
        if (s.aborted || e instanceof Refused) throw e;
        if (++failures > TRIES) throw new Error(e instanceof Changed ? (e as Error).message : "The connection kept breaking. Try again when it is steadier.");
        offline = !(e instanceof Changed);
        changed();
        await sleep(Math.min(30_000, 500 * 2 ** failures), s);
      }
    }
  } finally {
    sum.drop();
  }
}

/** The server's sum of the whole file was not the page's. */
class Changed extends Error {}

async function refusal(status: number, text: string) {
  if (status === 401) dispatchEvent(new Event(SIGNED_OUT));
  if (status === 413) return new Refused("A proxy in front of Storedit does not allow uploads this large.");
  if (status === 412) return new Changed(text.trim());
  // 423: the server is still waiting on the piece that broke off.
  return status >= 500 && status !== 507 || status === 423 || status === 400 || status === 404 ? new Error(text) : new Refused(text.trim() || `The server answered ${status}.`);
}

/** fetch cannot say how much has been sent, so this is an XMLHttpRequest. */
function piece(j: Job, id: string, offset: number, hash: string) {
  return new Promise<{ offset: number; done?: boolean; file?: number; duplicate?: boolean }>((ok, no) => {
    const x = new XMLHttpRequest();
    x.open("PATCH", `/api/uploads/${id}?at=${offset}${hash && `&hash=${hash}`}`);
    x.upload.onprogress = (e) => { const at = Math.min(j.file.size, offset + e.loaded); moved += Math.max(0, at - j.sent); j.sent = at; offline = false; changed(); };
    x.onload = () => {
      if (x.status === 200 || x.status === 409) ok(JSON.parse(x.responseText));
      else void refusal(x.status, x.responseText).then(no);
    };
    x.onerror = x.onabort = () => no(new Error("The connection broke."));
    j.stop.signal.addEventListener("abort", () => x.abort(), { once: true });
    x.send(j.file.slice(offset, offset + PIECE));
  });
}

// A phone that goes to sleep stops sending.
let lock: WakeLockSentinel | null = null;
async function stayAwake(on: boolean) {
  if (on && !lock) lock = (await navigator.wakeLock?.request("screen").catch(() => null)) ?? null;
  else if (!on && lock) { const l = lock; lock = null; await l.release().catch(() => {}); }
}
document.addEventListener("visibilitychange", () => { // the browser drops it when the page is hidden
  if (!document.hidden && jobs.some((j) => j.state === "sending")) { lock = null; void stayAwake(true); }
});
addEventListener("beforeunload", (e) => { if (jobs.some(active)) e.preventDefault(); });

/** Every file in what was dropped, going into folders. */
export async function dropped(d: DataTransfer): Promise<File[]> {
  const entries = [...d.items].map((i) => i.webkitGetAsEntry?.()).filter((e) => !!e);
  if (!entries.some((e) => e.isDirectory)) return [...d.files];
  const out: File[] = [];
  const walk = async (e: FileSystemEntry): Promise<void> => {
    if (e.name.startsWith(".")) return;
    if (e.isFile) { out.push(await new Promise<File>((ok, no) => (e as FileSystemFileEntry).file(ok, no))); return; }
    const r = (e as FileSystemDirectoryEntry).createReader();
    for (;;) { // a hundred at a time
      const some = await new Promise<FileSystemEntry[]>((ok, no) => r.readEntries(ok, no));
      if (!some.length) return;
      for (const x of some) await walk(x);
    }
  };
  for (const e of entries) await walk(e);
  return out.filter((f) => known.test(f.name)); // folders are full of other things
}
