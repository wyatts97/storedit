import { Checkbox } from "@ark-ui/react/checkbox";
import { Dialog } from "@ark-ui/react/dialog";
import { CheckIcon, XIcon } from "./icons.tsx";
import { useEffect, useState } from "react";
import { api, bytes, files, placeOf, type Conversion, type Item, type Library, type Rule, type Status, type Want } from "./api.ts";
import { Choice } from "./Choice.tsx";
import { TextField } from "./fields.tsx";
import { useAction } from "./forms.tsx";
import { follow } from "./jobs.ts";
import { Switch } from "./Switch.tsx";
import { Button, say } from "./ui.tsx";

const MB = 1e6;
const formats = {
  h264: ["MP4, H.264", "Plays everywhere."],
  hevc: ["MP4, HEVC", "Smaller. Needs a recent device."],
  av1: ["MP4, AV1", "Smallest and slowest. Needs a recent device."],
  same: ["MP4, same picture", "Fast and lossless."],
  gif: ["GIF", "Up to 60 seconds, no sound."],
} as const;
const levels: [string, string][] = [["1", "High"], ["2", "Good"], ["3", "Small file"]];

/** What to make of a video. */
function VideoWish({ value, onChange, short }: { value: Want; onChange: (w: Want) => void; short: number }) {
  const [own, setOwn] = useState(!!value.fit && ![20, 50, 100].includes(value.fit / MB));
  const sdr = value.format === "sdr", format = value.format as keyof typeof formats, mb = value.fit ? value.fit / MB : 0;
  const size = (list: number[]) => <Choice label="Size" value={String(value.side ?? 0)} items={[["0", "As it is"], ...list.filter((n) => n < short).map((n): [string, string] => [String(n), n === 2160 ? "4K" : `${n}p`])]} onChange={(v) => onChange({ ...value, side: Number(v) || undefined })} />;
  const sides = (format === "gif" ? [240, 360, 480, 720] : [2160, 1440, 1080, 720, 480]);
  return (
    <div className="stack">
      <Switch label="Make it" value={value.fit !== undefined ? "fit" : sdr ? "sdr" : "format"} items={[["fit", "Fit a size"], ["format", "Format"], ["sdr", "HDR to SDR"]]}
        onChange={(v) => { setOwn(false); onChange(v === "fit" ? { format: "h264", fit: 20 * MB } : v === "sdr" ? { format: "sdr" } : { format: "h264", level: 2 }); }} />
      {value.fit !== undefined ? <>
        <div className="shapes" role="group" aria-label="Largest size">
          {[20, 50, 100].map((n) => <Button key={n} look="soft" aria-pressed={!own && mb === n} onClick={() => { setOwn(false); onChange({ ...value, fit: n * MB }); }}>{n} MB</Button>)}
          <Button look="soft" aria-pressed={own} onClick={() => setOwn(true)}>Other</Button>
        </div>
        {own && <TextField label="Largest size in MB" type="number" inputMode="decimal" min={1} max={100000} step="any" required autoFocus defaultValue={mb} onChange={(e) => onChange({ ...value, fit: Math.round(Number(e.target.value) * MB) })} />}
        {!own && (mb === 20 || mb === 50) && <p className="hint">{mb === 20 ? "Discord's free limit" : "Discord Nitro Basic's limit"}</p>}
      </> : sdr ? <>
        {size([2160, 1440, 1080, 720])}
        <p className="hint">Makes HDR look right on every screen. MP4, H.264, high quality. A 4K video takes long; a smaller size is much faster.</p>
      </> : <>
        <Choice label="Format" value={format} items={Object.entries(formats).map(([k, v]) => [k, v[0]])} onChange={(f) => onChange(f === "same" ? { format: f } : { format: f, level: 2, side: f === "gif" ? 360 : undefined })} />
        {format !== "same" && (
          <div className="two">
            {size(sides)}
            {format !== "gif" && <Choice label="Quality" value={String(value.level)} items={levels} onChange={(v) => onChange({ ...value, level: Number(v) })} />}
          </div>
        )}
        <p className="hint">{formats[format][1]}</p>
      </>}
    </div>
  );
}

/** What to make of a photo. */
function PhotoWish({ value, onChange, long }: { value: Want; onChange: (w: Want) => void; long: number }) {
  return (
    <div className="stack">
      <Choice label="Format" value={value.format} items={[["jpeg", "JPEG"], ["webp", "WebP"], ["png", "PNG"]]} onChange={(format) => onChange({ ...value, format, level: format === "png" ? undefined : value.level ?? 2 })} />
      <div className="two">
        <Choice label="Size" value={String(value.side ?? 0)} items={[["0", "As it is"], ...[4000, 2000, 1000, 500].filter((n) => n < long).map((n): [string, string] => [String(n), `${n} pixels`])]} onChange={(v) => onChange({ ...value, side: Number(v) || undefined })} />
        {value.format !== "png" && <Choice label="Quality" value={String(value.level ?? 2)} items={levels} onChange={(v) => onChange({ ...value, level: Number(v) })} />}
      </div>
      <p className="hint">{{ jpeg: "Opens everywhere.", webp: "Smaller than JPEG.", png: "Lossless, and large." }[value.format]}</p>
    </div>
  );
}

export default function Convert({ ids, lib, status, onClose }: { ids: number[]; lib: Library; status: Status | null; onClose: () => void }) {
  const kinds = ids.map((id) => lib.k[placeOf(lib, id)]), videos = kinds.filter((k) => k === 2).length, photos = ids.length - videos;
  const can = status?.convert ?? true, one = ids.length === 1;
  const [video, setVideo] = useState<Want>({ format: "h264", fit: 20 * MB });
  const [photo, setPhoto] = useState<Want>({ format: "jpeg", level: 2 });
  const [item, setItem] = useState<Item | null>(null);
  const { busy, run, error } = useAction();
  useEffect(() => { if (one) api.item(ids[0]).then(setItem, () => {}); }, [one, ids]);
  const w = item?.w || Infinity, h = item?.h || Infinity;
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    void run(() => api.convert(ids, { ...(videos && can ? { video } : {}), ...(photos ? { photo } : {}) })).then((ok) => { if (ok) { follow(); onClose(); } });
  };
  return (
    <form onSubmit={submit}>
      <Dialog.Title>Convert {one ? (videos ? "video" : "photo") : files(ids.length)}</Dialog.Title>
      <Dialog.Description>{item ? [item.edit ? "" : bytes(item.size), item.w ? `${item.w} × ${item.h}` : ""].filter(Boolean).join(", ") + ". " : ""}Makes {one ? "a copy" : "copies"}.</Dialog.Description>
      <div className="body stack">
        {videos > 0 && (!can ? <p className="error">Videos need ffmpeg on the server.</p> : <>
          {photos > 0 && <h2>Videos</h2>}
          <VideoWish value={video} onChange={setVideo} short={Math.min(w, h)} />
        </>)}
        {photos > 0 && <>
          {videos > 0 && <h2>Photos</h2>}
          <PhotoWish value={photo} onChange={setPhoto} long={Math.max(w === Infinity ? 0 : w, h === Infinity ? 0 : h) || Infinity} />
        </>}
        {error}
        <Button type="submit" look="solid" busy={busy} disabled={!can && !photos}>Convert</Button>
      </div>
    </form>
  );
}

const words = (w: Want) => w.fit ? `fits ${bytes(w.fit)}` : [
  w.format === "sdr" ? "HDR to SDR" : formats[w.format as keyof typeof formats]?.[0] ?? w.format.toUpperCase().replace("WEBP", "WebP"),
  w.side ? (w.format in formats || w.format === "sdr" ? `${w.side}p` : `${w.side} pixels`) : "", ["", "high quality", "good quality", "small file"][w.level ?? 0]].filter(Boolean).join(", ");
const said = (c: Conversion) => words((c.video ?? c.photo)!) + (c.album ? `, in ${c.album}` : "");

/** Copies that are made without asking. */
export function Rules({ status }: { status: Status | null }) {
  const [l, setL] = useState<Rule[]>([]);
  const [adding, setAdding] = useState(false);
  const [kind, setKind] = useState("2");
  const [video, setVideo] = useState<Want>({ format: "h264", fit: 100 * MB });
  const [photo, setPhoto] = useState<Want>({ format: "jpeg", level: 2, side: 4000 });
  const { busy, run, error } = useAction();
  const load = () => api.rules().then(setL);
  useEffect(() => { void run(load); /* once */ }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const submit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    void run(async () => {
      await api.addRule({ over: Math.round(Number(f.get("over")) * MB), existing: f.get("existing") === "on", album: String(f.get("album")).trim(), ...(kind === "2" ? { video } : { photo }) });
      setAdding(false);
      follow();
      await load();
    });
  };
  return (
    <>
      {l.length > 0 && (
        <ul className="people rules">
          {l.map((r) => (
            <li key={r.id}>
              <span>{r.kind === 2 ? "Videos" : "Photos"} over {bytes(r.over)}<small>Copy: {said(r.make)}</small></span>
              <Button look="small icon" aria-label="Remove this rule" onClick={() => void run(async () => { await api.removeRule(r.id); follow(); await load(); say("Rule removed. Its copies stay."); })}><XIcon /></Button>
            </li>
          ))}
        </ul>
      )}
      {!adding ? <>{error}<Button look="soft" disabled={!status?.convert} onClick={() => setAdding(true)}>Add a rule</Button></> : (
        <form className="stack rule" onSubmit={submit}>
          <Switch label="Files" value={kind} onChange={setKind} items={[["2", "Videos"], ["1", "Photos"]]} />
          <TextField key={kind} label="Larger than, in MB" name="over" type="number" inputMode="decimal" min={0} max={1000000} step="any" required defaultValue={kind === "2" ? 500 : 10} />
          {kind === "2" ? <VideoWish value={video} onChange={setVideo} short={Infinity} /> : <PhotoWish value={photo} onChange={setPhoto} long={Infinity} />}
          <TextField label="Put the copies in an album" name="album" maxLength={80} placeholder="No album" autoComplete="off" />
          <Checkbox.Root name="existing">
            <Checkbox.Control><Checkbox.Indicator><CheckIcon /></Checkbox.Indicator></Checkbox.Control>
            <Checkbox.Label>Include files already here</Checkbox.Label>
            <Checkbox.HiddenInput />
          </Checkbox.Root>
          {error}
          <div className="row2"><Button onClick={() => setAdding(false)}>Cancel</Button><Button type="submit" look="soft" busy={busy}>Save rule</Button></div>
        </form>
      )}
    </>
  );
}
