import { useSyncExternalStore } from "react";
import { api, SIGNED_OUT, type Job, type Queue } from "./api.ts";
import { fail, say } from "./ui.tsx";

// What the server is making. Asked for often only while there is something.

let now: Queue = { jobs: [], waiting: 0, paused: false, made: -1 };
let timer = 0, last = 0, on = false; // on once someone is signed in
let twice = false; // the server may need a moment to queue something, so it is asked once more
let arrived = () => {};
const dropped = new Set<number>(); // cancelled here, so not "ready"
/** Files whose link says by itself when it is ready. */
export const quiet = new Set<number>();
let ready: Job[] = [], more = 0; // not told of yet
const heard = new Set<() => void>();

const whole = (q: Queue) => q.waiting <= q.jobs.filter((j) => !j.error).length; // only the first few of a long queue are sent

async function ask() {
  clearTimeout(timer);
  timer = 0;
  on = true;
  last = Date.now();
  let next: Queue;
  try { next = await api.jobs(); } catch {
    last = 0;
    if (on && now.waiting) timer = window.setTimeout(ask, 5000);
    return;
  }
  clearTimeout(timer);
  const was = now;
  if (JSON.stringify(next) !== JSON.stringify(was)) {
    now = next;
    for (const f of heard) f();
  }
  if (was.made >= 0 && next.made !== was.made) arrived();
  if (whole(was) && whole(next)) {
    const left = was.jobs.filter((j) => !j.error && !next.jobs.some((n) => n.id === j.id) && !dropped.has(j.id));
    // A newer edit of the same file takes the place of one that was waiting.
    ready.push(...left.filter((j) => j.kind !== "standin" && (j.kind !== "edit" || !next.jobs.some((n) => n.kind === "edit" && n.file === j.file)) && (j.kind !== "share" || !quiet.delete(j.file))));
  } else if (was.made >= 0) more += Math.max(0, next.made - was.made);
  // Many at once are told of together, at the end.
  if (!next.waiting && ready.length + more) {
    const { kind, name } = ready[0] ?? { kind: "copy", name: "" }, n = ready.length + more;
    say(n > 1 ? `${n} files are ${!more && ready.every((j) => j.kind === "compress") ? "compressed" : "ready"}` : {
      edit: `The new version of ${name} is ready`, copy: `The copy of ${name} is ready`, convert: `The copy of ${name} is ready`, compress: `${name} is compressed`,
      join: "The joined video is ready", share: `${name} is ready to share`, standin: "", studio: `${name} is ready in your library`,
    }[kind]);
    ready = [];
    more = 0;
  }
  if (next.waiting) timer = window.setTimeout(ask, document.hidden ? 60_000 : next.paused ? 3000 : 700);
  else if (twice) timer = window.setTimeout(ask, 7000);
  twice = false;
}

// At rest nothing is asked. Rules and other people can ask for things too, so it looks again when someone uses the page.
const look = () => { if (on && !document.hidden && Date.now() - last > (timer ? 2000 : 20_000)) void ask(); };
document.addEventListener("visibilitychange", look);
addEventListener("pointerdown", look, { capture: true, passive: true });
addEventListener("keydown", look, { capture: true });
addEventListener(SIGNED_OUT, () => { on = false; clearTimeout(timer); timer = 0; });

/** Call after asking the server to make something, and now and then, as rules make things by themselves. */
export const follow = () => { twice = true; void ask(); };
export const onReady = (f: () => void) => { arrived = f; };
export async function drop(id: number) {
  dropped.add(id);
  try { await api.dropJob(id); } catch (e) { fail(e); }
  follow();
}
export async function dropAll() {
  for (const j of now.jobs) dropped.add(j.id);
  try { await api.dropJobs(); } catch (e) { fail(e); }
  follow();
}
export async function pause(on: boolean) {
  try { await api.pause(on); } catch (e) { fail(e); }
  follow();
}
export const useJobs = () => useSyncExternalStore((f) => { heard.add(f); return () => heard.delete(f); }, () => now);
