import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { Card, marked } from "./About.tsx";
import { bytes, clock, dayBeside, dayHead, dayHeadShort, dayMark, dayName, files, monthName, original, placeOf, preview, thumb, year, type Group, type Library } from "./api.ts";
import { CaretUpDownIcon, CopySimpleIcon, FileIcon, FolderIcon } from "./icons.tsx";
import { HEADING, layout, moved, rowAt, rowOf, runs, type Layout } from "./layout.ts";
import type { Top } from "./place.ts";
import { slide } from "./slide.ts";
import type { Heads } from "./sorting.ts";
import { SIZES } from "./zoom.ts";

const AHEAD = 700; // pixels drawn above and below the window
const CORNER = 44; // clicking this corner of a picture adds it to the selection
const HEAD = 92, FOOT = 110; // covered by what floats above and below
const REST = 500; // milliseconds the mouse rests on a picture before its details show
const GRACE = 250; // and how long they stay, for the mouse to get to them
const still = matchMedia("(prefers-reduced-motion: reduce)");

export type How = "toggle" | "range";

interface Props {
  lib: Library;
  order: Int32Array;
  /** Headings in place of the days, when not sorted by date. */
  heads: Heads | null;
  /** The library position last opened or moved to, or -1. */
  current: number;
  /** File ids. */
  picked: ReadonlySet<number>;
  favourites: ReadonlySet<number>;
  /** File ids that may be duplicates. */
  twins: ReadonlySet<number>;
  /** How large the pictures are, as a place in SIZES. */
  zoom: number;
  onZoom: (n: number) => void;
  /** The list goes back to the top when this changes, or to start if that is another one. */
  place: string;
  start: Top | null;
  /** Whether order is complete, and not waiting for an answer. */
  ready: boolean;
  /** Tells where the list is now. */
  where: RefObject<(() => Top | null) | null>;
  /** The list came to rest after scrolling. */
  onRest: () => void;
  /** A plain click on a picture. */
  onPress: (i: number) => void;
  onPick: (i: number, how: How) => void;
  /** Library positions that are picked together, such as a day. */
  onMany: (l: Int32Array, on: boolean) => void;
  /** A click on the badge of a duplicate. */
  onTwin: (i: number) => void;
  onOpen: (i: number) => void;
  onMove: (i: number) => void;
  /** A right click, or the menu key, on a picture. */
  onMenu: (i: number, at: { x: number; y: number }, from: HTMLElement) => void;
  /** Whether the details show tags, and a click on one of them. */
  tags: boolean;
  onTag: (g: Group) => void;
  onAutomatic: (name: string) => void;
  empty: ReactNode;
  /** What scrolls along above the first heading. */
  title: ReactNode;
  /** Whether the buttons of the title float beside the first date. */
  beside: boolean;
}

export function Grid({ lib, order, heads, current, picked, favourites, twins, zoom, onZoom, place, start, ready, where, onRest, onPress, onPick, onMany, onTwin, onOpen, onMove, onMenu, tags, onTag, onAutomatic, empty, title, beside }: Props) {
  const box = useRef<HTMLDivElement>(null), body = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const target = Math.round((width < 600 ? 170 : 250) * SIZES[zoom]);
  const l = useMemo(() => {
    const small = width < 600, first = beside ? width - 440 : width; // 440 as in style.css
    return width ? layout(lib, order, width, target, heads?.of, heads ? undefined : { label: small ? 138 : 200, gap: small ? 14 : 24, first, least: small ? 0.58 : 0.8 }) : null;
  }, [lib, order, heads, width, target, beside]);
  const [range, setRange] = useState<[number, number]>([0, 0]);
  const [fast, setFast] = useState(false);
  const [playing, setPlaying] = useState(-1);
  const [about, setAbout] = useState<{ i: number; box: DOMRect } | null>(null);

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
  const seen = useRef<Top | null>(null), due = useRef<Top | null>(null); // due: where to go once the list is complete
  useLayoutEffect(() => {
    due.current = start !== seen.current ? start : null;
    seen.current = start;
    box.current!.scrollTop = 0;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [place]);
  const pinch = useRef<{ x: number; y: number } | null>(null); // between the fingers
  const last = useRef({ y: 0, at: 0, timer: 0, hover: 0, rest: 0, close: 0 });
  const put = useRef(-1), before = useRef<{ l: Layout; lib: Library; place: string } | null>(null); // where show left the list, and how it was laid out
  const show = useRef((_: Top) => {});
  show.current = (t) => {
    const el = box.current, at = l ? l.order.indexOf(placeOf(lib, t.id)) : -1;
    if (!el) return;
    el.scrollTop = at < 0 ? t.y : body.current!.offsetTop + l!.top[rowOf(l!, at)] + t.off;
    put.current = el.scrollTop;
  };
  const seat = useRef((_: Layout | null): Top | null => null);
  seat.current = (l) => {
    const el = box.current;
    if (!el || !l?.count || el.scrollTop < 8) return null;
    const y = el.scrollTop - body.current!.offsetTop, first = l.start[rowAt(l, y)];
    return { id: lib.id[l.order[first]], off: y - l.top[rowOf(l, first)], y: el.scrollTop };
  };
  useLayoutEffect(() => {
    const old = before.current, was = old?.l, t = due.current;
    before.current = l && { l, lib, place };
    if (old && old.lib !== lib) setPlaying(-1); // it goes by its place in the library
    if (t && l && ready) {
      due.current = null;
      show.current(t);
      // The title may get another height with its font.
      if (document.fonts.status === "loading") void document.fonts.ready.then(() => { if (box.current?.scrollTop === put.current) show.current(t); });
    } else if (was && l && was.target !== l.target && was.order === l.order) { // what is under the fingers stays there, or else what is in the middle
      const el = box.current!, top = body.current!.offsetTop, at = pinch.current ?? { x: l.width / 2, y: el.clientHeight / 2 };
      if (pinch.current || el.scrollTop > 8) {
        el.scrollTop = top + moved(was, l, at.x, el.scrollTop - top + at.y) - at.y;
        last.current.y = el.scrollTop; // or it would seem to fly past
        update();
      }
      pinch.current = null;
    } else if (old && l && old.lib !== lib && old.place === place && old.l.width === l.width && old.l.target === l.target) { // files came or went
      slide(box.current!, body.current!, old, { l, lib }, AHEAD, HEAD, !still.matches && !fast);
      last.current.y = box.current!.scrollTop;
      update();
    } else if (was && l && was.width !== l.width && was.order === l.order) { // another width gives every row above another height
      const t = seat.current(was);
      if (t) show.current(t);
    }
  }, [lib, l, ready, place, update]);
  useLayoutEffect(() => {
    where.current = () => due.current ?? seat.current(l);
    return () => { where.current = null; };
  }, [l, where]);

  // While the list flies past, draw empty frames and ask for no pictures nobody will see.
  const onScroll = () => {
    const s = last.current, y = box.current!.scrollTop, now = performance.now();
    if (Math.abs(y - s.y) > 5 * Math.max(8, now - s.at)) setFast(true);
    s.y = y;
    s.at = now;
    clearTimeout(s.timer);
    s.timer = window.setTimeout(() => { setFast(false); onRest(); }, 90);
    if (y > 8) due.current = null; // someone went on by themselves
    stop();
    update();
  };

  // Resting the mouse on a picture shows its details, and on a video plays it there too.
  const quiet = useCallback(() => { clearTimeout(last.current.rest); clearTimeout(last.current.close); setAbout(null); }, []);
  const stop = () => { clearTimeout(last.current.hover); setPlaying(-1); quiet(); };
  const stay = () => clearTimeout(last.current.close);
  const leave = () => { // on the way to the details, maybe
    clearTimeout(last.current.hover);
    clearTimeout(last.current.rest);
    setPlaying(-1);
    stay();
    if (!marked()) last.current.close = window.setTimeout(() => setAbout(null), GRACE);
  };
  const onOver = (e: React.PointerEvent) => {
    const t = (e.target as Element).closest<HTMLElement>("[data-i]");
    if (e.pointerType !== "mouse" || e.buttons || t?.contains(e.relatedTarget as Node | null)) return;
    leave();
    if (!t || marked()) return;
    const i = Number(t.dataset.i);
    if (i === about?.i) stay();
    if (t.dataset.video && !still.matches) last.current.hover = window.setTimeout(() => setPlaying(i), 300);
    if (i !== about?.i) last.current.rest = window.setTimeout(() => { stay(); setAbout({ i, box: t.getBoundingClientRect() }); }, REST);
  };
  useEffect(() => quiet, [quiet, l]); // what it is about may have moved or gone

  const clicked = useRef(-1000);
  // Keep the current picture in view when it is moved with the arrow keys.
  const chosen = current < 0 ? 0 : lib.id[current]; // new files change its place in the library, not which one it is
  useEffect(() => {
    if (!l || current < 0 || performance.now() - clicked.current < 100) return; // what was clicked is in view
    const at = l.order.indexOf(current);
    if (at < 0) return;
    const r = rowOf(l, at), el = box.current!, top = l.top[r] + body.current!.offsetTop, bottom = top + l.height[r];
    if (top < el.scrollTop + HEAD) el.scrollTop = top - HEAD - HEADING;
    else if (bottom > el.scrollTop + el.clientHeight - FOOT) el.scrollTop = bottom - el.clientHeight + FOOT;
    // Only when the choice changes: resizing must not make the page jump.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [chosen]);

  // One set of handlers for every picture.
  const tile = (e: React.SyntheticEvent) => {
    const t = (e.target as Element).closest<HTMLElement>("[data-i]");
    return t ? { t, i: Number(t.dataset.i) } : null;
  };
  const space = useRef(false);
  const onClick = (e: React.MouseEvent) => {
    const x = tile(e), s = space.current, held = hold.current.done;
    space.current = hold.current.done = false;
    const day = (e.target as Element).closest<HTMLElement>("[data-run]");
    if (day && l) { onMany(l.order.subarray(Number(day.dataset.run), Number(day.dataset.to)), day.ariaChecked !== "true"); return; }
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
  // Two fingers make the pictures larger or smaller, a step at a time.
  const step = useRef((_: number): boolean => false);
  step.current = (by) => { if (!(zoom + by in SIZES)) return false; onZoom(zoom + by); return true; };
  useEffect(() => {
    const el = box.current!, c = new AbortController(), on = { signal: c.signal, passive: false };
    let from = 0, going = new AbortController();
    const apart = ([a, b]: TouchList) => Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
    const stay = (e: Event) => { if (e.cancelable) e.preventDefault(); };
    el.addEventListener("touchstart", (e) => {
      going.abort();
      if (e.touches.length !== 2) return;
      from = apart(e.touches);
      // The pictures touched may be drawn anew on the way. What they were still hears the fingers.
      going = new AbortController();
      for (const t of e.touches) t.target.addEventListener("touchmove", move as EventListener, { signal: going.signal, passive: false });
      stay(e);
      clearTimeout(hold.current.timer);
      hold.current.done = true; // letting go opens nothing
    }, on);
    const move = (e: TouchEvent) => {
      if (e.touches.length !== 2) return;
      stay(e);
      const now = apart(e.touches), by = now > from * 1.25 ? 1 : now < from / 1.25 ? -1 : 0;
      if (!by) return;
      from = now;
      const [a, b] = e.touches, r = el.getBoundingClientRect();
      if (step.current(by)) pinch.current = { x: (a.clientX + b.clientX) / 2 - body.current!.getBoundingClientRect().left, y: (a.clientY + b.clientY) / 2 - r.top };
    };
    el.addEventListener("gesturestart", stay, on); // the page itself stays as it is on an iPhone
    return () => { c.abort(); going.abort(); };
  }, []);
  const onDown = (e: React.PointerEvent) => {
    const x = tile(e);
    release();
    quiet();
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

  const long = !!l && l.total > (width < 600 ? 3 : 1.5) * innerHeight;
  const rows = [];
  if (l) for (let r = range[0]; r < Math.min(range[1], l.count); r++) {
    let mark = "", here = -1;
    if (l.start[r] === l.end[r] && picked.size) { // a heading is marked when all under it is picked
      for (let [k, end] of runs(l, r)) {
        while (k < end && picked.has(lib.id[l.order[k]])) k++;
        mark += k === end ? 1 : 0;
      }
    }
    for (let k = l.start[r]; k < l.end[r]; k++) {
      const id = lib.id[l.order[k]];
      mark += (picked.has(id) ? 1 : 0) + (favourites.has(id) ? 2 : 0) + (twins.has(id) ? 4 : 0);
      if (l.order[k] === playing) here = playing;
    }
    rows.push(<Row key={r} lib={lib} l={l} heads={heads} r={r} fast={fast} mark={mark} playing={here} />);
  }
  return (
    <>
      <div className={long ? "scroller" : "scroller bar"} ref={box} onScroll={onScroll} onKeyDown={onKey} onClick={onClick} onPointerOver={onOver} onPointerLeave={leave}
        onPointerDown={onDown} onPointerUp={release} onPointerCancel={release} onContextMenu={onContext} tabIndex={-1}>
        {title}
        {order.length === 0 && empty}
        <div ref={body} style={{ height: l?.total ?? 0, position: "relative" }}>{rows}</div>
      </div>
      {about && <Card key={lib.id[about.i]} lib={lib} {...about} tags={tags} onTag={(g) => { quiet(); onTag(g); }} onAutomatic={(name) => { quiet(); onAutomatic(name); }}
        onStay={stay} onLeave={leave} onWheel={(by) => box.current!.scrollBy(0, by)} onClose={quiet} />}
      {long && <Dates lib={lib} l={l} heads={heads} box={box} body={body} />}
    </>
  );
}

/** mark has one digit per picture: 1 when picked, plus 2 for a favourite and 4 for a duplicate. For a heading it has one for each run under it, or none. */
const Row = memo(function Row({ lib, l, heads, r, fast, mark, playing }: { lib: Library; l: Layout; heads: Heads | null; r: number; fast: boolean; mark: string; playing: number }) {
  const [show, setShow] = useState(!fast), sharp = l.target * devicePixelRatio > 700; // the small pictures would look soft
  if (!fast && !show) setShow(true); // once shown, stays shown
  const a = l.start[r], b = l.end[r], h = l.height[r];
  if (a === b) {
    const all = runs(l, r);
    return all.map(([from, to], n) => <Heading key={from} lib={lib} l={l} heads={heads} r={r} from={from} to={to} room={all.length > 1 ? (all[n + 1] ? l.x[all[n + 1][0]] - 14 : l.width) - l.x[from] : 0} on={mark[n] === "1"} />);
  }
  const tiles = [];
  for (let k = a; k < b; k++) {
    const i = l.order[k], w = (lib.r[i] / 1000) * h, video = lib.k[i] === 2, small = thumb(lib, i), m = Number(mark[k - a]), size = heads?.size && bytes(heads.size[i] * 1000);
    tiles.push(
      <button key={lib.id[i]} data-i={i} data-video={video || undefined} className={w < 76 ? "tile thin" : "tile"} data-on={(m & 1) > 0 || undefined}
        aria-label={`${video ? "Video" : "Photo"}, ${dayName(lib.t[i])}${size ? `, ${size}` : ""}${m & 2 ? ", favourite" : ""}${m & 4 ? ", may be a duplicate" : ""}${m & 1 ? ", selected" : ""}`} style={{ left: l.x[k], width: w }}>
        {show && <img src={sharp && !video ? preview(lib, i) : small} style={sharp ? { background: `center / cover url(${small})` } : undefined} alt="" decoding="async" draggable={false} onError={(e) => { if (e.currentTarget.src.endsWith(small)) e.currentTarget.hidden = true; else e.currentTarget.src = small; }} />}
        {i === playing && <video src={original(lib, i)} autoPlay muted loop playsInline disablePictureInPicture onPlaying={(e) => { e.currentTarget.style.opacity = "1"; }} />}
        {(video || size && w >= 60) && <span className={video ? "time video" : "time"}>{w < 60 ? "" : size || (lib.d[i] > 0 && clock(lib.d[i] / 10))}</span>}
        {(m & 4) > 0 && <span className="dupe" title="May be a duplicate. Click to compare."><CopySimpleIcon /></span>}
        {(m & 2) > 0 && <svg className="heart" viewBox="0 0 256 256" aria-hidden><path d="M240,98a57.63,57.63,0,0,1-17,41L133.7,229.62a8,8,0,0,1-11.4,0L33,139a58,58,0,0,1,82-82.1L128,69.05l13.09-12.19A58,58,0,0,1,240,98Z" /></svg>}
      </button>,
    );
  }
  return <div className="row" style={{ top: l.top[r], height: h }}>{tiles}</div>;
});

/** A day or what else they have in common, how many files there are, and their folder when they share one. Its circle picks them all. With room given it stands beside others, and only has the date. */
function Heading({ lib, l, heads, r, from, to, room, on }: { lib: Library; l: Layout; heads: Heads | null; r: number; from: number; to: number; room: number; on: boolean }) {
  const folder = lib.f[l.order[from]], name = heads ? heads.head(l.order[from]) : (room ? l.width < 600 ? dayMark : dayBeside : l.width < 600 ? dayHeadShort : dayHead)(lib.t[l.order[from]]);
  let shared = room ? "" : lib.dirs[folder].split("/").pop();
  for (let k = from; k < to && shared; k++) if (lib.f[l.order[k]] !== folder) shared = "";
  return <div className={room ? "day beside" : "day"} data-first={!r && !room || undefined} style={room ? { top: l.top[r], left: l.x[from], width: room } : { top: l.top[r] }}><button className="whole" role="checkbox" aria-checked={on} aria-label={`Select ${name}`} title={on ? "Unselect all of these" : "Select all of these"} data-run={from} data-to={to}><i /></button><h2>{name}</h2>{shared && <span className="meta folder"><FolderIcon aria-label="Folder" /><span>{shared}</span></span>}{!room && <span className="meta"><FileIcon aria-hidden />{files(to - from)}</span>}</div>;
}

const APART = 24; // pixels between two dates

/** The dates, or other headings, down the side. Click or drag to go there. It moves by itself, without drawing the pictures again.
 *  On a phone only a grip shows, while scrolling, and the dates while it is held. See style.css. */
const Dates = memo(function Dates({ lib, l, heads, box, body }: { lib: Library; l: Layout; heads: Heads | null; box: RefObject<HTMLDivElement | null>; body: RefObject<HTMLDivElement | null> }) {
  const bar = useRef<HTMLDivElement>(null), here = useRef<HTMLElement>(null), grip = useRef<HTMLElement>(null);
  const [height, setHeight] = useState(0);
  const [reach, setReach] = useState(1); // how far the list scrolls
  useLayoutEffect(() => setReach(Math.max(1, box.current!.scrollHeight - box.current!.clientHeight)), [l, height, box]);
  useLayoutEffect(() => {
    const o = new ResizeObserver(() => setHeight(bar.current!.clientHeight));
    o.observe(bar.current!);
    return () => o.disconnect();
  }, []);

  const marks = useMemo(() => {
    const years: { y: number; text: string; big: boolean }[] = [], months: typeof years = [];
    let was = "";
    for (let k = 0, r = 0; k < l.order.length && height; k++) {
      if (!l.fresh[k]) continue;
      while (l.end[r] <= k) r++; // to its pictures; the heading is the row before
      const y = Math.min(1, l.top[r - 1] / reach) * height;
      if (heads) { if (y - (years.at(-1)?.y ?? -APART) >= APART) years.push({ y, text: heads.mark(l.order[k]), big: true }); continue; }
      const t = lib.t[l.order[k]], now = `${year(t)}`, m = now + monthName(t);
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
  }, [lib, l, heads, height, reach]);

  useLayoutEffect(() => {
    const el = box.current!;
    const move = () => {
      const part = Math.max(0, Math.min(1, el.scrollTop / reach)), i = l.order[l.start[rowAt(l, el.scrollTop + HEAD + 8 - body.current!.offsetTop)]], text = heads ? heads.here(i) : dayMark(lib.t[i]);
      here.current!.style.transform = `translateY(${part * height - 14}px)`;
      grip.current!.style.transform = `translateY(${part * height - 28}px)`;
      if (here.current!.textContent !== text) { here.current!.textContent = text; bar.current!.ariaValueText = text; }
      bar.current!.ariaValueNow = String(Math.round(100 * part));
    };
    // The date shows while scrolling, then fades so it never sits over anything for long.
    let quiet = 0;
    const scrolled = () => {
      move();
      bar.current!.dataset.live = "";
      clearTimeout(quiet);
      quiet = window.setTimeout(() => delete bar.current?.dataset.live, 1800);
    };
    move();
    el.addEventListener("scroll", scrolled, { passive: true });
    return () => { el.removeEventListener("scroll", scrolled); clearTimeout(quiet); };
  }, [lib, l, heads, height, reach, box, body]);

  const held = useRef(0); // from the middle of the grip to the finger, so that taking hold of it moves nothing
  const to = (e: React.PointerEvent) => { box.current!.scrollTop = ((e.clientY - held.current - bar.current!.getBoundingClientRect().top) / height) * reach; };
  const take = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = grip.current!, r = g.getBoundingClientRect();
    held.current = g.contains(e.target as Node) ? e.clientY - (r.top + r.bottom) / 2 : 0;
    e.currentTarget.setPointerCapture(e.pointerId);
    e.currentTarget.dataset.held = "";
    if (e.pointerType === "touch") box.current!.style.overflowY = "hidden"; // ends a flick that is still going, which would fight the finger
    to(e);
  };
  const letGo = () => { delete bar.current?.dataset.held; if (box.current) box.current.style.overflowY = ""; };
  useEffect(() => letGo, []); // the list may change under the finger
  const onKeyDown = (e: React.KeyboardEvent) => {
    const el = box.current!, page = el.clientHeight * 0.9;
    const y = { ArrowDown: el.scrollTop + page, ArrowUp: el.scrollTop - page, PageDown: el.scrollTop + 10 * page, PageUp: el.scrollTop - 10 * page, Home: 0, End: l.total }[e.key];
    if (y === undefined) return;
    e.preventDefault();
    el.scrollTop = y;
  };
  return (
    <div className="dates" ref={bar} role="slider" tabIndex={0} aria-label={heads ? "Place in the list" : "Date"} aria-orientation="vertical" aria-valuemin={0} aria-valuemax={100} onKeyDown={onKeyDown}
      onPointerDown={take} onPointerMove={(e) => { if (e.buttons) to(e); }} onLostPointerCapture={letGo}>
      {marks.map((m) => <span key={m.y} data-year={m.big || undefined} style={{ top: m.y }}>{m.text}</span>)}
      <b ref={here} />
      <i ref={grip}><CaretUpDownIcon /></i>
    </div>
  );
});
