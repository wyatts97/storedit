import { Dialog } from "@ark-ui/react/dialog";
import { Portal } from "@ark-ui/react/portal";
import { ArrowLeftIcon, ArrowsOutIcon, CameraIcon, CaretLeftIcon, CaretRightIcon, DownloadSimpleIcon, HeartStraightIcon, InfoIcon, SidebarSimpleIcon, SlidersHorizontalIcon, TrashIcon, XIcon } from "./icons.tsx";
import { memo, Suspense, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { api, dayName, dayShort, original, preview, sheet, thumb, type Library } from "./api.ts";
import { Details, type PanelProps } from "./Panel.tsx";
import { drop, useJobs } from "./jobs.ts";
import { menuFirst, Player } from "./player/index.tsx";
import { part } from "./parts.tsx";
import { Button, fail, say } from "./ui.tsx";

const opening = () => import("./edit/Editor.tsx");
const Editor = part(opening);

interface Props extends PanelProps {
  order: Int32Array;
  phone: boolean;
  onMove: (i: number) => void;
  onClose: () => void;
  /** Shows the details, which have no room of their own on a phone. */
  onInfo: () => void;
  editing: boolean;
  onEditing: (on: boolean) => void;
  leaving: RefObject<(() => boolean) | null>;
  onSaved: () => Promise<unknown>;
}

/** One opened file. Arrow keys, a swipe or the strip below move on; clicking a photo shows its real pixels. */
export default function Viewer({ order, phone, onMove, onClose, onInfo, editing, onEditing, leaving, onSaved, ...rest }: Props) {
  const edit = () => onEditing(true), details = { ...rest, onEdit: edit };
  const { lib, i, favourite, trashed, onFavourite, onTrash } = rest;
  const at = order.indexOf(i), id = lib.id[i], video = lib.k[i] === 2;
  const before = at > 0 ? order[at - 1] : -1, after = at >= 0 && at < order.length - 1 ? order[at + 1] : -1;
  const [zoom, setZoom] = useState<{ id: number; x: number; y: number } | null>(null);
  const close = zoom?.id === id ? zoom : null;
  const box = useRef<HTMLDivElement>(null);
  const [wide, setWide] = useState(false); // without the details

  // The next picture is ready before it is asked for.
  useEffect(() => {
    for (const n of [after, before]) if (n >= 0 && lib.k[n] === 1) new Image().src = preview(lib, n);
  }, [lib, after, before]);

  useEffect(() => { opening().catch(() => {}); }, []); // so Edit opens at once

  const down = useRef<{ x: number; y: number; moved: boolean } | null>(null);
  const swipe = {
    onPointerDown: (e: React.PointerEvent) => {
      const controls = (e.target as Element).closest(".player") && !(e.target as Element).matches("video, .media-container, .trouble, .trouble p");
      down.current = controls ? null : { x: e.clientX, y: e.clientY, moved: false };
    },
    onPointerMove: (e: React.PointerEvent) => {
      const d = down.current;
      if (!d || e.pointerType !== "mouse") return;
      if (Math.hypot(e.clientX - d.x, e.clientY - d.y) > 4) d.moved = true;
      if (close && e.buttons) box.current!.scrollBy(-e.movementX, -e.movementY);
    },
    onPointerUp: (e: React.PointerEvent) => {
      const d = down.current;
      if (!d || e.pointerType === "mouse" || (visualViewport?.scale ?? 1) > 1.05) return;
      const dx = e.clientX - d.x, dy = e.clientY - d.y;
      if (Math.abs(dx) < 60 || Math.abs(dx) < 1.5 * Math.abs(dy)) return;
      const to = dx < 0 ? after : before;
      if (to >= 0) onMove(to);
    },
  };
  const toggle = (e: React.MouseEvent<HTMLImageElement>) => {
    if (down.current?.moved || (e.nativeEvent as PointerEvent).pointerType === "touch") return; // fingers pinch instead
    if (close) { setZoom(null); return; }
    // Keep the spot that was clicked under the pointer.
    const r = e.currentTarget.getBoundingClientRect(), shape = lib.r[i] / 1000;
    const w = Math.min(r.width, r.height * shape), h = w / shape;
    const part = (p: number) => Math.min(1, Math.max(0, p));
    setZoom({ id, x: part((e.clientX - r.left - (r.width - w) / 2) / w), y: part((e.clientY - r.top - (r.height - h) / 2) / h) });
  };
  const place = () => {
    const b = box.current;
    if (!b || !close) return;
    b.scrollLeft = close.x * (b.scrollWidth - b.clientWidth);
    b.scrollTop = close.y * (b.scrollHeight - b.clientHeight);
  };
  useLayoutEffect(place, [close]);

  const key = (e: KeyboardEvent) => {
    if (editing || (e.target as Element).closest(".player, video, input") || document.querySelector(".pop, [data-scope=drawer]") || e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === "ArrowRight" && after >= 0) onMove(after);
    else if (e.key === "ArrowLeft" && before >= 0) onMove(before);
    else if (e.key === "f" && !trashed) onFavourite();
    else if (e.key === "e" && !trashed) edit();
    else if (e.key === "Delete" && !trashed) onTrash();
    else if (e.key === "F2" && !trashed) document.querySelector<HTMLElement>(".side [data-part=edit-trigger]")?.click();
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
  const like = !trashed && <Button look="icon" data-liked={favourite || undefined} aria-pressed={favourite} aria-label="Favourite" title="Favourite (f)" onClick={onFavourite}><HeartStraightIcon /></Button>;
  const download = <Button asChild look="icon" aria-label="Download" title="Download"><a href={`/api/file/${id}?download=1`} download><DownloadSimpleIcon /></a></Button>;
  const bin = !trashed && <Button look="icon" aria-label="Move to trash" title="Move to trash (Delete)" onClick={onTrash}><TrashIcon /></Button>;

  const frame = !trashed && video && <Button look="icon" aria-label="Save this frame as a photo" title="Save this frame as a photo" onClick={() => {
    api.frame(id, box.current!.querySelector("video")!.currentTime).then(onSaved).then(() => say("Saved the frame as a photo"), fail);
  }}><CameraIcon /></Button>;

  return (
    <Dialog.Root open closeOnInteractOutside={false} onEscapeKeyDown={(e) => {
      const name = (e.target as Element).closest?.("[data-scope=editable][data-part=root]"); // Escape there only leaves the name
      if (name) { e.preventDefault(); name.querySelector<HTMLElement>("[data-part=cancel-trigger]")?.click(); }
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
                {!trashed && <Button look="icon" aria-label="Edit" onClick={edit}><SlidersHorizontalIcon /></Button>}
                {like}{download}{bin}
                <Button look="icon" aria-label="Details" onClick={onInfo}><InfoIcon /></Button>
              </div>
            ) : (
              <div className="top">
                <Button onClick={onClose}><ArrowLeftIcon />Library</Button>
                <strong>{dayName(lib.t[i])}</strong>
                <Button look="icon" aria-label="Details" aria-pressed={!wide} title="Show or hide details (i)" onClick={() => setWide(!wide)}><SidebarSimpleIcon /></Button>
              </div>
            )}
            <div className={close ? "look close" : "look"} ref={box} {...swipe}>
              {video
                ? <Player src={original(lib, i)} poster={thumb(lib, i)} sheet={sheet(lib, i)} download={`/api/file/${id}?download=1`} autoPlay />
                : close
                  ? <img key={`${id} close`} src={original(lib, i)} alt="" draggable={false} onLoad={place} onClick={toggle} />
                  : <img key={preview(lib, i)} src={preview(lib, i)} alt="" draggable={false} onClick={toggle} style={{ backgroundImage: `url(${thumb(lib, i)})` }}
                      onError={(e) => { const o = original(lib, i); if (!e.currentTarget.src.endsWith(o)) e.currentTarget.src = o; }} />}
            </div>
            {!phone && <>
              <div className="tools">
                <div>{like}{download}{frame}{bin}</div>
                <div>
                  <Button look="icon" aria-label="Previous" disabled={before < 0} onClick={() => onMove(before)}><CaretLeftIcon /></Button>
                  <span>{(at + 1).toLocaleString("en")} of {order.length.toLocaleString("en")}</span>
                  <Button look="icon" aria-label="Next" disabled={after < 0} onClick={() => onMove(after)}><CaretRightIcon /></Button>
                </div>
                <div>{!video && <Button look="icon" aria-label="Full screen" title="Full screen" onClick={full}><ArrowsOutIcon /></Button>}</div>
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
