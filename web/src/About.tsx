import { useEffect, useRef, useState } from "react";
import { api, clock, dayName, dayShort, type Facts, type Group, type Item, type Library } from "./api.ts";
import { CheckIcon, CopyIcon, PencilSimpleIcon } from "./icons.tsx";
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

/** Whether a photo moves. Known a moment after it is opened, so that going through many of them asks for nothing. */
export function useLive(lib: Library, i: number): boolean {
  const id = lib.id[i], key = `${id} ${lib.v[i]}`, photo = lib.k[i] === 1, [, setSeen] = useState("");
  useEffect(() => {
    if (!photo || read.has(key)) return;
    const c = new AbortController(), t = setTimeout(() => {
      if (read.has(key)) { setSeen(key); return; } // the details beside it asked
      api.facts(id, c.signal).then((f) => { read.set(key, f); setSeen(key); }, () => {});
    }, 150);
    return () => { clearTimeout(t); c.abort(); };
  }, [id, key, photo]);
  return photo && !!read.get(key)?.live;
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
      <dt>Folder</dt><dd>{item?.locked ? item.dir : lib.dirs[lib.f[i]] || "Top folder"}</dd>
      {facts?.camera && <><dt>Camera</dt><dd>{facts.camera}</dd></>}
    </dl>
  );
}

const WIDE = 272, APART = 10;

/** Whether text on the card is selected. It then stays until something else is pressed. */
export const marked = () => { const s = getSelection(); return !!s && !s.isCollapsed && !!s.anchorNode?.parentElement?.closest(".card"); };

/** A card beside the picture the mouse rests on. The mouse can go onto it, to copy the name or press a tag. Keys and scrolling close it. */
export function Card({ lib, i, box, tags, onTag, onAutomatic, onStay, onLeave, onWheel, onClose }: {
  lib: Library; i: number; box: DOMRect;
  /** Whether tags belong here, which they do not in the trash and in private albums. */
  tags: boolean;
  onTag: (g: Group) => void; onAutomatic: (name: string) => void;
  /** The mouse came onto it, and left it. */
  onStay: () => void; onLeave: () => void;
  onWheel: (by: number) => void; onClose: () => void;
}) {
  const { item, facts } = useAbout(lib, i, true);
  const card = useRef<HTMLDivElement>(null), name = useRef<HTMLElement>(null);
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    const key = (e: KeyboardEvent) => { // Ctrl+C is for the name
      if (["Control", "Meta", "Shift"].includes(e.key) || (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "c") return;
      onClose();
    };
    const press = (e: PointerEvent) => { if (!card.current?.contains(e.target as Node)) onClose(); };
    addEventListener("keydown", key);
    addEventListener("pointerdown", press);
    addEventListener("blur", onClose);
    return () => { removeEventListener("keydown", key); removeEventListener("pointerdown", press); removeEventListener("blur", onClose); };
  }, [onClose]);
  const away = (e: React.PointerEvent) => { // selecting the name may take the mouse off the card
    if (e.buttons) addEventListener("pointerup", () => { if (!card.current?.matches(":hover")) onLeave(); }, { once: true });
    else onLeave();
  };
  const copy = async () => {
    getSelection()?.selectAllChildren(name.current!);
    try { await navigator.clipboard.writeText(item!.name); } catch { if (!document.execCommand("copy")) return; } // browsers offer the first on https only
    getSelection()?.removeAllRanges();
    setCopied(true);
  };
  if (!item) return null;
  const right = box.right + APART + WIDE <= innerWidth - 8, left = box.left - APART - WIDE;
  const x = right ? box.right + APART : left >= 8 ? left : innerWidth - WIDE - 24; // over a picture as wide as the window
  // It grows away from the nearer edge, so it always fits.
  const y = box.top + box.height / 2 < innerHeight / 2 ? { top: Math.max(12, box.top) } : { bottom: Math.max(12, innerHeight - box.bottom) };
  return (
    <div className="card" role="group" aria-label={`Details of ${item.name}`} ref={card} style={{ left: x, width: WIDE, ...y }} onPointerEnter={onStay} onPointerLeave={away} onWheel={(e) => { const t = (e.target as Element).closest(".tags"); if (!t || t.scrollHeight <= t.clientHeight) onWheel(e.deltaY); }}>
      <header>
        <strong ref={name}>{item.name}</strong>
        <Button look="small icon" aria-label={copied ? "Copied" : "Copy the name"} title={copied ? "Copied" : "Copy the name"} onClick={() => void copy()}>{copied ? <CheckIcon /> : <CopyIcon />}</Button>
      </header>
      {item.note && <p className="said">{item.note}</p>}
      <About lib={lib} i={i} item={item} facts={facts} short />
      {tags && item.automatic.length + item.tags.length > 0 && <div className="tags">
        {item.automatic.map((t) => <span className="chip" key={t}><button title="Automatic tag" onClick={() => onAutomatic(t)}>{t}</button></span>)}
        {item.tags.map((g) => <span className="chip" key={g.id}><button title={`Show everything tagged ${g.name}`} onClick={() => onTag(g)}>{g.name}</button></span>)}
      </div>}
    </div>
  );
}
