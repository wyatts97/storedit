import { Dialog } from "@ark-ui/react/dialog";
import { Portal } from "@ark-ui/react/portal";
import { ArrowLeftIcon, ArrowsOutIcon, CameraIcon, CaretLeftIcon, CaretRightIcon, DownloadSimpleIcon, HeartStraightIcon, InfoIcon, LinkIcon, RecordIcon, SidebarSimpleIcon, SlidersHorizontalIcon, TrashIcon, XIcon } from "./icons.tsx";
import { memo, Suspense, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { api, dayName, dayShort, motion, original, preview, sheet, thumb, type Library } from "./api.ts";
import { useAbout, useLive } from "./About.tsx";
import { Moving } from "./Moving.tsx";
import { Details, type PanelProps } from "./Panel.tsx";
import { drop, useJobs } from "./jobs.ts";
import { menuFirst, Player } from "./player/index.tsx";
import { part } from "./parts.tsx";
import { Button, fail, say } from "./ui.tsx";
import { placed, useZoom, Zoomer, zoomKey } from "./zoom.tsx";

const TWICE = 300; // milliseconds between the two taps of a double tap
const CLOSER = 2.5; // how much larger that makes a photo
const HOLD = 300; // milliseconds a finger or the mouse rests on a live photo before it plays
const GLIDE = 200; // milliseconds a swiped picture takes to get there, as in style.css
const AWAY = 110, FLICK = 0.5; // pixels down, or pixels each millisecond, that put the file away
const still = matchMedia("(prefers-reduced-motion: reduce)");

const opening = () => import("./edit/Editor.tsx");
const Editor = part(opening);

interface Props extends PanelProps {
  order: Int32Array;
  phone: boolean;
  onMove: (i: number) => void;
  onClose: () => void;
  /** Shows the details, which have no room of their own on a phone. */
  onInfo: () => void;
  /** Shows what each key does. */
  onKeys: () => void;
  editing: boolean;
  onEditing: (on: boolean) => void;
  leaving: RefObject<(() => boolean) | null>;
  onSaved: () => Promise<unknown>;
}

/** One opened file. Arrow keys, a swipe or the strip below move on, and a swipe down closes it; two fingers, the wheel, a click on a photo or two taps bring it closer. */
export default function Viewer({ order, phone, onMove, onClose, onInfo, onKeys, editing, onEditing, leaving, onSaved, ...rest }: Props) {
  const edit = () => onEditing(true), details = { ...rest, onEdit: edit };
  const { lib, i, favourite, trashed, apart, onFavourite, onTrash } = rest;
  const at = order.indexOf(i), id = lib.id[i], video = lib.k[i] === 2;
  const before = at > 0 ? order[at - 1] : -1, after = at >= 0 && at < order.length - 1 ? order[at + 1] : -1;
  const { item } = useAbout(lib, phone ? i : -1, false, rest.changes); // elsewhere the details beside it know
  const editable = !trashed && item?.editable !== false;
  const box = useRef<HTMLDivElement>(null), shape = lib.r[i] / 1000;
  const zoom = useZoom(box, id, {
    room: (el) => el.querySelector("video")?.parentElement ?? el,
    size: ([w, h]) => (w / h > shape ? [h * shape, h] : [w, w / shape]),
    drags: (on) => !controls(on),
    onTake: () => { down.current = null; clearTimeout(wait.current); shift(0); pull(0); },
  }), close = zoom.z > 1;
  const [sharp, setSharp] = useState(-1); // the photo that was brought closer, which then shows its real pixels
  if (close && !video && sharp !== id) setSharp(id);
  const [wide, setWide] = useState(false); // without the details

  // A live photo plays from its button, or for as long as it is held.
  const live = useLive(lib, i), [playing, setPlaying] = useState(0), wait = useRef(0), held = useRef(false);
  if (close && playing) setPlaying(0);
  const holding = () => {
    held.current = true;
    down.current = null; // so it is no swipe or tap any more
    setPlaying(id);
    const c = new AbortController(), stop = () => { c.abort(); setPlaying(0); };
    for (const e of ["pointerup", "pointercancel", "blur"]) addEventListener(e, stop, { signal: c.signal, capture: true });
  };

  // The next picture is ready before it is asked for.
  useEffect(() => {
    for (const n of [after, before]) if (n >= 0 && lib.k[n] === 1) new Image().src = preview(lib, n);
  }, [lib, after, before]);

  useEffect(() => { opening().catch(() => {}); }, []); // so Edit opens at once

  // A swipe takes the picture along, with the next one beside it.
  const [touched, setTouched] = useState(false), going = useRef(0), tapped = useRef({ at: 0, x: 0, y: 0 });
  const shift = (x: number, glide = false) => {
    const b = box.current;
    if (!b) return;
    b.toggleAttribute("data-glide", glide);
    if (x || glide) b.style.setProperty("--x", `${x}px`); else b.style.removeProperty("--x");
  };
  // One downwards takes it away, and lets what is behind show through.
  const pull = (y: number, glide = false) => {
    const b = box.current, all = b?.closest<HTMLElement>(".viewer");
    if (!b || !all) return;
    b.toggleAttribute("data-glide", glide);
    all.toggleAttribute("data-pull", y > 0);
    all.style.setProperty("--y", `${y}px`);
    all.style.setProperty("--gone", `${Math.min(1, y / (0.7 * innerHeight))}`);
  };
  useLayoutEffect(() => { clearTimeout(going.current); going.current = 0; shift(0); pull(0); clearTimeout(wait.current); setPlaying(0); }, [id]);
  useEffect(() => () => { clearTimeout(going.current); clearTimeout(wait.current); }, []);
  const down = useRef<{ x: number; y: number; moved: boolean; way?: "across" | "down"; last: number; at: number; speed: number } | null>(null);
  const swipe = {
    onPointerDown: (e: React.PointerEvent) => {
      down.current = controls(e.target as Element) || going.current || !e.isPrimary ? null : { x: e.clientX, y: e.clientY, moved: false, last: e.clientY, at: e.timeStamp, speed: 0 };
      clearTimeout(wait.current);
      held.current = false;
      if (live && !close && down.current && e.button === 0) wait.current = window.setTimeout(holding, HOLD);
    },
    onPointerMove: (e: React.PointerEvent) => {
      const d = down.current;
      if (!d) return;
      if (Math.hypot(e.clientX - d.x, e.clientY - d.y) > 8) clearTimeout(wait.current);
      if (e.pointerType !== "mouse") {
        const dx = e.clientX - d.x, dy = e.clientY - d.y;
        if (close || (visualViewport?.scale ?? 1) > 1.05) return;
        if (!d.way && Math.hypot(dx, dy) > 8) {
          if (Math.abs(dx) >= Math.abs(dy)) { d.way = "across"; setTouched(true); }
          else if (dy > 0) d.way = "down";
          else { down.current = null; return; }
        }
        if (d.way === "down") {
          const took = e.timeStamp - d.at;
          if (took > 0) { d.speed = (d.speed + (e.clientY - d.last) / took) / 2; d.last = e.clientY; d.at = e.timeStamp; }
          pull(Math.max(0, dy));
        } else if (d.way) shift((dx < 0 ? after : before) < 0 ? dx / 4 : dx); // it gives way a little where there is nothing more
        return;
      }
      if (Math.hypot(e.clientX - d.x, e.clientY - d.y) > 4) d.moved = true;
    },
    onPointerUp: (e: React.PointerEvent) => {
      clearTimeout(wait.current);
      const d = down.current;
      if (!d || e.pointerType === "mouse" || (visualViewport?.scale ?? 1) > 1.05) return;
      const dx = e.clientX - d.x, dy = e.clientY - d.y;
      if (!d.way) {
        if (!video && Math.hypot(dx, dy) < 10) tap(e);
        return;
      }
      down.current = null;
      if (d.way === "down") {
        const speed = e.timeStamp - d.at > 100 ? 0 : d.speed; // the finger came to rest
        if (dy < 30 || speed < FLICK && (dy < AWAY || speed < -0.1)) { pull(0, true); return; }
        pull(innerHeight, true);
        going.current = window.setTimeout(onClose, still.matches ? 0 : GLIDE);
        return;
      }
      const to = dx < 0 ? after : before;
      if (Math.abs(dx) < 60 || to < 0) { shift(0, true); return; }
      shift(Math.sign(dx) * box.current!.clientWidth, true);
      going.current = window.setTimeout(onMove, still.matches ? 0 : GLIDE, to);
    },
    onContextMenu: (e: React.MouseEvent) => { if (held.current) e.preventDefault(); }, // a long press opens one on Android
    onPointerCancel: () => { clearTimeout(wait.current); if (down.current?.way === "across") shift(0, true); else if (down.current?.way) pull(0, true); down.current = null; },
  };
  const closer = (e: { clientX: number; clientY: number }) => { if (close) zoom.reset(); else zoom.by(CLOSER, e); };
  const tap = (e: React.PointerEvent) => {
    const t = tapped.current, twice = e.timeStamp - t.at < TWICE && Math.hypot(e.clientX - t.x, e.clientY - t.y) < 40;
    tapped.current = { at: twice ? 0 : e.timeStamp, x: e.clientX, y: e.clientY };
    if (twice) closer(e);
  };
  const toggle = (e: React.MouseEvent<HTMLImageElement>) => {
    if (held.current || down.current?.moved || (e.nativeEvent as PointerEvent).pointerType !== "mouse") return; // fingers tap twice instead
    closer(e);
  };

  const key = (e: KeyboardEvent) => {
    if (!editing && "+=-".includes(e.key) && !(e.target as Element).closest("input, textarea") && !document.querySelector(".pop, [data-scope=drawer]") && !e.ctrlKey && !e.metaKey && !e.altKey && zoomKey(zoom, e.key)) { e.preventDefault(); return; }
    if (editing || (e.target as Element).closest(".player, video, input, textarea") || document.querySelector(".pop, [data-scope=drawer]") || e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === "ArrowRight" && after >= 0) onMove(after);
    else if (e.key === "ArrowLeft" && before >= 0) onMove(before);
    else if (e.key === "f" && !trashed && !apart) onFavourite();
    else if (e.key === "e" && !trashed) { if (!phone) document.querySelector<HTMLElement>(".side .edit")?.click(); else if (editable) edit(); }
    else if (e.key === "l" && live && !close) setPlaying(playing ? 0 : id);
    else if (e.key === "Delete" && !trashed) onTrash();
    else if (e.key === "F2" && !trashed) document.querySelector<HTMLElement>(".side [data-part=edit-trigger]")?.click();
    else if (zoomKey(zoom, e.key)) { /* 0 shows all of it */ }
    else if (e.key.toLowerCase() === "r" && editable) rest.onTurn(e.shiftKey ? 3 : 1);
    else if (e.key === "?") onKeys();
    else if (e.key === "i") { if (phone) onInfo(); else setWide(!wide); }
    else return;
    e.preventDefault();
  };
  // Heard everywhere, as the button last pressed may be gone or hidden by now.
  const heard = useRef(key);
  useEffect(() => { heard.current = key; });
  useEffect(() => {
    const f = (e: KeyboardEvent) => heard.current(e);
    addEventListener("keydown", f);
    return () => removeEventListener("keydown", f);
  }, []);

  const full = () => void (document.fullscreenElement ? document.exitFullscreen() : box.current!.requestFullscreen()).catch(() => {});
  const like = !trashed && !apart && <Button look="icon" data-liked={favourite || undefined} aria-pressed={favourite} aria-label="Favourite" title="Favourite (f)" onClick={onFavourite}><HeartStraightIcon /></Button>;
  const download = <Button asChild look="icon" aria-label="Download" title="Download"><a href={`/api/file/${id}?download=1`} download><DownloadSimpleIcon /></a></Button>;
  const bin = !trashed && <Button look="icon" aria-label={apart ? "Delete forever" : "Move to trash"} title={apart ? "Delete forever (Delete)" : "Move to trash (Delete)"} onClick={onTrash}><TrashIcon /></Button>;

  const frame = !trashed && video && <Button look="icon" aria-label="Save this frame as a photo" title="Save this frame as a photo" onClick={() => {
    api.frame(id, box.current!.querySelector("video")!.currentTime).then(onSaved).then(() => say("Saved the frame as a photo"), fail);
  }}><CameraIcon /></Button>;

  return (
    <Dialog.Root open closeOnInteractOutside={false} onEscapeKeyDown={(e) => {
      const name = (e.target as Element).closest?.("[data-scope=editable][data-part=root]"); // Escape there only leaves the name
      if ((e.target as Element).closest?.(".words")) e.preventDefault();
      else if (name) { e.preventDefault(); name.querySelector<HTMLElement>("[data-part=cancel-trigger]")?.click(); }
      else menuFirst.onEscapeKeyDown(e);
    }} onOpenChange={(d) => { if (d.open || menuFirst.stays()) return; if (!editing) onClose(); else if (leaving.current?.() ?? true) onEditing(false); }} finalFocusEl={() => document.querySelector<HTMLElement>(`.tile[data-i="${i}"]`)} initialFocusEl={() => document.querySelector<HTMLElement>(".viewer")}>
      <Portal>
        <Dialog.Positioner>
          <Dialog.Content className={editing ? `viewer editing${video ? " cuts" : ""}` : wide ? "viewer wide" : "viewer"} aria-label={`${video ? "Video" : "Photo"}, ${dayName(lib.t[i])}`}>
            {editing ? <Suspense fallback={<div className="look"><span className="spin" /></div>}><Editor key={id} lib={lib} i={i} leaving={leaving} onClose={() => onEditing(false)} onSaved={onSaved} /></Suspense> : <>
            {phone ? (
              <div className="top">
                <Button look="icon" aria-label="Close" onClick={onClose}><XIcon /></Button>
                <strong>{dayShort(lib.t[i])}</strong>
                <Button look="icon" aria-label="Details" onClick={onInfo}><InfoIcon /></Button>
              </div>
            ) : (
              <div className="top">
                <Button onClick={onClose}><ArrowLeftIcon />Library</Button>
                <strong>{dayName(lib.t[i])}</strong>
                <Button look="icon" aria-label="Details" aria-pressed={!wide} title="Show or hide details (i)" onClick={() => setWide(!wide)}><SidebarSimpleIcon /></Button>
              </div>
            )}
            <div className="look" data-near={close || undefined} data-live={live || undefined} ref={box} style={placed(zoom)} {...swipe}>
              {video
                ? <Player src={original(lib, i)} poster={thumb(lib, i)} sheet={sheet(lib, i)} download={`/api/file/${id}?download=1`} autoPlay />
                // The same element all along, as fingers on one that goes away are lost.
                : <img key={id} src={sharp === id ? original(lib, i) : preview(lib, i)} alt="" draggable={false} onClick={toggle} style={{ backgroundImage: `url(${sharp === id ? preview(lib, i) : thumb(lib, i)})` }}
                    onError={(e) => { const el = e.currentTarget, o = original(lib, i); if (!el.dataset.other) { el.dataset.other = "1"; el.src = el.src.endsWith(o) ? preview(lib, i) : o; } }} />}
              {live && !close && playing === id && <Moving src={motion(lib, i)} onEnd={() => setPlaying(0)} />}
              {live && !close && <Button look="soft small live" aria-pressed={playing === id} aria-label="Play the live photo" title="Play (l), or hold the photo" onClick={() => setPlaying(playing ? 0 : id)}><RecordIcon />Live</Button>}
              {touched && !close && [before, after].map((n, k) => n >= 0 && <img key={`${lib.id[n]} beside`} className="beside" data-after={k || undefined} src={lib.k[n] === 1 ? preview(lib, n) : thumb(lib, n)} alt="" draggable={false} style={{ backgroundImage: `url(${thumb(lib, n)})` }} onError={(e) => { e.currentTarget.hidden = true; }} />)}
            </div>
            {phone && (
              <div className="handy">
                {!trashed && !apart && <Button look="icon" aria-label="Share" onClick={rest.onShare}><LinkIcon /></Button>}
                {editable && <Button look="icon" aria-label="Edit" onClick={edit}><SlidersHorizontalIcon /></Button>}
                {like}{download}{bin}
              </div>
            )}
            {!phone && <>
              <div className="tools">
                <div>{like}{download}{frame}{bin}</div>
                <div>
                  <Button look="icon" aria-label="Previous" disabled={before < 0} onClick={() => onMove(before)}><CaretLeftIcon /></Button>
                  <span>{(at + 1).toLocaleString("en")} of {order.length.toLocaleString("en")}</span>
                  <Button look="icon" aria-label="Next" disabled={after < 0} onClick={() => onMove(after)}><CaretRightIcon /></Button>
                </div>
                <div><Zoomer zoom={zoom} />{!video && <Button look="icon" aria-label="Full screen" title="Full screen" onClick={full}><ArrowsOutIcon /></Button>}</div>
              </div>
              <Strip lib={lib} order={order} at={at} onMove={onMove} />
              <section className="side" aria-label="Details"><Details {...details} /></section>
            </>}
            <Making id={id} />
            </>}
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  );
}

/** Whether this belongs to the buttons of the player, or is that of a live photo. */
const controls = (on: Element) => !!on.closest(".live") || !!on.closest(".player") && !on.matches("video, .media-container, .trouble, .trouble p");

/** Tells that a new version of this video is on its way. */
function Making({ id }: { id: number }) {
  const j = useJobs().jobs.find((j) => j.file === id && j.kind === "edit");
  return j && (
    <div className="making float" role="status">
      {!j.error && <span className="spin" aria-hidden />}
      <span>{j.error ?? (j.progress < 0 ? "The new version is waiting its turn" : `Making the new version, ${Math.round(100 * j.progress)}%`)}</span>
      <Button look="small icon" aria-label={j.error ? "Close" : "Cancel"} onClick={() => void drop(j.id)}><XIcon /></Button>
    </div>
  );
}

const EACH = 94; // one picture and its gap

/** The files beside the opened one, which stays in the middle except near either end. */
const Strip = memo(function Strip({ lib, order, at, onMove }: { lib: Library; order: Int32Array; at: number; onMove: (i: number) => void }) {
  const box = useRef<HTMLElement>(null);
  const [room, setRoom] = useState(0);
  useLayoutEffect(() => {
    const o = new ResizeObserver(() => setRoom(Math.floor((box.current!.clientWidth - 28 + 6) / EACH)));
    o.observe(box.current!);
    return () => o.disconnect();
  }, []);
  const from = Math.max(0, Math.min(at - (room >> 1), order.length - room));
  return (
    <nav className="strip" ref={box} aria-label="Files beside this one">
      {Array.from(order.subarray(from, from + room), (i) => (
        <button key={lib.id[i]} tabIndex={-1} aria-label={`${lib.k[i] === 2 ? "Video" : "Photo"}, ${dayName(lib.t[i])}`} aria-current={i === order[at] || undefined} onClick={() => onMove(i)}>
          <img src={thumb(lib, i)} alt="" draggable={false} onError={(e) => { e.currentTarget.hidden = true; }} />
        </button>
      ))}
    </nav>
  );
});
