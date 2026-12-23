import { forwardRef, useEffect, useImperativeHandle, useRef, useState, type PointerEvent as Press } from "react";
import { typing, useCloser, useKeys, useRoom } from "../edit/parts.tsx";
import { Stage, type Sprite } from "../studio/stage.ts";
import type { Medium, Steps } from "../studio/state.ts";
import { Zoomer } from "../zoom.tsx";
import { change, cropTo, find, onPhoto, size, sprite, under, wide, type Design, type Item } from "./design.ts";
import { Pictures } from "./draw.ts";
import type { Stroke } from "./erase.ts";

/** The eraser. on is what it does and of the layer it is for, if it is in hand. Size is in pixels of the screen, so that coming closer makes it finer. */
export interface Brush { of: string; on: "erase" | "back"; size: number; soft: number }
export const BRUSH = [4, 300] as const;

interface Props {
  h: Steps<Design>;
  d: Design;
  media: ReadonlyMap<number, Medium>;
  picked: ReadonlySet<string>;
  /** The eraser, when it is in hand. */
  brush: Brush | undefined;
  onPick: (ids: ReadonlySet<string>) => void;
  onDraft: (d: Design | null) => void;
  onWrite: () => void;
}
/** Where a point of the window is on the design, as parts of it, if it is on it at all. */
export interface Board { at: (x: number, y: number) => [number, number] | null }

const SIDES = ["w", "n", "e", "s"] as const; // in the order of a crop: left, top, right, bottom
type Line = { x?: number; y?: number };

/** The design, with grips around the chosen layer. */
export const Canvas = forwardRef<Board, Props>(function Canvas({ h, d, media, picked, brush, onPick, onDraft, onWrite }, ref) {
  const room = useRef<HTMLDivElement>(null), canvas = useRef<HTMLCanvasElement>(null), paper = useRef<HTMLDivElement>(null), ring = useRef<HTMLElement>(null), [rw, rh] = useRoom(room);
  const stage = useRef<Stage | null>(null), [pics] = useState(() => new Pictures(() => setLoaded((n) => n + 1))), [loaded, setLoaded] = useState(0);
  const [lines, setLines] = useState<Line[]>([]), [error, setError] = useState("");
  const fit = Math.max(0.01, Math.min((rw - 48) / d.w, (rh - 48) / d.h));
  const space = useRef(false); // held down, dragging moves the view
  useKeys((e) => {
    if (e.key !== " " || typing(e.target) || (e.target as Element).closest?.("button, [role=slider], [role=combobox], [role=tab], a")) return;
    space.current = true;
    room.current!.dataset.space = "";
    e.preventDefault();
  });
  useEffect(() => {
    const let_go = (e: Event) => { if (e instanceof KeyboardEvent && e.key !== " ") return; space.current = false; delete room.current?.dataset.space; };
    addEventListener("keyup", let_go);
    addEventListener("blur", let_go);
    return () => { removeEventListener("keyup", let_go); removeEventListener("blur", let_go); };
  }, []);
  const near = useCloser(room, `${d.w} ${d.h}`, [Math.round(d.w * fit), Math.round(d.h * fit)], [0, 0, d.w, d.h],
    (on, e) => space.current || (!brush && !(on as HTMLElement).dataset.grip && !top(e.clientX, e.clientY)));
  const k = fit * near.zoom.z, cw = near.w, ch = near.h, [vx, vy, vw, vh] = near.view, [pw, ph] = near.pixels;

  useImperativeHandle(ref, () => ({
    at: (x, y) => {
      const b = paper.current!.getBoundingClientRect();
      return x < b.left || y < b.top || x > b.right || y > b.bottom ? null : [(x - b.left) / b.width, (y - b.top) / b.height];
    },
  }), []);
  useEffect(() => {
    try { stage.current = new Stage(canvas.current!, { seeThrough: true }); } catch (e) { setError((e as Error).message); }
    return () => { stage.current?.close(); stage.current = null; };
  }, []);
  useEffect(() => {
    const s = stage.current;
    if (!s || !rw) return;
    const f = requestAnimationFrame(() => {
      const sprites: Sprite[] = d.items.toReversed().map((i) => sprite(d, i, i.kind === "photo" ? pics.photo(media.get(i.file!), i) : pics.words(d, i, k * devicePixelRatio)))
        .filter((s) => s.pic || s.fill !== undefined || s.line).map((s) => ({ ...s, x: s.x - vx, y: s.y - vy })); // only the part that is seen
      s.paint(vw, vh, sprites, pw, ph, d.bg);
    });
    return () => cancelAnimationFrame(f);
  }, [d, media, k, rw, vx, vy, vw, vh, pw, ph, pics, loaded]);

  const one = picked.size === 1 ? d.items.find((i) => picked.has(i.id)) : undefined, c = one && !one.hidden ? one : undefined;

  /** The highest layer under a point of the window. */
  const top = (x: number, y: number): Item | undefined => {
    const b = paper.current!.getBoundingClientRect(), px = (x - b.left) / k, py = (y - b.top) / k;
    return d.items.find((i) => !i.hidden && under(d, i, px, py));
  };

  /** Follows the pointer until it is let go, unless two fingers take over. end hears whether it counts. */
  const follow = (e: Press, go: (m: PointerEvent) => void, end: (done: boolean) => void) => {
    const el = room.current!, off = new AbortController(), o = { signal: off.signal };
    const stop = (done: boolean) => { off.abort(); near.letGo.current = null; end(done); };
    el.setPointerCapture(e.pointerId);
    el.addEventListener("pointermove", go, o);
    el.addEventListener("pointerup", () => stop(true), o);
    el.addEventListener("pointercancel", () => stop(false), o);
    near.letGo.current = () => stop(false);
  };

  const erase = (e: Press, i: Item, b: Brush) => {
    const box = paper.current!.getBoundingClientRect(), round = (v: number) => Math.round(v * 1e5) / 1e5;
    const at = (m: { clientX: number; clientY: number }) => onPhoto(d, i, (m.clientX - box.left) / k, (m.clientY - box.top) / k).map(round);
    let s: Stroke = { ...(b.on === "back" && { back: true as const }), size: round(b.size / (wide(d, i) * k)), soft: b.soft, at: at(e.nativeEvent) }, x = e.clientX, y = e.clientY;
    const add = (q: Design) => change(q, i.id, { strokes: [...(find(q, i.id)?.strokes ?? []), s] }), base = h.p;
    onDraft(add(base));
    follow(e, (m) => {
      const l: number[] = [], all = m.getCoalescedEvents?.() ?? [];
      for (const c of all.length ? all : [m]) if (Math.hypot(c.clientX - x, c.clientY - y) >= 2) { l.push(...at(c)); x = c.clientX; y = c.clientY; }
      if (!l.length) return;
      s = { ...s, at: [...s.at, ...l] };
      onDraft(add(base));
    }, (done) => { onDraft(null); if (done) h.set(add); });
  };

  /** The ring that shows how large the eraser is. */
  const point = (e: Press) => {
    const r = ring.current, b = room.current!.getBoundingClientRect();
    if (!r) return;
    r.hidden = e.pointerType === "touch" || e.type === "pointerleave" || !!(e.target as Element).closest(".zoomer");
    r.style.translate = `${e.clientX - b.left}px ${e.clientY - b.top}px`;
  };

  const hold = (e: Press) => {
    if (e.button || space.current || (e.target as Element).closest(".zoomer")) return;
    if (brush && c) { erase(e, c, brush); return; }
    const grip = (e.target as HTMLElement).dataset.grip, hit = grip && c ? c : top(e.clientX, e.clientY);
    if (!hit) { if (!e.shiftKey) onPick(new Set()); return; }
    if (e.shiftKey && !grip) { const n = new Set(picked); if (n.has(hit.id)) n.delete(hit.id); else n.add(hit.id); onPick(n); return; }
    const moving = !grip && picked.has(hit.id) ? d.items.filter((i) => picked.has(i.id)) : [hit];
    if (!picked.has(hit.id)) onPick(new Set([hit.id]));
    const b = paper.current!.getBoundingClientRect(), x0 = e.clientX, y0 = e.clientY;
    const mx = b.left + (hit.x ?? 0.5) * cw, my = b.top + (hit.y ?? 0.5) * ch, far = Math.max(8, Math.hypot(x0 - mx, y0 - my));
    const a = ((hit.turn ?? 0) * Math.PI) / 180, base = h.p;
    let next: Design | null = null, moved = false;
    follow(e, (m) => {
      if (!moved && Math.hypot(m.clientX - x0, m.clientY - y0) < 4) return;
      moved = true;
      const dx = (m.clientX - x0) / k, dy = (m.clientY - y0) / k; // in pixels of the design
      const along = dx * Math.cos(a) + dy * Math.sin(a), across = -dx * Math.sin(a) + dy * Math.cos(a);
      let to: Partial<Item> | null = null;
      if (grip === "turn") {
        const t = (Math.atan2(m.clientY - my, m.clientX - mx) * 180) / Math.PI + 90, r = Math.round(t / 45) * 45;
        to = { turn: ((Math.abs(t - r) < 3 ? r : Math.round(t)) + 540) % 360 - 180 };
      } else if (grip && grip.length === 2) {
        const s = (hit.scale ?? 1) * (Math.hypot(m.clientX - mx, m.clientY - my) / far);
        to = { scale: Math.min(40, Math.max(0.02, Math.abs(s - 1) < 0.02 ? 1 : s)) };
      } else if (grip) {
        const side = SIDES.indexOf(grip as (typeof SIDES)[number]) as 0 | 1 | 2 | 3, by = side % 2 ? across : along, sign = side < 2 ? 1 : -1;
        if (hit.kind === "photo") {
          const kk = size(d, { ...hit, crop: undefined })[side % 2] ;
          to = cropTo(d, hit, side, (hit.crop ?? [0, 0, 0, 0])[side] + (sign * by) / kk);
        } else {
          const s = hit.scale ?? 1, key = side % 2 ? "h" : "w", now = Math.max(4 / s, hit[key] - (sign * by) / s), grow = (now - hit[key]) * s;
          const ox = side % 2 ? 0 : (-sign * grow) / 2, oy = side % 2 ? (-sign * grow) / 2 : 0;
          to = { [key]: now, x: (hit.x ?? 0.5) + (ox * Math.cos(a) - oy * Math.sin(a)) / d.w, y: (hit.y ?? 0.5) + (ox * Math.sin(a) + oy * Math.cos(a)) / d.h };
        }
      }
      if (to) { next = change(base, hit.id, to); onDraft(next); return; }
      // Moving: the middle and edges of the frame and of the other layers hold on to it a little.
      const [w, hi] = hit.turn ? [0, 0] : size(d, hit), reach = 6 / k, others = d.items.filter((i) => !moving.includes(i) && !i.hidden && !i.turn);
      const xs = [0, d.w / 2, d.w, ...others.flatMap((i) => { const [ow] = size(d, i), x = (i.x ?? 0.5) * d.w; return [x - ow / 2, x, x + ow / 2]; })];
      const ys = [0, d.h / 2, d.h, ...others.flatMap((i) => { const [, oh] = size(d, i), y = (i.y ?? 0.5) * d.h; return [y - oh / 2, y, y + oh / 2]; })];
      const best = (v: number, half: number, l: number[]): [number, number | undefined] => {
        let pick: [number, number | undefined] = [0, undefined];
        for (const s of l) for (const o of half ? [-half, 0, half] : [0]) if (Math.abs(v + o - s) < reach && (pick[1] === undefined || Math.abs(v + o - s) < Math.abs(pick[0]))) pick = [s - v - o, s];
        return pick;
      };
      const [sx, lx] = best((hit.x ?? 0.5) * d.w + dx, w / 2, xs), [sy, ly] = best((hit.y ?? 0.5) * d.h + dy, hi / 2, ys);
      next = moving.reduce((q, i) => change(q, i.id, { x: (i.x ?? 0.5) + (dx + sx) / d.w, y: (i.y ?? 0.5) + (dy + sy) / d.h }), base);
      setLines([...(lx === undefined ? [] : [{ x: lx }]), ...(ly === undefined ? [] : [{ y: ly }])]);
      onDraft(next);
    }, (done) => {
      setLines([]);
      onDraft(null);
      if (next && done) { const n = next; h.set(() => n); }
    });
  };

  const box = c && size(d, c), sides = c && c.kind !== "text" ? SIDES : [];
  const outlines = d.items.filter((i) => picked.has(i.id) && i !== c && !i.hidden);
  return (
    <div className="screen" ref={room} data-brush={brush ? "" : undefined} onPointerDown={hold} onPointerMove={brush && point} onPointerEnter={brush && point} onPointerLeave={brush && point} onDoubleClick={(e) => { if (!brush && top(e.clientX, e.clientY)?.kind === "text") onWrite(); }}>
      <div className="paper" ref={paper} data-clear={d.bg ? undefined : ""} style={near.box}>
        <canvas ref={canvas} aria-label="Design" style={near.seen} />
        {lines.map((l, n) => <i key={n} className={l.x === undefined ? "middle" : "middle down"} style={l.x === undefined ? { top: l.y! * k } : { left: l.x * k }} />)}
        {outlines.map((i) => { const [w, hh] = size(d, i); return <div key={i.id} className="box quiet" style={{ left: (i.x ?? 0.5) * cw, top: (i.y ?? 0.5) * ch, width: w * k, height: hh * k, transform: `translate(-50%, -50%) rotate(${i.turn ?? 0}deg)` }} />; })}
        {c && box && (
          <div className={brush ? "box quiet" : "box"} style={{ left: (c.x ?? 0.5) * cw, top: (c.y ?? 0.5) * ch, width: box[0] * k, height: box[1] * k, transform: `translate(-50%, -50%) rotate(${c.turn ?? 0}deg)` }}>
            {!brush && ["nw", "ne", "sw", "se"].map((g) => <b key={g} data-grip={g} />)}
            {!brush && sides.map((g) => <b key={g} data-grip={g} className="crop" title={c.kind === "photo" ? "Drag to crop" : "Drag to stretch"} />)}
            {!brush && <b data-grip="turn" />}
          </div>
        )}
        {error && <p className="hint error">{error}</p>}
      </div>
      {brush && <i ref={ring} hidden className="ring" style={{ width: brush.size, height: brush.size, margin: -brush.size / 2 }} />}
      <Zoomer zoom={near.zoom} />
    </div>
  );
});
