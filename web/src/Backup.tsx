import { Dialog } from "@ark-ui/react/dialog";
import { Progress } from "@ark-ui/react/progress";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { api, bytes, files } from "./api.ts";
import { ADVICE, Chooser, iphone, NOTHING } from "./Chooser.tsx";
import { forgetRun, keepRun, lastRun, type Run } from "./saved.ts";
import { sample } from "./sums.ts";
import { Button } from "./ui.tsx";
import { ACCEPT, add, cancel, canSend, useUploads } from "./uploads.ts";

// Backing up a phone: pick the camera roll, find out what the server has, send
// the rest. Picking everything again after an interruption costs seconds, as
// the files that arrived are skipped. See docs/phase-6.md.

const BATCH = 1000; // files asked about at once; the server takes up to 2,000

// The backup being sent. It outlives this window, which can be closed meanwhile.
let live: { run: Run; sending: boolean } | null = null;
let version = 0;
const watchers = new Set<() => void>();
const changed = () => { version++; for (const w of watchers) w(); };
const useLive = () => { useSyncExternalStore((w) => { watchers.add(w); return () => watchers.delete(w); }, () => version); return live; };

// Written down at most every second and a half, and at once when it ends.
let due = 0;
const save = (now = false) => {
  clearTimeout(due);
  const write = () => { if (live) void keepRun(live.run).catch(() => {}); };
  if (now) write(); else due = window.setTimeout(write, 1500);
};

type Step =
  | { at: "start" }
  | { at: "checking"; done: number; total: number }
  | { at: "ready"; send: File[]; keys: string[]; samples: string[]; already: number; bytes: number; total: number };

const n = (v: number) => v.toLocaleString("en");
const day = (ms: number) => new Date(ms).toLocaleDateString(undefined, { day: "numeric", month: "long", hour: "numeric", minute: "2-digit" });

export default function Backup() {
  const now = useLive();
  const u = useUploads();
  const [last, setLast] = useState<Run | null>(null);
  const [step, setStep] = useState<Step>({ at: "start" });
  const [error, setError] = useState("");
  const chooser = useRef<HTMLInputElement>(null);
  useEffect(() => { if (!live) void lastRun().then((r) => setLast(r ?? null), () => {}); }, []);

  const check = async (picked: File[]) => {
    setError("");
    const list = picked.filter((f) => canSend(f.name));
    if (!list.length) { setError("There were no photos or videos in that."); return; }
    if (live) { setLast(live.run); live = null; changed(); } // it has ended, and its outcome would hide this one
    let done = 0;
    setStep({ at: "checking", done, total: list.length });
    try {
      const samples = await Promise.all(list.map((f) => sample(f).catch(() => "").then((s) => {
        if (++done % 25 === 0 || done === list.length) setStep({ at: "checking", done, total: list.length });
        return s;
      })));
      const have: number[] = [];
      for (let i = 0; i < list.length; i += BATCH) {
        const part = list.slice(i, i + BATCH).map((f, k) => ({ size: f.size, sample: samples[i + k] }));
        have.push(...(await api.have(part)).file);
      }
      // A file picked twice is sent once. One that could not be read is still tried, by its name.
      const ready: Extract<Step, { at: "ready" }> = { at: "ready", send: [], keys: [], samples: [], already: 0, bytes: 0, total: list.length };
      const seen = new Set<string>();
      list.forEach((f, k) => {
        const key = `${f.size} ${samples[k] || f.name}`;
        if (have[k] > 0) ready.already++;
        else if (!seen.has(key)) { seen.add(key); ready.send.push(f); ready.keys.push(key); ready.samples.push(samples[k]); ready.bytes += f.size; }
      });
      setStep(ready);
    } catch (e) {
      setError((e as Error).message);
      setStep({ at: "start" });
    }
  };

  const send = (s: Extract<Step, { at: "ready" }>) => {
    const run: Run = { started: Date.now(), total: s.total, bytes: s.bytes, already: s.already, sent: 0, failed: 0, left: s.send.map((f, k) => ({ key: s.keys[k], name: f.name, size: f.size })) };
    const keys = new Map(s.send.map((f, k) => [f, s.keys[k]]));
    const ended = new Map<string, boolean>(); // by key: arrived, or failed for now
    live = { run, sending: true };
    save(true);
    add(s.send, "", {
      samples: s.samples,
      then: (file, o) => {
        if (live?.run !== run) return;
        const key = keys.get(file)!, ok = !("error" in o);
        ended.set(key, ok);
        if (ok) run.left = run.left.filter((x) => x.key !== key);
        run.sent = [...ended.values()].filter(Boolean).length;
        run.failed = ended.size - run.sent;
        live.sending = ended.size < s.send.length;
        save(!live.sending);
        changed();
      },
    });
    setStep({ at: "start" });
    changed();
  };

  const stop = () => {
    cancel();
    if (live) { live.sending = false; save(true); setLast(live.run); }
    live = null;
    changed();
  };

  const picker = <Chooser input={chooser} accept={ACCEPT} onFiles={(l) => void check(l)} onNothing={() => setError(`${NOTHING}. ${ADVICE}`)} />;
  const choose = (label: string, look = "solid") => <Button look={look} onClick={() => chooser.current?.click()}>{label}</Button>;
  const stayOpen = <p className="hint">Keep Storedit open with the screen on until this finishes. Phones pause web apps that are in the background.</p>;

  if (now) {
    const r = now.run, todo = r.left.length + r.sent;
    return (
      <>
        <Dialog.Title>Back up</Dialog.Title>
        <div className="body stack backup">
          {now.sending ? <>
            <Progress.Root value={u?.sent ?? 0} max={u?.bytes || 1} aria-label="Backup">
              <Progress.Track><Progress.Range /></Progress.Track>
            </Progress.Root>
            <p><strong>Sending {n(Math.min(r.sent + r.failed + 1, todo))} of {n(todo)}</strong>{u && <> · {bytes(u.sent)} of {bytes(u.bytes)}</>}{u?.waiting && " · reconnecting…"}</p>
            {r.already > 0 && <p>{files(r.already)} {r.already === 1 ? "was" : "were"} already in Storedit.</p>}
            {stayOpen}
            <div><Button look="soft" onClick={stop}>Stop</Button></div>
          </> : <>
            <p><strong>{r.failed ? "Backup finished, with some left out" : "Everything is backed up"}</strong></p>
            <p>{files(r.sent)} sent{r.already ? `, ${n(r.already)} already in Storedit` : ""}.</p>
            {r.failed > 0 && <p className="error">{files(r.failed)} could not be sent. Choose them again to try once more.</p>}
            {picker}
            {error && <p className="error" role="alert">{error}</p>}
            <div className="buttons">{choose("Choose more")}<Button look="soft" onClick={() => { live = null; changed(); }}>Done</Button></div>
          </>}
        </div>
      </>
    );
  }

  return (
    <>
      <Dialog.Title>Back up</Dialog.Title>
      <Dialog.Description>Choose photos and videos from this device. Storedit sends only those it does not have yet, so picking everything again later is quick.</Dialog.Description>
      <div className="body stack backup">
        {picker}
        {step.at === "start" && <>
          {last && last.left.length > 0 && (
            <div className="callout">
              <p><strong>The backup of {day(last.started)} stopped with {files(last.left.length)} left.</strong></p>
              <p>Choose the same photos and videos again to finish. Those already here are skipped in seconds.</p>
              <div><Button look="small soft" onClick={() => void forgetRun().then(() => setLast(null))}>Forget it</Button></div>
            </div>
          )}
          {last && last.left.length === 0 && <p>Last backup, {day(last.started)}: {files(last.sent)} sent, {n(last.already)} already here.</p>}
          {error && <p className="error" role="alert">{error}</p>}
          <div>{choose("Choose photos and videos")}</div>
          {iphone() && <p className="hint">After you tap the tick, your iPhone prepares every file before Storedit sees any, and shows no progress. Wait for the picker to close. It is quicker with up to 20 at a time, and with Options, Format set to Current.</p>}
          {!isSecureContext && <p className="hint">This address is not https, so the screen cannot be kept on while sending. Use your https address for large backups.</p>}
        </>}
        {step.at === "checking" && <>
          <Progress.Root value={step.done} max={step.total} aria-label="Checking">
            <Progress.Track><Progress.Range /></Progress.Track>
          </Progress.Root>
          <p>Checking {n(step.done)} of {n(step.total)}…</p>
        </>}
        {step.at === "ready" && <>
          {step.send.length === 0 ? <p><strong>All {files(step.total)} are already in Storedit.</strong></p> : <>
            <p><strong>{files(step.send.length)} to send, {bytes(step.bytes)}</strong></p>
            {step.already > 0 && <p>{n(step.already)} of the {files(step.total)} are already in Storedit.</p>}
            {stayOpen}
          </>}
          <div className="buttons">
            {step.send.length > 0 && <Button look="solid" onClick={() => send(step)}>Send {files(step.send.length)}</Button>}
            {choose("Choose again", step.send.length ? "soft" : "solid")}
          </div>
        </>}
      </div>
    </>
  );
}
