import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { clock, dayHead, dayMark, dayName, files, monthName, original, thumb, year, type Library } from "./api.ts";
import { CopySimpleIcon, FileIcon, FolderIcon } from "./icons.tsx";
import { GAP, HEADING, layout, rowAt, rowOf, type Layout } from "./layout.ts";

const AHEAD = 700; // pixels drawn above and below the window
const CORNER = 44; // clicking this corner of a picture adds it to the selection
const HEAD = 92, FOOT = 110; // covered by what floats above and below
const still = matchMedia("(prefers-reduced-motion: reduce)");

export type How = "toggle" | "range";

interface Props {
  lib: Library;
  order: Int32Array;
  /** The library position last opened or moved to, or -1. */
  current: number;
  /** File ids. */
  picked: ReadonlySet<number>;
  favourites: ReadonlySet<number>;
  /** File ids that may be duplicates. */
  twins: ReadonlySet<number>;
  /** The list goes back to the top when this changes. */
  place: string;
  /** A plain click on a picture. */
  onPress: (i: number) => void;
  onPick: (i: number, how: How) => void;
  /** A click on the badge of a duplicate. */
  onTwin: (i: number) => void;
  onOpen: (i: number) => void;
  onMove: (i: number) => void;
  /** A right click, or the menu key, on a picture. */
  onMenu: (i: number, at: { x: number; y: number }, from: HTMLElement) => void;
  empty: ReactNode;
  /** What scrolls along above the first day. */
  title: ReactNode;
}

export function Grid({ lib, order, current, picked, favourites, twins, place, onPress, onPick, onTwin, onOpen, onMove, onMenu, empty, title }: Props) {
  const box = useRef<HTMLDivElement>(null), body = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const target = width < 600 ? 170 : 250;
  const l = useMemo(() => (width ? layout(lib, order, width, target) : null), [lib, order, width, target]);
  const [range, setRange] = useState<[number, number]>([0, 0]);
  const [fast, setFast] = useState(false);
  const [playing, setPlaying] = useState(-1);

  useLayoutEffect(() => {
    const el = box.current!;
    const measure = () => setWidth(body.current!.clientWidth);
    measure();
    const o = new ResizeObserver(measure);
    o.observe(el);
    return () => o.disconnect();
  }, []);

  const update = useCallback(() => {
    if (!l) return;
    const el = box.current!, y = el.scrollTop - body.current!.offsetTop;
    const a = rowAt(l, y - AHEAD), b = rowAt(l, y + el.clientHeight + AHEAD) + 1;
    setRange((r) => (r[0] === a && r[1] === b ? r : [a, b]));
  }, [l]);
  useLayoutEffect(update, [update]);

  // Another folder or search starts from the top; new or deleted files do not move you.
  useLayoutEffect(() => { box.current!.scrollTop = 0; }, [place]);

  // While the list flies past, draw empty frames and ask for no pictures nobody will see.
  const last = useRef({ y: 0, at: 0, timer: 0, hover: 0 });
  const onScroll = () => {
    const s = last.current, y = box.current!.scrollTop, now = performance.now();
    if (Math.abs(y - s.y) > 5 * Math.max(8, now - s.at)) setFast(true);
    s.y = y;
    s.at = now;
    clearTimeout(s.timer);
    s.timer = window.setTimeout(() => setFast(false), 90);
    stop();
    update();
  };

  // Resting the mouse on a video plays it there.
  const stop = () => { clearTimeout(last.current.hover); setPlaying(-1); };
  const onOver = (e: React.PointerEvent) => {
    const t = (e.target as Element).closest<HTMLElement>("[data-video]");
    if (e.pointerType !== "mouse" || still.matches || t?.contains(e.relatedTarget as Node | null)) return;
    stop();
    if (t) last.current.hover = window.setTimeout(() => setPlaying(Number(t.dataset.i)), 300);
  };

  const clicked = useRef(-1000);
  // Keep the current picture in view when it is moved with the arrow keys.
  useEffect(() => {
    if (!l || current < 0 || performance.now() - clicked.current < 100) return; // what was clicked is in view
    const at = l.order.indexOf(current);
    if (at < 0) return;
    const r = rowOf(l, at), el = box.current!, top = l.top[r] + body.current!.offsetTop, bottom = top + l.height[r];
    if (top < el.scrollTop + HEAD) el.scrollTop = top - HEAD - HEADING;
    else if (bottom > el.scrollTop + el.clientHeight - FOOT) el.scrollTop = bottom - el.clientHeight + FOOT;
    // Only when the choice changes: resizing must not make the page jump.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current]);

  // One set of handlers for every picture.
  const tile = (e: React.SyntheticEvent) => {
    const t = (e.target as Element).closest<HTMLElement>("[data-i]");
    return t ? { t, i: Number(t.dataset.i) } : null;
  };
  const space = useRef(false);
  const onClick = (e: React.MouseEvent) => {
    const x = tile(e), s = space.current, held = hold.current.done;
    space.current = hold.current.done = false;
    if (!x || held) return;
    clicked.current = performance.now();
    const r = x.t.getBoundingClientRect();
    const corner = e.detail > 0 && e.clientX - r.left < CORNER && e.clientY - r.top < CORNER && matchMedia("(hover: hover)").matches;
    if (e.shiftKey && !s) onPick(x.i, "range");
    else if (s || e.ctrlKey || e.metaKey || corner) onPick(x.i, "toggle");
    else if ((e.target as Element).closest(".dupe")) onTwin(x.i);
    else onPress(x.i);
  };
  const onKey = (e: React.KeyboardEvent) => {
    const x = tile(e);
    if (e.key === "Enter" && x) { e.preventDefault(); onOpen(x.i); return; }
    space.current = e.key === " "; // a picture is a button, so letting go of the space bar clicks it
    const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!step || !order.length) return;
    e.preventDefault();
    const next = order[Math.min(order.length - 1, Math.max(0, order.indexOf(x ? x.i : current) + step))];
    if (e.shiftKey) onPick(next, "range"); else onMove(next);
    requestAnimationFrame(() => box.current?.querySelector<HTMLElement>(`[data-i="${next}"]`)?.focus({ preventScroll: true }));
  };
  // Holding a finger on a picture selects it. Scrolling cancels that.
  const hold = useRef({ timer: 0, done: false });
  const release = () => clearTimeout(hold.current.timer);
  const onDown = (e: React.PointerEvent) => {
    const x = tile(e);
    release();
    hold.current.done = false;
    if (x && e.pointerType === "touch") hold.current.timer = window.setTimeout(() => { hold.current.done = true; navigator.vibrate?.(10); onPick(x.i, "toggle"); }, 420);
  };

  const onContext = (e: React.MouseEvent) => {
    const x = tile(e);
    if (hold.current.done) e.preventDefault(); // a finger held down has selected it already
    if (hold.current.done || !x || e.shiftKey) return; // with Shift the browser's own menu opens
    e.preventDefault();
    stop();
    onMenu(x.i, { x: e.clientX, y: e.clientY }, x.t);
  };

  const long = !!l && width >= 600 && l.total > 1.5 * innerHeight;
  const rows = [];
  if (l) for (let r = range[0]; r < Math.min(range[1], l.count); r++) {
    let mark = "", here = -1;
    for (let k = l.start[r]; k < l.end[r]; k++) {
      const id = lib.id[l.order[k]];
      mark += (picked.has(id) ? 1 : 0) + (favourites.has(id) ? 2 : 0) + (twins.has(id) ? 4 : 0);
      if (l.order[k] === playing) here = playing;
    }
    rows.push(<Row key={r} lib={lib} l={l} r={r} fast={fast} mark={mark} playing={here} />);
  }
  return (
    <>
      <div className={long ? "scroller" : "scroller bar"} ref={box} onScroll={onScroll} onKeyDown={onKey} onClick={onClick} onPointerOver={onOver} onPointerLeave={stop}
        onPointerDown={onDown} onPointerUp={release} onPointerCancel={release} onContextMenu={onContext} tabIndex={-1}>
        {title}
        {order.length === 0 && empty}
        <div ref={body} style={{ height: l?.total ?? 0, position: "relative" }}>{rows}</div>
      </div>
      {long && <Dates lib={lib} l={l} box={box} body={body} />}
    </>
  );
}

/** mark has one digit per picture: 1 when picked, plus 2 for a favourite and 4 for a duplicate. */
const Row = memo(function Row({ lib, l, r, fast, mark, playing }: { lib: Library; l: Layout; r: number; fast: boolean; mark: string; playing: number }) {
  const [show, setShow] = useState(!fast);
  if (!fast && !show) setShow(true); // once shown, stays shown
  const a = l.start[r], b = l.end[r], h = l.height[r];
  if (a === b) return <Day lib={lib} l={l} r={r} />;
  const tiles = [];
  for (let k = a, x = 0; k < b; k++) {
    const i = l.order[k], w = (lib.r[i] / 1000) * h, video = lib.k[i] === 2, m = Number(mark[k - a]);
    tiles.push(
      <button key={lib.id[i]} data-i={i} data-video={video || undefined} className="tile" data-on={(m & 1) > 0 || undefined}
        aria-label={`${video ? "Video" : "Photo"}, ${dayName(lib.t[i])}${m & 2 ? ", favourite" : ""}${m & 4 ? ", may be a duplicate" : ""}${m & 1 ? ", selected" : ""}`} style={{ left: x, width: w }}>
        {show && <img src={thumb(lib, i)} alt="" decoding="async" draggable={false} onError={(e) => { e.currentTarget.hidden = true; }} />}
        {i === playing && <video src={original(lib, i)} autoPlay muted loop playsInline disablePictureInPicture onPlaying={(e) => { e.currentTarget.style.opacity = "1"; }} />}
        {video && <span className="time">{clock(lib.d[i] / 10)}</span>}
        {(m & 4) > 0 && <span className="dupe" title="May be a duplicate. Click to compare."><CopySimpleIcon /></span>}
        {(m & 2) > 0 && <svg className="heart" viewBox="0 0 256 256" aria-hidden><path d="M240,98a57.63,57.63,0,0,1-17,41L133.7,229.62a8,8,0,0,1-11.4,0L33,139a58,58,0,0,1,82-82.1L128,69.05l13.09-12.19A58,58,0,0,1,240,98Z" /></svg>}
      </button>,
    );
    x += w + GAP;
  }
  return <div className="row" style={{ top: l.top[r], height: h }}>{tiles}</div>;
});

/** A day, how many files it has, and their folder when they share one. */
function Day({ lib, l, r }: { lib: Library; l: Layout; r: number }) {
  const from = l.start[r];
  let next = r + 1;
  while (next < l.count && l.start[next] !== l.end[next]) next++;
  const to = l.end[next - 1], folder = lib.f[l.order[from]];
  let shared = lib.dirs[folder].split("/").pop();
  for (let k = from; k < to && shared; k++) if (lib.f[l.order[k]] !== folder) shared = "";
  return <div className="day" style={{ top: l.top[r] }}><h2>{dayHead(lib.t[l.order[from]])}</h2>{shared && <span className="meta"><FolderIcon aria-label="Folder" /><span>{shared}</span></span>}<span className="meta"><FileIcon aria-hidden />{files(to - from)}</span></div>;
}

const APART = 24; // pixels between two dates

/** The dates down the side. Click or drag to go there. It moves by itself, without drawing the pictures again. */
const Dates = memo(function Dates({ lib, l, box, body }: { lib: Library; l: Layout; box: RefObject<HTMLDivElement | null>; body: RefObject<HTMLDivElement | null> }) {
  const bar = useRef<HTMLDivElement>(null), here = useRef<HTMLElement>(null);
  const [height, setHeight] = useState(0);
  useLayoutEffect(() => {
    const o = new ResizeObserver(() => setHeight(bar.current!.clientHeight));
    o.observe(bar.current!);
    return () => o.disconnect();
  }, []);

  const marks = useMemo(() => {
    const years: { y: number; text: string; big: boolean }[] = [], months: typeof years = [];
    let was = "";
    for (let r = 0; r < l.count && height; r++) {
      if (l.start[r] !== l.end[r]) continue;
      const t = lib.t[l.order[l.start[r]]], y = (l.top[r] / l.total) * height, now = `${year(t)}`, m = now + monthName(t);
      if (m === was) continue;
      if (!was.startsWith(now)) { if (y - (years.at(-1)?.y ?? -APART) >= APART) years.push({ y, text: now, big: true }); }
      else months.push({ y, text: monthName(t), big: false });
      was = m;
    }
    // Years come first; months go where there is room left.
    const out = [...years];
    let last = -APART, k = 0;
    for (const m of months) {
      while (k < years.length && years[k].y <= m.y) last = Math.max(last, years[k++].y);
      if (m.y - last >= APART && (k === years.length || years[k].y - m.y >= APART)) { out.push(m); last = m.y; }
    }
    return out;
  }, [lib, l, height]);

  useLayoutEffect(() => {
    const el = box.current!;
    const move = () => {
      const y = Math.max(0, Math.min(el.scrollTop, l.total)), text = dayMark(lib.t[l.order[l.start[rowAt(l, el.scrollTop + HEAD + 8 - body.current!.offsetTop)]]]);
      here.current!.style.transform = `translateY(${(y / l.total) * height - 14}px)`;
      if (here.current!.textContent !== text) { here.current!.textContent = text; bar.current!.ariaValueText = text; }
      bar.current!.ariaValueNow = String(Math.round((100 * y) / l.total));
    };
    // The date shows while scrolling, then fades so it never sits over anything for long.
    let quiet = 0;
    const scrolled = () => {
      move();
      bar.current!.dataset.live = "";
      clearTimeout(quiet);
      quiet = window.setTimeout(() => delete bar.current?.dataset.live, 1200);
    };
    move();
    el.addEventListener("scroll", scrolled, { passive: true });
    return () => { el.removeEventListener("scroll", scrolled); clearTimeout(quiet); };
  }, [lib, l, height, box, body]);

  const to = (e: React.PointerEvent) => { box.current!.scrollTop = ((e.clientY - bar.current!.getBoundingClientRect().top) / height) * l.total; };
  const onKeyDown = (e: React.KeyboardEvent) => {
    const el = box.current!, page = el.clientHeight * 0.9;
    const y = { ArrowDown: el.scrollTop + page, ArrowUp: el.scrollTop - page, PageDown: el.scrollTop + 10 * page, PageUp: el.scrollTop - 10 * page, Home: 0, End: l.total }[e.key];
    if (y === undefined) return;
    e.preventDefault();
    el.scrollTop = y;
  };
  return (
    <div className="dates" ref={bar} role="slider" tabIndex={0} aria-label="Date" aria-orientation="vertical" aria-valuemin={0} aria-valuemax={100} onKeyDown={onKeyDown}
      onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); to(e); }} onPointerMove={(e) => { if (e.buttons) to(e); }}>
      {marks.map((m) => <span key={m.y} data-year={m.big || undefined} style={{ top: m.y }}>{m.text}</span>)}
      <b ref={here} />
    </div>
  );
});
