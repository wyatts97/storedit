import { Tabs } from "@ark-ui/react/tabs";
import { ImagesIcon, MusicIcon, PauseIcon, PlayIcon, PlusIcon, SearchIcon, Trash2Icon, TypeIcon, UploadIcon } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as Press } from "react";
import { api, clock, type Group, type Library } from "../api.ts";
import { Choice } from "../Choice.tsx";
import { useRoom } from "../edit/parts.tsx";
import { onReady } from "../jobs.ts";
import { Switch } from "../Switch.tsx";
import { Button, fail, say } from "../ui.tsx";
import { ACCEPT, add, onArrival, SOUNDS, useUploads } from "../uploads.ts";
import { id as newID, type Clip, type Words } from "./project.ts";
import { styles, type Medium } from "./state.ts";

/** Something on its way to the timeline. */
export interface Carried { clip: Clip; image?: string; file?: number; words?: Words }
interface Props { fps: number; onCarry: (e: Press, c: Carried) => void; onAdd: (c: Carried) => void }

/** What can be put on the timeline. */
export default function Shelf(p: Props) {
  const [lib, setLib] = useState<Library | null>(null), [sounds, setSounds] = useState<Medium[] | null>(null);
  const load = useCallback(() => {
    api.library().then(setLib, fail);
    api.sounds().then(setSounds, fail);
  }, []);
  useEffect(() => { load(); onArrival(load); onReady(load); }, [load]);
  return (
    <Tabs.Root className="shelf" defaultValue="files" lazyMount>
      <Tabs.List aria-label="Add to the timeline">
        <Tabs.Trigger value="files"><ImagesIcon />Library</Tabs.Trigger>
        <Tabs.Trigger value="sounds"><MusicIcon />Music</Tabs.Trigger>
        <Tabs.Trigger value="words"><TypeIcon />Text</Tabs.Trigger>
      </Tabs.List>
      <Tabs.Content value="files"><Files lib={lib} onCarry={(e, f) => p.onCarry(e, carried(f, p.fps))} onAdd={(f) => p.onAdd(carried(f, p.fps))} /></Tabs.Content>
      <Tabs.Content value="sounds"><Sounds list={sounds} onChange={load} {...p} /></Tabs.Content>
      <Tabs.Content value="words"><Texts onCarry={(e, w) => p.onCarry(e, said(w, p.fps))} onAdd={(w) => p.onAdd(said(w, p.fps))} /></Tabs.Content>
    </Tabs.Root>
  );
}

/** A library file picked to use. */
export interface Found { file: number; image: string; video: boolean; ratio: number; seconds: number }
const carried = (f: Found, fps: number): Carried => ({ file: f.file, image: f.image, clip: { id: newID(), kind: f.video ? "video" : "photo", file: f.file, name: f.video ? "Video" : "Photo", at: 0, len: Math.max(1, Math.round((f.video ? f.seconds || 5 : 4) * fps)), w: Math.round(1000 * f.ratio), h: 1000 } });
const said = ([name, words]: [string, Words], fps: number): Carried => ({ words, clip: { id: newID(), kind: "text", name, words, at: 0, len: 4 * fps } });

export function Upload({ accept, children }: { accept: string; children: string }) {
  const input = useRef<HTMLInputElement>(null), u = useUploads();
  return (
    <>
      <Button look="soft small" busy={u?.active} onClick={() => input.current!.click()}>{!u?.active && <UploadIcon />}{u?.active ? `${Math.round((100 * u.sent) / Math.max(1, u.bytes))}%` : children}</Button>
      <input ref={input} type="file" multiple hidden accept={accept} onChange={(e) => { add([...e.target.files!], ""); e.target.value = ""; }} />
      {!u?.active && !!u?.failed.length && <p className="hint error">{u.failed[0].name}: {u.failed[0].error}</p>}
    </>
  );
}

const ACROSS = 3, SPACE = 6;
interface FilesProps { lib: Library | null; onCarry: (e: Press, f: Found) => void; onAdd: (f: Found) => void; /** Only photos, without the choice of kind. */ photos?: boolean }
/** The library, to search and pick from. */
export function Files({ lib, onCarry, onAdd, photos }: FilesProps) {
  const [kind, setKind] = useState(photos ? "1" : "0"), [album, setAlbum] = useState("0"), [query, setQuery] = useState("");
  const [albums, setAlbums] = useState<Group[]>([]), [members, setMembers] = useState<Set<number> | null>(null), [hits, setHits] = useState<Set<number> | null>(null);
  const box = useRef<HTMLDivElement>(null), [w, h] = useRoom(box), [top, setTop] = useState(0);
  useEffect(() => { api.groups("albums").then(setAlbums, () => {}); }, []);
  useEffect(() => {
    setMembers(null);
    if (album === "0") return;
    const c = new AbortController();
    api.members("albums", Number(album), c.signal).then((l) => setMembers(new Set(l)), () => {});
    return () => c.abort();
  }, [album]);
  useEffect(() => {
    const q = query.trim();
    if (!q) { setHits(null); return; }
    const c = new AbortController(), t = setTimeout(() => api.search(q, c.signal).then((l) => setHits(new Set(l)), () => {}), 80);
    return () => { clearTimeout(t); c.abort(); };
  }, [query]);
  const order = useMemo(() => {
    const out: number[] = [], only = Number(kind);
    if (lib && (album === "0" || members)) for (let i = 0; i < lib.id.length; i++) if ((!only || lib.k[i] === only) && (!members || members.has(lib.id[i])) && (!hits || hits.has(lib.id[i]))) out.push(i);
    return out;
  }, [lib, kind, album, members, hits]);
  useEffect(() => { box.current!.scrollTop = 0; }, [kind, album, hits]);

  const tile = Math.max(10, (w - SPACE * (ACROSS - 1)) / ACROSS), row = tile + SPACE, first = Math.max(0, Math.floor(top / row) - 2), last = Math.ceil((top + h) / row) + 2;
  return (
    <>
      <div className="seek">
        <label className="input"><SearchIcon /><input type="search" placeholder="Search" aria-label="Search the library" value={query} onChange={(e) => setQuery(e.target.value)} /></label>
        <Upload accept={ACCEPT}>Upload</Upload>
      </div>
      {!photos && <Switch label="Kind" value={kind} items={[["0", "All"], ["2", "Videos"], ["1", "Photos"]]} onChange={setKind} />}
      {albums.length > 0 && <Choice label="" value={album} items={[["0", "All albums"], ...albums.map((a): [string, string] => [`${a.id}`, a.name])]} onChange={setAlbum} />}
      <div className="files" ref={box} onScroll={(e) => { const t = e.currentTarget.scrollTop; if (Math.abs(t - top) > row) setTop(t); }}>
        <div style={{ height: Math.ceil(order.length / ACROSS) * row }}>
          {lib && w > 0 && order.slice(first * ACROSS, last * ACROSS).map((i, n) => {
            const k = n + first * ACROSS, file = lib.id[i], video = lib.k[i] === 2, image = `/api/thumb/${file}?v=${lib.v[i]}`, r = lib.r[i] / 1000;
            const make = (): Found => ({ file, image, video, ratio: r, seconds: lib.d[i] / 10 });
            return (
              <div key={file} className="asset" style={{ left: (k % ACROSS) * (tile + SPACE), top: Math.floor(k / ACROSS) * row, width: tile, height: tile }} onPointerDown={(e) => onCarry(e, make())} onDoubleClick={() => onAdd(make())}>
                <img src={image} alt="" draggable={false} decoding="async" onError={(e) => { e.currentTarget.hidden = true; }} />
                {video && <span>{clock(lib.d[i] / 10)}</span>}
                <button aria-label={`Add this ${video ? "video" : "photo"}`} title={photos ? "Add to the design" : "Add to the timeline"} onPointerDown={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()} onClick={() => onAdd(make())}><PlusIcon /></button>
              </div>
            );
          })}
        </div>
        {lib && !order.length && <p className="hint">{query || album !== "0" || (kind !== "0" && !photos) ? "Nothing matches" : photos ? "There are no photos in your library yet. Upload one to begin." : "Your library is empty. Upload a video or photo to begin."}</p>}
      </div>
    </>
  );
}

function Sounds({ list, onChange, fps, onCarry, onAdd }: Props & { list: Medium[] | null; onChange: () => void }) {
  const [playing, setPlaying] = useState(0), [query, setQuery] = useState("");
  const audio = useRef<HTMLAudioElement>(null);
  const listen = (id: number) => {
    const a = audio.current!;
    if (playing === id) { a.pause(); setPlaying(0); return; }
    a.src = `/api/studio/file/${id}`;
    a.play().then(() => setPlaying(id), () => {});
  };
  const bin = (m: Medium) => void api.trash([m.id]).then(() => { onChange(); say({ title: `${m.name} was removed`, action: { label: "Undo", onClick: () => void api.restore([m.id]).then(onChange, fail) } }); }, fail);
  const l = (list ?? []).filter((m) => m.name.toLowerCase().includes(query.trim().toLowerCase()));
  return (
    <>
      <div className="seek">
        <label className="input"><SearchIcon /><input type="search" placeholder="Search" aria-label="Search music" value={query} onChange={(e) => setQuery(e.target.value)} /></label>
        <Upload accept={SOUNDS}>Upload</Upload>
      </div>
      <audio ref={audio} onEnded={() => setPlaying(0)} />
      <div className="sounds">
        {l.map((m) => {
          const make = (): Carried => ({ file: m.id, clip: { id: newID(), kind: "sound", file: m.id, name: m.name, at: 0, len: Math.max(1, Math.round((m.seconds || 60) * fps)) } });
          return (
            <div key={m.id} className="sound" onPointerDown={(e) => onCarry(e, make())} onDoubleClick={() => onAdd(make())}>
              <Button look="small icon" aria-label={playing === m.id ? `Stop ${m.name}` : `Listen to ${m.name}`} onPointerDown={(e) => e.stopPropagation()} onClick={() => listen(m.id)}>{playing === m.id ? <PauseIcon /> : <PlayIcon />}</Button>
              <span><b>{m.name.replace(/\.[^.]+$/, "")}</b>{m.seconds > 0 && <small>{clock(m.seconds)}</small>}</span>
              {m.uploaded && <Button look="small icon quiet" aria-label={`Remove ${m.name}`} title="Move to the trash" onPointerDown={(e) => e.stopPropagation()} onClick={() => bin(m)}><Trash2Icon /></Button>}
              <Button look="small icon" aria-label={`Add ${m.name}`} title="Add to the timeline" onPointerDown={(e) => e.stopPropagation()} onClick={() => onAdd(make())}><PlusIcon /></Button>
            </div>
          );
        })}
        {list && !l.length && <p className="hint">{query ? "Nothing matches" : "Upload music or other sounds to use them here. They stay out of your photo library."}</p>}
      </div>
    </>
  );
}

/** Looks for words to begin with. */
export function Texts({ onCarry, onAdd, where = "timeline" }: { onCarry: (e: Press, w: [string, Words]) => void; onAdd: (w: [string, Words]) => void; where?: string }) {
  return (
    <div className="texts">
      {styles.map(([name, words]) => {
        const make = (): [string, Words] => [name, words];
        return (
          <div key={name} className="text" onPointerDown={(e) => onCarry(e, make())} onDoubleClick={() => onAdd(make())}>
            <span style={{
              fontFamily: `"${words.font}"`, fontWeight: words.weight, color: words.colour,
              ...(words.box && { background: words.box, padding: "2px 12px", borderRadius: 6 }), ...(words.outline && { WebkitTextStroke: `4px ${words.outline}`, paintOrder: "stroke fill" }), ...(words.shadow && { textShadow: "0 1px 5px #000" }),
            }}>{name}</span>
            <Button look="small icon" aria-label={`Add ${name}`} title={`Add to the ${where}`} onPointerDown={(e) => e.stopPropagation()} onClick={() => onAdd(make())}><PlusIcon /></Button>
          </div>
        );
      })}
    </div>
  );
}
