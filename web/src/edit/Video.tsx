import { Checkbox } from "@ark-ui/react/checkbox";
import { CheckIcon, PauseIcon, PlayIcon, ScissorsIcon, TrashIcon } from "../icons.tsx";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, clock } from "../api.ts";
import { follow, useJobs } from "../jobs.ts";
import { watch, type Trouble } from "../player/watch.ts";
import { Switch } from "../Switch.tsx";
import { Button, fail, say } from "../ui.tsx";
import { Cropper, CropPanel } from "./Crop.tsx";
import { within, type KindProps } from "./Editor.tsx";
import { Before, LightPanel, sampled } from "./Light.tsx";
import { painter, type Painter } from "./paint.ts";
import { Zoomer } from "../zoom.tsx";
import { Frame, useCloser, useEdits, useKeys, useRoom, type Closer } from "./parts.tsx";
import { copies, joined, kept, lasts, LOOK, place, split, tidy, turned, type Box, type Part, type Recipe } from "./recipe.ts";

const tabs: [string, string][] = [["cut", "Cut"], ["speed", "Speed"], ["adjust", "Adjust"], ["filters", "Filters"], ["crop", "Crop"]];
const speeds: [string, string][] = [["0.25", "¼×"], ["0.5", "½×"], ["1", "1×"], ["1.5", "1.5×"], ["2", "2×"], ["4", "4×"]];
const whole: Box = [0, 0, 1, 1];
const LEAST = 0.1; // seconds in a part
const tenths = (s: number) => `${clock(Math.floor(s * 10 + 0.01) / 10)}.${Math.floor(s * 10 + 0.01) % 10}`;

export function VideoEditor({ item, v, leaving, onClose, onSave, onCopy }: KindProps & { v: number }) {
  const edits = useEdits(item.recipe), { r, set } = edits;
  const [tab, setTab] = useState("cut");
  const [lock, setLock] = useState(0);
  const [size, setSize] = useState<[number, number]>([item.original.w || 16, item.original.h || 9]);
  const [length, setLength] = useState(item.original.durationMs / 1000);
  const [chosen, setChosen] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [at, setAt] = useState(0);
  const [plain, setPlain] = useState(false);
  const video = useRef<HTMLVideoElement>(null), stage = useRef<HTMLDivElement>(null);
  const room = useRoom(stage);
  const parts = kept(r, length), part = parts[Math.min(chosen, parts.length - 1)];
  const now = useRef({ r, parts, length });
  useLayoutEffect(() => { now.current = { r, parts, length }; });

  const seek = useCallback((t: number) => { const v = video.current!; v.currentTime = t; setAt(t); }, []);
  const change = (p: Part[], name?: string) => set({ ...r, parts: whole1(p, length) }, name);

  // Cuts that copy the video can only start where it holds a complete picture.
  // The server says where that is, so the bar shows what will really be kept.
  const settle = useCallback(async (k: number) => {
    const { r } = now.current, from = now.current.parts[k]?.[0];
    if (!from || !copies(r)) return;
    try {
      const { at } = await api.keyframe(item.id, from);
      const { r, parts, length } = now.current;
      if (parts[k]?.[0] !== from || Math.abs(at - from) < 0.002) return; // moved again in the meantime
      const floor = k ? parts[k - 1][1] : 0, p = parts.map((x) => [...x] as Part);
      p[k][0] = Math.max(at, floor);
      set({ ...r, parts: whole1(p, length) }, "settle");
      // Follow along only if the picture is still at the cut.
      const v = video.current;
      if (v?.paused && Math.abs(v.currentTime - from) < 0.05) seek(p[k][0]);
    } catch { /* the cut stays where it was put; the server moves it when saving */ }
  }, [item.id, set, seek]);

  const show = useShown(video, item.id);

  // Play only what is kept.
  useEffect(() => {
    const v = video.current!;
    v.playbackRate = r.speed || 1;
    v.preservesPitch = true;
    v.muted = !!r.mute;
  }, [r.speed, r.mute]);
  useEffect(() => {
    if (!playing) return;
    let frame = 0;
    const step = () => {
      const v = video.current!, { parts } = now.current, t = v.currentTime;
      const in_ = parts.findIndex(([a, b]) => t >= a - 0.05 && t < b - 0.01);
      if (in_ < 0) {
        const next = parts.find(([a]) => a > t);
        if (next) { if (!v.seeking) v.currentTime = next[0]; } else { v.pause(); }
      }
      setAt(v.currentTime);
      frame = requestAnimationFrame(step);
    };
    frame = requestAnimationFrame(step);
    return () => cancelAnimationFrame(frame);
  }, [playing]);
  const play = () => {
    const v = video.current!;
    if (!v.paused) { v.pause(); return; }
    const t = v.currentTime, in_ = parts.some(([a, b]) => t >= a - 0.05 && t < b - 0.05);
    if (!in_) v.currentTime = (parts.find(([a]) => a > t) ?? parts[0])[0];
    void v.play().catch(() => {});
  };

  const cut = () => {
    const t = video.current!.currentTime, p = split(parts, t);
    if (p.length === parts.length || p.length > 50) return;
    set({ ...r, parts: p });
    const k = p.findIndex(([a]) => a === t);
    setChosen(k);
    void settle(k);
  };
  const edge = (end: 0 | 1) => {
    const t = video.current!.currentTime;
    let k = parts.findIndex(([a, b]) => t >= a && t <= b);
    if (k < 0) k = Math.min(chosen, parts.length - 1);
    const p = parts.map((x) => [...x] as Part), low = k && !end ? p[k - 1][1] : end ? p[k][0] + LEAST : 0, high = end ? (p[k + 1]?.[0] ?? length) : p[k][1] - LEAST;
    p[k][end] = Math.min(high, Math.max(low, t));
    change(p);
    setChosen(k);
    if (!end) void settle(k);
  };
  const remove = () => {
    if (parts.length < 2) return;
    const k = parts.indexOf(part);
    change(parts.filter((x) => x !== part));
    setChosen(Math.max(0, k - 1));
    if (k < parts.length - 1) setTimeout(() => void settle(k)); // the part after it now starts with a cut
  };
  useKeys((e) => {
    const t = e.target as HTMLElement;
    if (e.ctrlKey || e.metaKey || e.altKey || t.closest("[role=slider], [role=radiogroup], input, .frame")) return;
    if (e.key === " " && !t.closest("button")) play();
    else if (e.key === "s") cut();
    else if (e.key === "i") edge(0);
    else if (e.key === "o") edge(1);
    else if (e.key === "Delete" || e.key === "Backspace") remove();
    else if (e.key === "ArrowLeft" || e.key === "ArrowRight") seek(Math.min(length, Math.max(0, video.current!.currentTime + (e.key === "ArrowLeft" ? -1 : 1) * (e.shiftKey ? 1 : 1 / 30))));
    else return;
    e.preventDefault();
  });

  const [w, h] = size, cropping = tab === "crop";
  const [tw, th] = turned(r, w, h), view = cropping ? whole : (r.crop ?? whole);
  const [cw, ch] = within((view[2] * tw) / (view[3] * th), room, cropping ? 26 : 0);
  const close = useCloser(stage, `${cropping} ${r.turn}`, [cw, ch], view);
  const lighting = tab === "adjust" || tab === "filters", coloured = LOOK.some((k) => r[k]);
  const seen = useMoments(video, `/api/thumb/${item.id}?original`, lighting || coloured);
  const sample = useSample(seen, lighting, r, w, h);
  const canvas = usePainted(video, seen, coloured && !plain, r, close, size);
  const fast = copies(r), cuts = !!tidy({ parts: whole1(parts, length) }).parts;
  const done = () => { const l = joined(parts); return tidy({ ...r, parts: whole1(l, length) }); };
  const side = (
    <>
      <Switch label="Tools" value={tab} onChange={setTab} items={tabs} />
      <div className="panel">
        {tab === "cut" && (
          <div className="stack">
            <div className="two">
              <Button look="soft" title="i" onClick={() => edge(0)}>Start here</Button>
              <Button look="soft" title="o" onClick={() => edge(1)}>End here</Button>
              <Button look="soft" title="s" onClick={cut}><ScissorsIcon />Split</Button>
              <Button look="soft" title="Delete" disabled={parts.length < 2} onClick={remove}><TrashIcon />Delete part</Button>
            </div>
            <p className="hint">Split twice and delete the middle to cut it out.</p>
            {cuts && (r.exact || fast) && <>
              <h3>Where it cuts</h3>
              <Switch label="Where it cuts" value={r.exact ? "exact" : "fast"} items={[["fast", "Nearest"], ["exact", "Exact"]]}
                onChange={(v) => { set({ ...r, exact: v === "exact" }); if (v === "fast") for (const k of parts.keys()) setTimeout(() => void settle(k)); }} />
              <p className="hint">{r.exact ? "Exact frame. Saving takes longer." : "Starts snap to the nearest keyframe. Quick, and the picture stays as it is."}</p>
            </>}
          </div>
        )}
        {tab === "speed" && (
          <div className="stack">
            <h3>Speed</h3>
            <div className="shapes" role="group" aria-label="Speed">
              {speeds.map(([v, name]) => <Button key={v} look="small soft" aria-pressed={(r.speed || 1) === Number(v)} onClick={() => set({ ...r, speed: Number(v) })}>{name}</Button>)}
            </div>
            <h3>Sound</h3>
            <Checkbox.Root checked={!!r.mute} onCheckedChange={(d) => set({ ...r, mute: d.checked === true })}>
              <Checkbox.Control><Checkbox.Indicator><CheckIcon /></Checkbox.Indicator></Checkbox.Control>
              <Checkbox.Label>Remove the sound</Checkbox.Label>
              <Checkbox.HiddenInput />
            </Checkbox.Root>
          </div>
        )}
        {lighting && <LightPanel tab={tab} sample={sample} edits={edits} />}
        {cropping && <CropPanel video r={r} w={w} h={h} lock={lock} onLock={setLock} onChange={(x) => set(x, "crop")} />}
      </div>
      {edits.changed && <p className="hint outcome"><strong>{tenths(lasts(r, length))} long.</strong> {fast ? "Saves quickly, with the picture as it is." : "Saving takes a while."}</p>}
    </>
  );
  return (
    <Frame edits={edits} name={item.name} leaving={leaving} onClose={onClose} onSave={() => onSave(done())} onCopy={() => onCopy(done())} side={side}
      stage={
        <div className="look" ref={stage}>
          <div className="picture" style={close.box}>
            <div className="clip">
              <video ref={video} poster={`/api/thumb/${item.id}?original`} playsInline preload="auto" style={{ width: w, height: h, transform: `matrix(${place(r, w, h, view, close.w, close.h).join()})` }}
                onLoadedMetadata={(e) => {
                  const v = e.currentTarget;
                  if (!v.videoWidth) return; // it is opened in another way next
                  if (!show.light || !item.original.w) setSize([v.videoWidth, v.videoHeight]);
                  if (Number.isFinite(v.duration)) setLength(v.duration);
                  v.playbackRate = r.speed || 1;
                  const first = Math.max(parts[0][0], 0.001); // going somewhere takes the small thumbnail away, and has iPhones fetch a picture
                  if (v.currentTime < first) seek(first);
                }}
                onPlay={() => setPlaying(true)} onPause={() => setPlaying(false)} onClick={cropping ? undefined : play} />
            </div>
            {canvas}
            {cropping && <Cropper r={r} w={w} h={h} lock={lock} onChange={(x) => set(x, "crop")} near={close.zoom.z} letGo={close.letGo} />}
          </div>
          {coloured && !cropping && <Before look="small float before" onHold={setPlain} />}
          {show.waiting && !show.trouble && <span className="spin" role="status" aria-label="Loading" />}
          {show.trouble && <div className="trouble" role={show.again ? "alert" : "status"}><p>{show.trouble}</p>{show.again && <Button look="soft" onClick={show.again}>Try again</Button>}</div>}
        </div>
      }
      tools={<>
        <div><Button look="icon" aria-label={playing ? "Pause" : "Play"} title={playing ? "Pause (space)" : "Play (space)"} onClick={play}>{playing ? <PauseIcon /> : <PlayIcon />}</Button></div>
        <div><Zoomer zoom={close.zoom} /><span className="clock">{tenths(at)} of {tenths(length)}</span></div>
      </>}
      strip={length > 0 && <Cutting src={`/api/items/${item.id}/strip?original&v=${v}`} ratio={w / h} length={length} parts={parts} chosen={parts.indexOf(part)} at={at} onSeek={(t) => { video.current!.pause(); seek(t); }} onChoose={setChosen} onChange={(p) => change(p, "edge")} onSettle={settle} />} />
  );
}

/** Shows the original in the editor. When the browser cannot, a lighter copy from the server takes its place. */
function useShown(video: React.RefObject<HTMLVideoElement | null>, id: number) {
  const [light, setLight] = useState(false), [waiting, setWaiting] = useState(false), [trouble, setTrouble] = useState<Trouble | null>(null);
  const [failed, setFailed] = useState(""), [go, setGo] = useState(0);
  const job = useJobs().jobs.find((j) => j.kind === "standin" && j.file === id), never = !!trouble?.never && !light;
  useEffect(() => watch(video.current!, light ? `/api/studio/file/${id}?original` : `/api/file/${id}?original`, 0, { onWait: setWaiting, onTrouble: setTrouble, onNote: say }), [video, id, light, go]);
  useEffect(() => {
    if (!never || failed) return;
    let on = true, timer = 0;
    const ask = (first: boolean) => void api.lighter(id, first).then((is) => {
      if (!on) return;
      if (is.ready) { setLight(true); return; }
      if (is.error || !is.making) { setFailed(is.error || "It was cancelled."); return; }
      if (first) follow();
      timer = window.setTimeout(ask, 1500, false);
    }, (e: Error) => { if (on) setFailed(e.message); });
    ask(true);
    return () => { on = false; clearTimeout(timer); };
  }, [never, failed, id]);
  return {
    light, waiting,
    trouble: !trouble ? "" : !never ? trouble.text : failed ? `This browser cannot show this video, and the lighter copy to edit with was not made. ${failed}`
      : `This browser cannot show this video. Making a lighter copy to edit with${job && job.progress >= 0 ? `, ${Math.round(100 * job.progress)}%` : ""}. What you save is still made from the original.`,
    again: failed ? () => setFailed("") : trouble?.again ? () => setGo(go + 1) : undefined,
  };
}

/** What a video shows now. Until it has a picture, which on an iPhone can take until it plays, that is its thumbnail. */
interface Moments { now: () => HTMLVideoElement | HTMLImageElement | null; /** Goes up when it stands still on another moment. */ n: number }

function useMoments(video: React.RefObject<HTMLVideoElement | null>, thumb: string, on: boolean): Moments {
  const [n, setN] = useState(0), still = useRef<HTMLImageElement>(null);
  const now = useCallback(() => { const v = video.current; return v && v.readyState >= 2 && v.videoWidth ? v : still.current; }, [video]);
  useEffect(() => {
    if (!on) return;
    const v = video.current!, c = new AbortController(), m = new Image();
    let wait = 0;
    const tell = () => { clearTimeout(wait); wait = window.setTimeout(() => setN((n) => n + 1), 60); }; // not for every step of a drag
    for (const e of ["seeked", "pause", "loadeddata"]) v.addEventListener(e, tell, { signal: c.signal });
    m.src = thumb;
    m.decode().then(() => { still.current = m; tell(); }, () => {});
    tell();
    return () => { c.abort(); clearTimeout(wait); };
  }, [video, thumb, on]);
  return { now, n };
}

function useSample({ now, n }: Moments, on: boolean, r: Recipe, w: number, h: number) {
  const [sample, setSample] = useState<ImageData | null>(null), { crop, turn, flip } = r;
  useEffect(() => { const m = on && now(); if (m) setSample(sampled(m, { crop, turn, flip }, w, h)); }, [now, n, on, crop, turn, flip, w, h]);
  return sample;
}

/** Draws the video over itself in its new light and colour. The browser goes on playing the one below. */
function usePainted(video: React.RefObject<HTMLVideoElement | null>, { now, n }: Moments, on: boolean, r: Recipe, close: Closer, [w, h]: [number, number]) {
  const canvas = useRef<HTMLCanvasElement>(null), paint = useRef<Painter>(null), draw = useRef(() => {});
  const [used, setUsed] = useState(false); // from then on it stays, as starting takes a moment
  if (on && !used) setUsed(true);
  useLayoutEffect(() => {
    draw.current = () => paint.current?.draw(r, close.view, ...close.pixels, false);
    if (on) draw.current();
  });
  useEffect(() => () => { paint.current?.close(); paint.current = null; }, [w, h]);
  useEffect(() => { // a moment to stand still on
    const m = on && now();
    if (!m) return;
    try { if (paint.current) paint.current.load(m); else paint.current = painter(canvas.current!, m, w, h); } catch (e) { fail(e); }
    draw.current();
  }, [now, n, on, w, h]);
  useEffect(() => { // and those that go by
    if (!on) return;
    const v = video.current!, own = !!v.requestVideoFrameCallback as boolean;
    let asked = 0;
    const ask = () => { asked = own ? v.requestVideoFrameCallback(next) : requestAnimationFrame(next); };
    const next = () => { if ((own || !v.paused) && now() === v && paint.current) { paint.current.load(v, false); draw.current(); } ask(); };
    ask();
    return () => { if (own) v.cancelVideoFrameCallback(asked); else cancelAnimationFrame(asked); };
  }, [video, now, on]);
  return used && <canvas key={`${w} ${h}`} ref={canvas} hidden={!on} aria-hidden style={{ ...close.seen, pointerEvents: "none" }} />;
}

/** Nothing is said about parts when everything is kept. */
const whole1 = (p: Part[], length: number): Recipe["parts"] => (p.length === 1 && p[0][0] < 0.02 && p[0][1] > length - 0.05 ? undefined : p);

interface CuttingProps {
  src: string; ratio: number; length: number; parts: Part[]; chosen: number; at: number;
  onSeek: (t: number) => void; onChoose: (k: number) => void; onChange: (p: Part[]) => void; onSettle: (k: number) => void;
}

/** The whole video as a row of frames. What is kept has a border whose ends can be dragged. */
function Cutting({ src, ratio, length, parts, chosen, at, onSeek, onChoose, onChange, onSettle }: CuttingProps) {
  const bar = useRef<HTMLDivElement>(null), held = useRef<{ k: number; end: 0 | 1 } | null>(null);
  const [width, height] = useRoom(bar);
  const n = width ? Math.max(1, Math.round(width / (height * ratio))) : 0;
  const time = (e: React.PointerEvent) => { const b = bar.current!.getBoundingClientRect(); return Math.min(length, Math.max(0, ((e.clientX - b.left) / b.width) * length)); };
  const pull = (k: number, end: 0 | 1, t: number) => {
    const p = parts.map((x) => [...x] as Part);
    const low = end ? p[k][0] + LEAST : k ? p[k - 1][1] : 0, high = end ? (p[k + 1]?.[0] ?? length) : p[k][1] - LEAST;
    p[k][end] = Math.min(high, Math.max(low, t));
    onChange(p);
    onSeek(end ? Math.max(0, p[k][1] - 0.03) : p[k][0]);
  };
  const let_go = () => { const h = held.current; held.current = null; if (h && !h.end) onSettle(h.k); };
  const pos = (t: number) => `${(100 * t) / length}%`;
  return (
    <div className="strip">
      <div className="cutting" ref={bar}
        onPointerDown={(e) => {
          const grip = (e.target as HTMLElement).closest<HTMLElement>("[data-end]");
          e.currentTarget.setPointerCapture(e.pointerId);
          if (grip) { held.current = { k: Number(grip.dataset.k), end: Number(grip.dataset.end) as 0 | 1 }; onChoose(held.current.k); return; }
          const t = time(e), k = parts.findIndex(([a, b]) => t >= a && t <= b);
          if (k >= 0) onChoose(k);
          onSeek(t);
        }}
        onPointerMove={(e) => { if (!e.buttons) return; if (held.current) pull(held.current.k, held.current.end, time(e)); else onSeek(time(e)); }}
        onPointerUp={let_go} onPointerCancel={let_go}>
        <div className="frames" aria-hidden>
          {Array.from({ length: n }, (_, i) => <i key={i} style={{ backgroundImage: `url(${src})`, backgroundPositionX: `${(Math.floor(((i + 0.5) / n) * 16) / 15) * 100}%` }} />)}
        </div>
        {parts.map(([a], k) => { const from = k ? parts[k - 1][1] : 0; return a > from && <u key={k} style={{ left: pos(from), width: pos(a - from) }} />; })}
        {parts[parts.length - 1][1] < length && <u style={{ left: pos(parts[parts.length - 1][1]), right: 0 }} />}
        {parts.map(([a, b], k) => (
          <div key={k} className="part" data-on={k === chosen || undefined} style={{ left: pos(a), width: pos(b - a) }}>
            {([0, 1] as const).map((end) => (
              <b key={end} data-k={k} data-end={end} role="slider" tabIndex={0} aria-label={`${end ? "End" : "Start"} of part ${k + 1}`} aria-valuemin={0} aria-valuemax={length} aria-valuenow={end ? b : a} aria-valuetext={tenths(end ? b : a)}
                onFocus={() => onChoose(k)} onBlur={() => { if (!end && !held.current) onSettle(k); }}
                onKeyDown={(e) => { const d = { ArrowLeft: -0.1, ArrowRight: 0.1 }[e.key]; if (d) { e.preventDefault(); pull(k, end, (end ? b : a) + d * (e.shiftKey ? 10 : 1)); } }} />
            ))}
          </div>
        ))}
        <div className="playhead" style={{ left: pos(Math.min(at, length)) }} />
      </div>
    </div>
  );
}
