import { useEffect, useRef, useState, type PointerEvent as Press, type RefObject } from "react";
import { useRoom } from "../edit/parts.tsx";
import { change, end, find, layers, size, type Clip, type Project } from "./project.ts";
import { Player } from "./player.ts";
import { useBeat, type Beat, type History, type Medium } from "./state.ts";

interface Props {
  player: RefObject<Player | null>;
  h: History;
  p: Project;
  beat: Beat;
  media: ReadonlyMap<number, Medium>;
  picked: ReadonlySet<string>;
  playing: boolean;
  onPick: (ids: ReadonlySet<string>) => void;
  onDraft: (p: Project | null) => void;
  onPlay: (on: boolean) => void;
  onWrite: () => void;
}

const address = (media: ReadonlyMap<number, Medium>, c: Clip) => {
  const m = media.get(c.file!);
  return !m || m.missing ? "" : `/api/studio/file/${m.id}?v=${m.v}${m.standin ? "&light" : ""}`;
};

/** The picture, with grips around the chosen clip. */
export function Screen({ player, h, p, beat, media, picked, playing, onPick, onDraft, onPlay, onWrite }: Props) {
  const room = useRef<HTMLDivElement>(null), canvas = useRef<HTMLCanvasElement>(null), [rw, rh] = useRoom(room);
  const [waiting, setWaiting] = useState(false), [lines, setLines] = useState<[boolean, boolean]>([false, false]);
  const files = useRef(media);
  const k = Math.max(0.01, Math.min((rw - 32) / p.w, (rh - 28) / p.h)), cw = Math.round(p.w * k), ch = Math.round(p.h * k);

  const first = useRef(p);
  useEffect(() => {
    const it = player.current = new Player(canvas.current!, first.current, { source: (c) => address(files.current, c), onFrame: beat.tell, onPlay, onWait: setWaiting });
    return () => { it.close(); player.current = null; };
  }, [player, beat, onPlay]);
  useEffect(() => { files.current = media; player.current?.refresh(); }, [media, player]);
  useEffect(() => { player.current?.set(p); }, [p, player]);
  useEffect(() => {
    const d = Math.min(devicePixelRatio, p.w / cw); // more than the project has shows nothing more
    if (rw) player.current?.resize(cw * d, ch * d);
  }, [cw, ch, rw, p.w, player]);

  const one = picked.size === 1 ? find(p, [...picked][0]) : undefined;
  const seen = useBeat(beat, (f) => { const n = shown(p, f); return !!one && one.kind !== "sound" && n >= one.at && n < end(one); });
  const c = seen && !playing ? one : undefined;

  /** The highest clip under a point of the window. */
  const under = (x: number, y: number): Clip | undefined => {
    const b = canvas.current!.getBoundingClientRect(), px = (x - b.left) / k, py = (y - b.top) / k;
    return layers(p, shown(p, beat.at)).toReversed().find(({ clip }) => {
      const [w, hi] = size(p, clip), a = (-(clip.turn ?? 0) * Math.PI) / 180, dx = px - (clip.x ?? 0.5) * p.w, dy = py - (clip.y ?? 0.5) * p.h;
      return Math.abs(dx * Math.cos(a) - dy * Math.sin(a)) <= w / 2 && Math.abs(dx * Math.sin(a) + dy * Math.cos(a)) <= hi / 2;
    })?.clip;
  };

  const hold = (e: Press) => {
    if (e.button) return;
    const grip = (e.target as HTMLElement).dataset.grip, hit = grip && c ? c : under(e.clientX, e.clientY);
    if (!hit) { onPick(new Set()); return; }
    if (!picked.has(hit.id) || picked.size > 1) onPick(new Set([hit.id]));
    const el = e.currentTarget as HTMLElement, b = canvas.current!.getBoundingClientRect(), x0 = e.clientX, y0 = e.clientY;
    const mx = b.left + (hit.x ?? 0.5) * cw, my = b.top + (hit.y ?? 0.5) * ch, [w, hi] = size(p, hit), far = Math.max(8, Math.hypot(x0 - mx, y0 - my));
    let next: Project | null = null, moved = false;
    el.setPointerCapture(e.pointerId);
    const go = (m: PointerEvent) => {
      if (!moved && Math.hypot(m.clientX - x0, m.clientY - y0) < 4) return;
      moved = true;
      let to: Partial<Clip>;
      if (grip === "turn") {
        const a = (Math.atan2(m.clientY - my, m.clientX - mx) * 180) / Math.PI + 90, r = Math.round(a / 45) * 45, t = Math.abs(a - r) < 3 ? r : Math.round(a);
        to = { turn: ((t + 540) % 360) - 180 };
      } else if (grip) {
        const s = (hit.scale ?? 1) * (Math.hypot(m.clientX - mx, m.clientY - my) / far);
        to = { scale: Math.min(20, Math.max(0.02, Math.abs(s - 1) < 0.02 ? 1 : s)) };
      } else {
        // The middle and the sides of the frame hold on to it a little.
        const pull = (v: number, half: number, room: number): [number, boolean] => {
          const reach = 6 / room;
          if (Math.abs(v - 0.5) < reach) return [0.5, true];
          for (const s of hit.turn ? [] : [half, 1 - half]) if (Math.abs(v - s) < reach) return [s, false];
          return [v, false];
        };
        const [x, cx] = pull((hit.x ?? 0.5) + (m.clientX - x0) / cw, w / 2 / p.w, cw), [y, cy] = pull((hit.y ?? 0.5) + (m.clientY - y0) / ch, hi / 2 / p.h, ch);
        to = { x, y };
        setLines([cx, cy]);
      }
      next = change(h.p, hit.id, to);
      onDraft(next);
    };
    const stop = (m: PointerEvent) => {
      el.removeEventListener("pointermove", go);
      el.removeEventListener("pointerup", stop);
      el.removeEventListener("pointercancel", stop);
      setLines([false, false]);
      onDraft(null);
      if (next && m.type === "pointerup") { const n = next; h.set(() => n); }
    };
    el.addEventListener("pointermove", go);
    el.addEventListener("pointerup", stop);
    el.addEventListener("pointercancel", stop);
  };

  const box = c && size(p, c);
  return (
    <div className="screen" ref={room} onPointerDown={hold} onDoubleClick={(e) => { if (under(e.clientX, e.clientY)?.kind === "text") onWrite(); }}>
      <div className="paper" style={{ width: cw, height: ch }}>
        <canvas ref={canvas} aria-label="Preview" />
        {lines[0] && <i className="middle down" />}
        {lines[1] && <i className="middle" />}
        {c && box && (
          <div className="box" style={{ left: (c.x ?? 0.5) * cw, top: (c.y ?? 0.5) * ch, width: box[0] * k, height: box[1] * k, transform: `translate(-50%, -50%) rotate(${c.turn ?? 0}deg)` }}>
            {["nw", "ne", "sw", "se"].map((g) => <b key={g} data-grip={g} />)}
            <b data-grip="turn" />
          </div>
        )}
        {waiting && <span className="spin" aria-label="Loading" />}
      </div>
    </div>
  );
}

/** The whole frame that is drawn: at the very end that is the last one. */
export const shown = (p: Project, f: number) => Math.min(Math.floor(f + 1e-6), Math.max(0, p.tracks.reduce((m, t) => Math.max(m, t.clips.length ? end(t.clips[t.clips.length - 1]) : 0), 0) - 1));
