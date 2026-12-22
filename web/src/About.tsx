import { useEffect, useState } from "react";
import { api, clock, dayName, dayShort, type Facts, type Item, type Library } from "./api.ts";
import { PencilSimpleIcon } from "./icons.tsx";
import { Button } from "./ui.tsx";
import { picture, rate, sizeOf } from "./facts.ts";

const read = new Map<string, Facts>(); // they only change with the file, and the server has to open it for them

/** What the server knows about a file, and a moment later what the file itself says. Null until then. */
export function useAbout(lib: Library, i: number, deep: boolean, changes = 0) {
  const id = lib.id[i], key = `${id} ${lib.v[i]}`;
  const [item, setItem] = useState<Item | null>(null);
  const [facts, setFacts] = useState<{ key: string; f: Facts } | null>(null);
  const [why, setWhy] = useState({ id: 0, error: "" });
  useEffect(() => {
    if (!id) return;
    const c = new AbortController();
    api.item(id, c.signal).then(setItem, (e) => { if (!c.signal.aborted) setWhy({ id, error: e.message }); });
    return () => c.abort();
  }, [id, changes, key]);
  useEffect(() => {
    if (!deep || read.has(key)) return;
    const c = new AbortController();
    api.facts(id, c.signal).then((f) => { if (read.size > 2000) read.clear(); read.set(key, f); setFacts({ key, f }); }, () => {});
    return () => c.abort();
  }, [id, key, deep]);
  return { why: item?.id !== id && why.id === id ? why.error : "", item: item?.id === id ? item : null, setItem, facts: read.get(key) ?? (facts?.key === key ? facts.f : null) }; // never the last file's
}

/** Size, length, codec, camera and so on. */
export function About({ lib, i, item, facts, short, onDate }: { lib: Library; i: number; item: Item | null; facts: Facts | null; short?: boolean; onDate?: () => void }) {
  const video = lib.k[i] === 2, day = short ? dayShort : dayName, size = item && sizeOf(item, facts);
  const at = item?.dated ? lib.t[i] : facts?.taken; // what someone set goes before what the file says
  const time = at ? new Date(at * 1000).toISOString().slice(11, 16) : "";
  return (
    <dl>
      {(!item || size) && <><dt>Size</dt><dd>{size || "\u00a0"}</dd></>}
      <dt>{video ? "Video" : "Photo"}</dt><dd>{item ? picture(item, facts) : "\u00a0"}</dd>
      {video && lib.d[i] > 0 && <><dt>Length</dt><dd>{clock(lib.d[i] / 10)}</dd></>}
      {video && (!facts || facts.bits > 0) && <><dt>Bitrate</dt><dd>{facts ? rate(facts.bits) : "\u00a0"}</dd></>}
      <dt>Taken</dt><dd className="taken"><span>{day(at || lib.t[i])}{time && `, ${time}`}</span>{onDate && <Button look="small icon" aria-label="Change the date" title="Change the date" onClick={onDate}><PencilSimpleIcon /></Button>}</dd>
      <dt>Folder</dt><dd>{item?.locked ? "Locked album" : lib.dirs[lib.f[i]] || "Top folder"}</dd>
      {facts?.camera && <><dt>Camera</dt><dd>{facts.camera}</dd></>}
    </dl>
  );
}

const WIDE = 272, APART = 10;

/** A card beside the picture the mouse rests on. It takes no clicks, and any key or scrolling closes it. */
export function Card({ lib, i, box, onClose }: { lib: Library; i: number; box: DOMRect; onClose: () => void }) {
  const { item, facts } = useAbout(lib, i, true);
  useEffect(() => {
    addEventListener("keydown", onClose);
    addEventListener("blur", onClose);
    return () => { removeEventListener("keydown", onClose); removeEventListener("blur", onClose); };
  }, [onClose]);
  if (!item) return null;
  const right = box.right + APART + WIDE <= innerWidth - 8, left = box.left - APART - WIDE;
  const x = right ? box.right + APART : left >= 8 ? left : innerWidth - WIDE - 24; // over a picture as wide as the window
  // It grows away from the nearer edge, so it always fits.
  const y = box.top + box.height / 2 < innerHeight / 2 ? { top: Math.max(12, box.top) } : { bottom: Math.max(12, innerHeight - box.bottom) };
  return <div className="card" role="tooltip" style={{ left: x, width: WIDE, ...y }}><strong>{item.name}</strong><About lib={lib} i={i} item={item} facts={facts} short /></div>;
}
