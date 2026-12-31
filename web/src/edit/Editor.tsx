import { useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { api, type Item, type Library } from "../api.ts";
import { follow } from "../jobs.ts";
import { Switch } from "../Switch.tsx";
import { fail, say } from "../ui.tsx";
import { Cropper, CropPanel } from "./Crop.tsx";
import { Before, LightPanel, sampled } from "./Light.tsx";
import { painter, type Painter } from "./paint.ts";
import { Zoomer } from "../zoom.tsx";
import { Frame, useCloser, useEdits, useRoom } from "./parts.tsx";
import { LOOK, tidy, turned, type Box, type Recipe } from "./recipe.ts";
import { VideoEditor } from "./Video.tsx";

export interface EditorProps {
  lib: Library;
  i: number;
  leaving: RefObject<(() => boolean) | null>;
  /** Back to looking at the file. */
  onClose: () => void;
  /** Fetches the library again; done when the new picture can be shown. */
  onSaved: () => Promise<unknown>;
}

/** Changes one photo or video. What is saved is the list of changes, never the file. */
export default function Editor(p: EditorProps) {
  const id = p.lib.id[p.i];
  const [item, setItem] = useState<Item | null>(null);
  useEffect(() => {
    const c = new AbortController();
    api.item(id, c.signal).then((x) => { if (x.editable) setItem(x); else { say("This file cannot be edited"); p.onClose(); } }, (e) => { if (!c.signal.aborted) { fail(e); p.onClose(); } });
    return () => c.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);
  if (!item) return <div className="look"><span className="spin" role="status" aria-label="Opening the editor" /></div>;
  const save = async (r: Recipe) => {
    try {
      const was = item.edit, done = await api.edit(id, r);
      if (done.job) {
        follow();
        say("Making the new version. You can go on meanwhile.");
      } else {
        await p.onSaved();
        say({ title: "Saved", action: { label: "Undo", onClick: () => void api.choose([{ file: id, edit: was }]).then(p.onSaved, fail) } });
      }
      p.onClose();
    } catch (e) { fail(e); }
  };
  const copy = async (r: Recipe) => {
    try {
      const done = await api.copy(id, r);
      if (done.job) { follow(); say("Making the copy. You can go on meanwhile."); } else { await p.onSaved(); say("Saved as a new file"); }
      p.onClose();
    } catch (e) { fail(e); }
  };
  const both = { item, leaving: p.leaving, onClose: p.onClose, onSave: save, onCopy: copy };
  return item.kind === 2 ? <VideoEditor {...both} v={p.lib.v[p.i]} /> : <PhotoEditor {...both} v={p.lib.v[p.i]} />;
}

export interface KindProps { item: Item; leaving: EditorProps["leaving"]; onClose: () => void; onSave: (r: Recipe) => Promise<void>; onCopy: (r: Recipe) => Promise<void> }

/** The original for looking at it from close by, upright, and no larger than a phone or a graphics card can take. */
async function sharp(id: number): Promise<HTMLCanvasElement> {
  const m = new Image();
  m.src = `/api/file/${id}?original`;
  await m.decode();
  const most = matchMedia("(pointer: coarse)").matches ? 16e6 : 40e6, w = m.naturalWidth, h = m.naturalHeight;
  const k = Math.min(1, Math.sqrt(most / (w * h)), 8192 / Math.max(w, h)), c = document.createElement("canvas");
  c.width = Math.round(w * k);
  c.height = Math.round(h * k);
  c.getContext("2d")!.drawImage(m, 0, 0, c.width, c.height);
  return c;
}

const tabs: [string, string][] = [["adjust", "Adjust"], ["filters", "Filters"], ["crop", "Crop"]];
const whole: Box = [0, 0, 1, 1];

/** The size of a box this wide for its height that fits the room. */
export function within(shape: number, [w, h]: [number, number], edge = 0): [number, number] {
  const rw = Math.max(1, w - 2 * edge), rh = Math.max(1, h - 2 * edge);
  return rw / rh > shape ? [rh * shape, rh] : [rw, rw / shape];
}

function PhotoEditor({ item, v, leaving, onClose, onSave, onCopy }: KindProps & { v: number }) {
  const edits = useEdits(item.recipe), { r, set } = edits;
  const [tab, setTab] = useState("adjust");
  const [lock, setLock] = useState(0);
  const [plain, setPlain] = useState(false);
  const [photo, setPhoto] = useState<HTMLImageElement | null>(null);
  const stage = useRef<HTMLDivElement>(null), canvas = useRef<HTMLCanvasElement>(null), paint = useRef<Painter | null>(null);
  const room = useRoom(stage);

  useEffect(() => {
    const m = new Image();
    // Without an edit this is the picture already on screen, so it is there at once.
    m.src = item.edit ? `/api/preview/${item.id}?original&v=${v}` : `/api/preview/${item.id}?v=${v}`;
    let here = true;
    m.decode().then(() => { if (here) setPhoto(m); }, () => { if (here) fail(new Error("This photo could not be opened.")); });
    return () => { here = false; };
  }, [item.id, item.edit, v]);
  useLayoutEffect(() => { // before the first drawing below
    if (!photo) return;
    try { paint.current = painter(canvas.current!, photo, photo.naturalWidth, photo.naturalHeight); } catch (e) { fail(e); onClose(); }
    return () => { paint.current?.close(); paint.current = null; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [photo]);

  const w = item.original.w, h = item.original.h, cropping = tab === "crop";
  const [tw, th] = turned(r, w, h), view = cropping ? whole : (r.crop ?? whole);
  const [cw, ch] = within((view[2] * tw) / (view[3] * th), room, cropping ? 26 : 0);
  const close = useCloser(stage, `${cropping} ${r.turn}`, [cw, ch], view), near = close.zoom.z > 1;
  const [, setFine] = useState(false);
  useEffect(() => {
    if (!near || !photo || Math.max(w, h) <= photo.naturalWidth && Math.max(w, h) <= photo.naturalHeight) return;
    let here = true;
    // Without it, say for a kind of photo that this browser cannot show, the smaller one does.
    sharp(item.id).then((c) => { if (here && paint.current) { paint.current.load(c); setFine(true); } c.width = 0; }, () => {});
    return () => { here = false; };
  }, [near, photo, item.id, w, h]);
  useLayoutEffect(() => {
    const draw = () => paint.current?.draw(r, close.view, ...close.pixels, plain);
    const t = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(t);
  });

  const { crop, turn, tilt, flip } = r;
  const sample = useMemo(() => photo && sampled(photo, { crop, turn, tilt, flip }, w, h), [photo, crop, turn, tilt, flip, w, h]);

  const coloured = LOOK.some((k) => r[k]);
  const side = (
    <>
      <Switch label="Tools" value={tab} onChange={setTab} items={tabs} />
      <div className="panel">
        {!cropping && <LightPanel tab={tab} sample={sample} edits={edits} />}
        {cropping && <CropPanel r={r} w={w} h={h} lock={lock} onLock={setLock} onChange={(x) => set(x, "crop")} />}
      </div>
    </>
  );
  return (
    <Frame edits={edits} name={item.name} leaving={leaving} onClose={onClose} onSave={() => onSave(tidy(r))} onCopy={() => onCopy(tidy(r))} side={side}
      stage={
        <div className="look" ref={stage}>
          {!photo && <span className="spin" role="status" aria-label="Opening the photo" />}
          <div className="picture" style={close.box}>
            <canvas ref={canvas} style={close.seen} role="img" aria-label={item.name} />
            {cropping && photo && <Cropper r={r} w={w} h={h} lock={lock} onChange={(x) => set(x, "crop")} near={close.zoom.z} letGo={close.letGo} />}
          </div>
        </div>
      }
      tools={<>
        <div><Zoomer zoom={close.zoom} /></div>
        <div>
          <Before disabled={!coloured} onHold={setPlain} />
        </div>
      </>} />
  );
}
