import { EyeIcon, EyeSlashIcon, SpeakerHighIcon, SpeakerXIcon } from "../icons.tsx";
import { memo, useCallback, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type PointerEvent as Press, type RefObject } from "react";
import { thumbOf } from "../api.ts";
import { end, find, free, id as newID, inside, length, put, shift, snap, trim, type Clip, type Project, type Track } from "./project.ts";
import { timecode, type Beat, type History, type Medium } from "./state.ts";

const HEAD = 52, TOP = 20, GAP = 5;
const tall = (t: Track) => (t.kind === "sound" ? 42 : t.clips.every((c) => c.kind === "text") ? 34 : 58);
/** Pixels for a frame. */
export const NEAREST = 24, FARTHEST = 0.01;

/** Where something that is held would go. Fresh: to a new track before this one. */
export interface Landing { at: number; track: number; fresh: boolean; edge?: number }
export interface Handle { over: (x: number, y: number, c: Clip) => void; drop: () => Landing | null; zoom: (k: number) => void; fit: () => void; /** Scrolls to the playhead if it is out of sight. */ reveal: () => void }

interface Props {
  ref: RefObject<Handle | null>;
  h: History;
  /** What is shown, which while something is being pulled is not what is saved. */
  p: Project;
  beat: Beat;
  media: ReadonlyMap<number, Medium>;
  picked: ReadonlySet<string>;
  magnet: boolean;
  onPick: (ids: ReadonlySet<string>) => void;
  onDraft: (p: Project | null) => void;
  onSeek: (frame: number) => void;
  onMenu: (clip: string, x: number, y: number) => void;
  z: number;
  onZoom: (z: number) => void;
}

export function Timeline({ ref, h, p, beat, media, picked, magnet, onPick, onDraft, onSeek, onMenu, z, onZoom }: Props) {
  const scroller = useRef<HTMLDivElement>(null), area = useRef<HTMLDivElement>(null), head = useRef<HTMLDivElement>(null);
  const [view, setView] = useState<[number, number]>([0, 2000]); // what is in sight, with some to spare
  const [land, setLand] = useState<(Landing & { len: number }) | null>(null);
  const [held, setHeld] = useState<{ id: string; dx: number; dy: number } | null>(null);
  const [edge, setEdge] = useState<number | null>(null); // a line where something snaps
  const total = length(p);
  const keep = useRef<{ frame: number; x: number } | null>(null);

  const rows = useMemo(() => { let y = TOP; return p.tracks.map((t) => { const r = { y, h: tall(t) }; y += r.h + GAP; return r; }); }, [p.tracks]);
  const deep = rows.length ? rows[rows.length - 1].y + rows[rows.length - 1].h : 0;

  const look = useCallback(() => {
    const s = scroller.current!;
    setView((v) => (s.scrollLeft - v[0] < 100 || v[1] - s.scrollLeft - s.clientWidth < 100 || v[1] - v[0] > s.clientWidth + 1300 ? [Math.max(0, s.scrollLeft - 600), s.scrollLeft + s.clientWidth + 600] : v));
  }, []);
  // Zooming keeps the same moment under the pointer.
  useLayoutEffect(() => {
    const k = keep.current;
    if (k) { scroller.current!.scrollLeft = k.frame * z - k.x + HEAD; keep.current = null; }
    look();
  }, [z, look]);
  useEffect(() => { const o = new ResizeObserver(look); o.observe(scroller.current!); return () => o.disconnect(); }, [look]);

  const whole = useRef(true); // shows everything until someone zooms
  const zoom = useCallback((k: number, x?: number) => {
    const s = scroller.current!;
    // Around the playhead, or the middle when that is out of sight.
    const line = beat.at * z - s.scrollLeft + HEAD, at = x ?? (line > HEAD && line < s.clientWidth ? line : s.clientWidth / 2);
    const to = Math.min(NEAREST, Math.max(FARTHEST, z * k));
    whole.current = false;
    keep.current = { frame: (s.scrollLeft + at - HEAD) / z, x: at };
    onZoom(to);
  }, [z, beat, onZoom]);
  const fit = useCallback(() => {
    const s = scroller.current!;
    whole.current = true;
    keep.current = { frame: 0, x: HEAD };
    onZoom(Math.min(6, Math.max(FARTHEST, (s.clientWidth - HEAD - 60) / Math.max(total, p.fps * 10))));
  }, [total, p.fps, onZoom]);
  const saved = length(h.p);
  useEffect(() => { if (whole.current && saved * z > scroller.current!.clientWidth - HEAD) fit(); }, [saved]);
  useEffect(() => {
    const s = scroller.current!, wheel = (e: WheelEvent) => {
      if (e.ctrlKey || e.metaKey) { e.preventDefault(); zoom(Math.exp(-e.deltaY * 0.002), e.clientX - s.getBoundingClientRect().left); }
      else if (!e.shiftKey && Math.abs(e.deltaY) > Math.abs(e.deltaX) && s.scrollHeight <= s.clientHeight + 1) { e.preventDefault(); s.scrollLeft += e.deltaY; }
    };
    s.addEventListener("wheel", wheel, { passive: false });
    return () => s.removeEventListener("wheel", wheel);
  }, [zoom]);

  // The playhead moves without React.
  useLayoutEffect(() => {
    let was = beat.at;
    const move = () => {
      const s = scroller.current!, x = beat.at * z;
      head.current!.style.transform = `translateX(${HEAD + x}px)`;
      const seen = x - s.scrollLeft + HEAD;
      if (beat.at !== was && (seen > s.clientWidth - 30 || seen < HEAD) && !dragging.current) s.scrollLeft = Math.max(0, x - 80);
      was = beat.at;
    };
    move();
    return beat.on(move);
  }, [beat, z]);
  const dragging = useRef(false);

  const frameAt = (x: number) => Math.max(0, Math.round((x - area.current!.getBoundingClientRect().left - HEAD) / z));
  const near = 8 / z;

  const place = (x: number, y: number, c: Clip, grab: number): Landing | null => {
    const box = area.current!.getBoundingClientRect(), out = scroller.current!.getBoundingClientRect();
    if (y < out.top || x < out.left || x > out.right || y > out.bottom) return null;
    const raw = (x - box.left - HEAD) / z - grab, s = magnet ? snap(h.p, [raw, raw + c.len], near, new Set([c.id]), [Math.round(beat.at)]) : null;
    const at = Math.max(0, Math.round(raw + (s?.by ?? 0))), py = y - box.top, kind = c.kind === "sound" ? "sound" : "picture";
    const first = h.p.tracks.findIndex((t) => t.kind === "sound"), sounds = first < 0 ? h.p.tracks.length : first;
    const within = (i: number) => (kind === "sound" ? Math.max(sounds, i) : Math.min(sounds, i));
    let i = rows.findIndex((r) => py < r.y + r.h + GAP / 2);
    if (i < 0) i = rows.length;
    const r = rows[i], t = h.p.tracks[i];
    if (r && py > r.y + r.h - 7) return { at, track: within(i + 1), fresh: true, edge: s?.to };
    const fresh = !r || py < r.y + 7 || t.kind !== kind || !free(t, at, c.len, new Set([c.id]));
    return { at, track: fresh ? within(i) : i, fresh, edge: s?.to };
  };
  const show = (l: Landing | null, len: number) => { setLand(l && { ...l, len }); setEdge(l?.edge ?? null); return l; };
  const last = useRef<Landing | null>(null);
  useImperativeHandle(ref, () => ({
    over: (x, y, c) => { last.current = show(place(x, y, c, 0), c.len); },
    drop: () => { const l = last.current; last.current = null; show(null, 0); return l; },
    zoom, fit,
    reveal: () => { const s = scroller.current!, x = beat.at * z, seen = x - s.scrollLeft + HEAD; if (seen < HEAD || seen > s.clientWidth - 30) s.scrollLeft = Math.max(0, x - 80); },
  }));

  /** Follows the pointer until it is let go. Small moves are a click. */
  const hold = (e: Press, move: (e: PointerEvent) => void, done: (moved: boolean, e: PointerEvent) => void, at = 4) => {
    const el = e.currentTarget as HTMLElement, { clientX, clientY, pointerId } = e;
    let moved = false;
    el.setPointerCapture(pointerId);
    const go = (m: PointerEvent) => {
      if (!moved && Math.hypot(m.clientX - clientX, m.clientY - clientY) < at) return;
      moved = dragging.current = true;
      const s = scroller.current!, b = s.getBoundingClientRect();
      if (m.clientX > b.right - 40) s.scrollLeft += 14; else if (m.clientX < b.left + HEAD + 20) s.scrollLeft -= 14;
      move(m);
    };
    const stop = (m: PointerEvent) => {
      for (const [k, f] of [["pointermove", go], ["pointerup", stop], ["pointercancel", stop], ["keydown", key]] as const) (k === "keydown" ? window : el).removeEventListener(k, f as EventListener);
      dragging.current = false;
      done(moved && m.type !== "pointercancel", m);
    };
    const key = (k: KeyboardEvent) => { if (k.key === "Escape") { k.stopPropagation(); stop(new PointerEvent("pointercancel")); } };
    el.addEventListener("pointermove", go);
    el.addEventListener("pointerup", stop);
    el.addEventListener("pointercancel", stop);
    window.addEventListener("keydown", key);
  };

  const grab = (e: Press, c: Clip) => {
    if (e.button) return;
    e.stopPropagation();
    const many = e.shiftKey || e.ctrlKey || e.metaKey, was = picked.has(c.id);
    let ids = picked;
    if (many) { const n = new Set(picked); if (!n.delete(c.id)) n.add(c.id); ids = n; } else if (!was) ids = new Set([c.id]);
    if (ids !== picked) onPick(ids);
    if (many && !ids.has(c.id)) return;
    const x = e.clientX, y = e.clientY, from = scroller.current!.scrollLeft, off = (x - area.current!.getBoundingClientRect().left - HEAD) / z - c.at;
    let to: Landing | null = null, next: Project | null = null;
    if (ids.size > 1) {
      const all = [...ids].map((k) => find(h.p, k)!);
      hold(e, (m) => {
        const raw = (m.clientX - x + scroller.current!.scrollLeft - from) / z, s = magnet ? snap(h.p, all.flatMap((k) => [k.at + raw, end(k) + raw]), near, ids, [Math.round(beat.at)]) : null;
        next = shift(h.p, ids, raw + (s?.by ?? 0));
        setEdge(next !== h.p ? s?.to ?? null : null);
        onDraft(next);
      }, (moved) => {
        onDraft(null);
        setEdge(null);
        if (moved && next) { const n = next; h.set(() => n); } else if (!moved && !many) onPick(new Set([c.id]));
      });
      return;
    }
    hold(e, (m) => {
      to = show(place(m.clientX, m.clientY, m.altKey ? { ...c, id: "" } : c, off), c.len);
      setHeld({ id: c.id, dx: m.clientX - x + scroller.current!.scrollLeft - from, dy: m.clientY - y });
    }, (moved, m) => {
      setHeld(null);
      show(null, 0);
      const l = to;
      if (!moved || !l) return;
      const copy = m.altKey ? newID() : "";
      h.set((q) => put(q, copy ? { ...find(q, c.id)!, id: copy, blend: undefined } : find(q, c.id)!, l.track, l.at, l.fresh));
      if (copy) onPick(new Set([copy]));
    });
  };

  const pull = (e: Press, c: Clip, side: "start" | "end") => {
    if (e.button) return;
    e.stopPropagation();
    onPick(new Set([c.id]));
    const off = (e.clientX - area.current!.getBoundingClientRect().left - HEAD) / z - (side === "start" ? c.at : end(c));
    let next: Project | null = null;
    hold(e, (m) => {
      const raw = (m.clientX - area.current!.getBoundingClientRect().left - HEAD) / z - off, s = magnet ? snap(h.p, [raw], near, new Set([c.id]), [Math.round(beat.at)]) : null;
      next = trim(h.p, c.id, side, raw + (s?.by ?? 0));
      const k = find(next, c.id)!;
      setEdge(s && s.to === (side === "start" ? k.at : end(k)) ? s.to : null);
      onDraft(next);
    }, (moved) => { onDraft(null); setEdge(null); if (moved && next) { const n = next; h.set(() => n); } }, 2);
  };

  const scrub = (e: Press) => {
    if (e.button) return;
    onSeek(frameAt(e.clientX));
    hold(e, (m) => onSeek(frameAt(m.clientX)), () => {}, 0);
  };
  const toggle = (id: string) => h.set((q) => ({ ...q, tracks: q.tracks.map((t) => (t.id === id ? { ...t, off: !t.off } : t)) }));

  const off = (t: Track) => (t.off ? "Turn this track on" : t.kind === "sound" ? "Mute this track" : "Hide this track");
  return (
    <div className="timeline" ref={scroller} onScroll={look} data-held={held || land ? "" : undefined}>
      <div className="wide" style={{ width: HEAD + total * z + 400, minHeight: "100%" }}>
        <Ruler z={z} fps={p.fps} view={view} onPointerDown={scrub} />
        <div ref={area} className="tracks" style={{ height: deep + 30 }} onPointerDown={(e) => { if (e.target === e.currentTarget || (e.target as HTMLElement).className === "track") { onPick(new Set()); scrub(e); } }}>
          {p.tracks.map((t, i) => (
            <div key={t.id} className="track" data-off={t.off ? "" : undefined} style={{ top: rows[i].y, height: rows[i].h }}>
              <div className="lead"><button aria-label={off(t)} title={off(t)} onClick={() => toggle(t.id)}>{t.kind === "sound" ? (t.off ? <SpeakerXIcon /> : <SpeakerHighIcon />) : t.off ? <EyeSlashIcon /> : <EyeIcon />}</button></div>
              {t.clips.map((c) => HEAD + end(c) * z >= view[0] - 100 && HEAD + c.at * z <= view[1] + 100 || held?.id === c.id ? (
                <Piece key={c.id} c={c} z={z} tall={rows[i].h} fps={p.fps} m={c.file ? media.get(c.file) : undefined} on={picked.has(c.id)} held={held?.id === c.id ? held : null}
                  from={Math.max(0, Math.floor((view[0] - HEAD - c.at * z) / 400) * 400)} to={Math.ceil((view[1] - HEAD - c.at * z) / 400) * 400}
                  onGrab={(e) => grab(e, c)} onPull={(e, s) => pull(e, c, s)}
                  onPick={() => onPick(new Set([c.id]))} onMenu={(x, y) => { if (!picked.has(c.id)) onPick(new Set([c.id])); onMenu(c.id, x, y); }} />
              ) : null)}
            </div>
          ))}
          {land && (land.fresh
            ? <div className="landing line" style={{ left: HEAD + land.at * z, width: Math.max(4, land.len * z), top: rows[land.track] ? rows[land.track].y - GAP / 2 : rows.length ? deep + GAP / 2 : TOP }} />
            : <div className="landing" style={{ left: HEAD + land.at * z, width: Math.max(4, land.len * z), top: rows[land.track].y, height: rows[land.track].h }} />)}
        </div>
        {edge !== null && <div className="edge" style={{ left: HEAD + edge * z }} />}
        <div className="needle" ref={head}><i /></div>
        {!p.tracks.length && <p className="start">Drag videos, photos or music here, or press + on them</p>}
      </div>
    </div>
  );
}

const Ruler = memo(function Ruler({ z, fps, view, onPointerDown }: { z: number; fps: number; view: [number, number]; onPointerDown: (e: Press) => void }) {
  const steps = [1, 2, 5, 10, ...[1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 1800].map((s) => s * fps)], step = steps.find((s) => s * z >= 84) ?? 3600 * fps;
  const from = Math.max(0, Math.floor((view[0] - HEAD) / z / step)), to = Math.ceil((view[1] - HEAD) / z / step), l = [];
  for (let k = from; k <= to; k++) l.push(k * step);
  return (
    <div className="ruler" onPointerDown={onPointerDown}>
      {l.map((f) => <span key={f} style={{ left: HEAD + f * z }}>{step < fps ? timecode(f, fps) : timecode(f, fps).slice(0, -3)}</span>)}
    </div>
  );
});

interface PieceProps {
  c: Clip; z: number; tall: number; fps: number; m?: Medium; on: boolean; held: { dx: number; dy: number } | null; from: number; to: number;
  onGrab: (e: Press) => void; onPull: (e: Press, side: "start" | "end") => void; onPick: () => void; onMenu: (x: number, y: number) => void;
}
function Piece({ c, z, tall, fps, m, on, held, from, to, onGrab, onPull, onPick, onMenu }: PieceProps) {
  const w = Math.max(3, c.len * z), seen: [number, number] = [from, Math.min(w, to)];
  return (
    <div className="piece" role="button" tabIndex={0} aria-label={`${c.name}, ${timecode(c.len, fps)} long`} aria-pressed={on} data-kind={c.kind} data-missing={m?.missing ? "" : undefined}
      style={{ left: HEAD + c.at * z, width: w, ...(held && { transform: `translate(${held.dx}px, ${held.dy}px)`, zIndex: 5, opacity: 0.8, pointerEvents: "none" as const }) }}
      onPointerDown={onGrab} onKeyDown={(e) => { if (e.key === "Enter") onPick(); }}
      onContextMenu={(e) => { e.preventDefault(); onMenu(e.clientX, e.clientY); }}>
      {c.file && m && !m.missing && (c.kind === "sound" ? <Wave c={c} z={z} fps={fps} seen={seen} tall={tall} /> : <Film c={c} m={m} z={z} fps={fps} seen={seen} tall={tall} />)}
      {w > 30 && <span>{m?.missing ? `Missing: ${c.name}` : c.kind === "text" ? c.words?.text : c.name}{(c.speed ?? 1) !== 1 && <small>{c.speed}×</small>}</span>}
      {!!c.fadeIn && <i className="fade" style={{ width: c.fadeIn * z }} />}
      {!!c.fadeOut && <i className="fade out" style={{ width: c.fadeOut * z }} />}
      {c.blend && <i className="blend" style={{ width: Math.max(6, c.blend.len * z) }} />}
      {w > 16 && <><b data-end="start" onPointerDown={(e) => onPull(e, "start")} /><b data-end="end" onPointerDown={(e) => onPull(e, "end")} /></>}
    </div>
  );
}

interface Shown { c: Clip; z: number; fps: number; seen: [number, number]; tall: number }
/** Pictures from the video along the clip. */
const Film = memo(function Film({ c, m, z, fps, seen, tall }: Shown & { m: Medium }) {
  const wide = Math.max(12, Math.round((tall - 4) * Math.min(3, (m.w || 16) / (m.h || 9)))), l = [], moving = c.kind === "video" && !m.edited && !m.making; // pictures of a heavy file come from its lighter copy
  for (let k = Math.floor(seen[0] / wide); k * wide < seen[1]; k++) {
    const n = Math.min(15, Math.max(0, Math.floor((16 * inside(c, c.at + ((k + 0.5) * wide) / z, fps)) / (c.source || 1))));
    l.push(<i key={k} style={{ left: k * wide, width: wide, ...(moving
      ? { backgroundImage: `url(/api/items/${m.id}/strip?v=${m.v})`, backgroundSize: "1600% 100%", backgroundPosition: `${(n / 15) * 100}% 0` }
      : { backgroundImage: `url(${thumbOf(m.id, m.v)})`, backgroundSize: "cover", backgroundPosition: "center" }) }} />);
  }
  return <div className="film">{l}</div>;
});

const waves = new Map<string, Promise<Uint8Array>>();
const waveOf = (id: number) => {
  let w = waves.get(`${id}`);
  if (!w) waves.set(`${id}`, w = fetch(`/api/studio/wave/${id}`).then(async (r) => (r.ok ? new Uint8Array(await r.arrayBuffer()) : new Uint8Array())));
  return w;
};
const RATE = 40; // heights a second, as in internal/clip/standin.go
/** The shape of the sound, for the part of the clip that is in sight. */
const Wave = memo(function Wave({ c, z, fps, seen, tall }: Shown) {
  const canvas = useRef<HTMLCanvasElement>(null), [a, b] = seen, w = Math.max(1, Math.ceil(b - a)), high = tall - 4;
  useEffect(() => {
    let on = true;
    void waveOf(c.file!).then((l) => {
      const el = canvas.current, g = el?.getContext("2d");
      if (!on || !el || !g) return;
      const k = devicePixelRatio;
      el.width = w * k;
      el.height = high * k;
      g.scale(k, k);
      g.fillStyle = getComputedStyle(el).color;
      const at = (x: number) => inside(c, c.at + x / z, fps) * RATE;
      for (let x = 0; x < w; x += 2) {
        const i = Math.floor(at(a + x)), j = Math.max(i + 1, Math.ceil(at(a + x + 2)));
        let top = 0;
        for (let n = i; n < j && n < l.length; n++) top = Math.max(top, l[n]);
        const v = Math.max(1, (top / 255) * (high - 4) * Math.min(1.2, c.volume ?? 1));
        g.fillRect(x, high - v, 1.4, v);
      }
    });
    return () => { on = false; };
  }, [c, z, fps, a, w, high]);
  return <canvas ref={canvas} className="wave" style={{ left: a, width: w, height: high }} />;
});
