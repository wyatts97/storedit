import { Dialog } from "@ark-ui/react/dialog";
import { CaretLeftIcon, XIcon } from "./icons.tsx";
import { useEffect, useRef, useState, type CSSProperties } from "react";
import { api, bytes, dayShort, files, thumb, type Library, type Trial } from "./api.ts";
import { useAction } from "./forms.tsx";
import { follow } from "./jobs.ts";
import { Button } from "./ui.tsx";

const time = (s: number) => (s < 90 ? "about a minute" : s < 5400 ? `about ${Math.round(s / 60)} minutes` : `about ${Math.round(s / 3600)} hours`);
const less = (t: Trial) => Math.round(100 * (1 - t.after! / t.size));

/** Finds out what compressing some files would save, one after the other for as long as this is open, and starts it. */
export default function Compress({ ids, lib, onStarted, onClose }: { ids: number[]; lib: Library; onStarted: () => void; onClose: () => void }) {
  const [l, setL] = useState(ids);
  const [found, setFound] = useState<ReadonlyMap<number, Trial>>(new Map());
  const [seeing, setSeeing] = useState(0);
  const { busy, run, error } = useAction();
  const left = useRef(new Set(ids)); // those taken off the list need no trial
  useEffect(() => {
    const c = new AbortController();
    void (async () => {
      for (const id of ids) {
        if (!left.current.has(id)) continue;
        let t: Trial;
        try { t = await api.tryCompress(id, c.signal); } catch (e) { t = { name: "", size: 0, why: (e as Error).message }; }
        if (c.signal.aborted) return;
        setFound((m) => new Map(m).set(id, t));
      }
    })();
    return () => c.abort();
  }, [ids]);
  const good = l.filter((id) => found.get(id)?.after), done = l.filter((id) => found.has(id)).length;
  const saved = good.reduce((n, id) => n + found.get(id)!.size - found.get(id)!.after!, 0), takes = good.reduce((n, id) => n + (found.get(id)!.seconds ?? 0), 0);
  const videos = ids.some((id) => lib.k[lib.id.indexOf(id)] === 2);
  const start = () => void run(() => api.compress(good.map((id) => ({ id, quality: found.get(id)!.quality })))).then((ok) => { if (ok) { follow(); onStarted(); onClose(); } });
  const drop = (id: number) => { left.current.delete(id); setL((l) => l.filter((x) => x !== id)); };

  const seen = found.get(seeing);
  if (seen?.picture) {
    return (
      <>
        <Dialog.Title>{seen.name}</Dialog.Title>
        <Dialog.Description>{bytes(seen.size)} before, about {bytes(seen.after!)} after. Drag across the picture to compare.</Dialog.Description>
        <div className="body"><Beside picture={seen.picture} /></div>
        <div className="foot"><Button look="soft" onClick={() => setSeeing(0)}><CaretLeftIcon />Back</Button></div>
      </>
    );
  }
  return (
    <>
      <Dialog.Title>Compress {files(l.length)}</Dialog.Title>
      <Dialog.Description>Smaller files with no difference you can see. The originals stay in the trash for 30 days, and their space is free after that.</Dialog.Description>
      <div className="body stack">
        <ul className="shrinks">
          {l.map((id) => {
            const i = lib.id.indexOf(id), t = found.get(id), next = !t && l.find((x) => !found.has(x)) === id;
            return (
              <li key={id} data-off={t?.why ? "" : undefined}>
                {i >= 0 && <img src={thumb(lib, i)} alt="" loading="lazy" />}
                <span>
                  <strong>{t?.name || (i >= 0 ? dayShort(lib.t[i]) : "")}</strong>
                  <small>{!t ? (next ? "Checking…" : "Waiting") : t.why ?? <>{bytes(t.size)} → {bytes(t.after!)} <b>{less(t)}% smaller</b></>}</small>
                </span>
                {t?.picture && <Button look="small soft" aria-label={`Compare ${t.name} before and after`} onClick={() => setSeeing(id)}>Compare</Button>}
                {l.length > 1 && <Button look="small icon" aria-label={`Leave out ${t?.name || "this file"}`} title="Leave out" onClick={() => drop(id)}><XIcon /></Button>}
              </li>
            );
          })}
        </ul>
        {videos && <p className="hint">Videos become HEVC, as iPhones record. Some older devices and browsers cannot play it.</p>}
        {error}
      </div>
      <div className="foot shrink-foot">
        <p role="status">{good.length > 0 && <b>Saves about {bytes(saved)}</b>}{done < l.length ? `Checked ${done} of ${l.length}` : good.length ? `Takes ${time(takes)}` : "Nothing to save here"}</p>
        {good.length > 0 || done < l.length ? <Button look="solid" busy={busy} disabled={!good.length} onClick={start}>Compress{good.length > 0 && l.length > 1 && ` ${files(good.length)}`}</Button> : <Button look="soft" onClick={onClose}>Close</Button>}
      </div>
    </>
  );
}

/** One piece of a video before and after, with a line between them that can be dragged. */
function Beside({ picture }: { picture: string }) {
  const [at, setAt] = useState(50);
  const [shape, setShape] = useState(4 / 3);
  const src = `data:image/jpeg;base64,${picture}`;
  return (
    <div className="beside" style={{ "--at": `${at}%`, "--shape": shape, aspectRatio: shape } as CSSProperties}>
      <img src={src} alt="Before on the left, after on the right" onLoad={(e) => setShape(e.currentTarget.naturalWidth / 2 / e.currentTarget.naturalHeight)} />
      <img src={src} alt="" />
      <span>Before</span><span>After</span>
      <input type="range" min={0} max={100} value={at} aria-label="Where before ends and after begins" onChange={(e) => setAt(Number(e.target.value))} />
    </div>
  );
}
