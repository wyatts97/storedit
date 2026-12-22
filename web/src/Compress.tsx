import { Checkbox } from "@ark-ui/react/checkbox";
import { Dialog } from "@ark-ui/react/dialog";
import { Slider } from "@ark-ui/react/slider";
import { CaretLeftIcon, CheckIcon, XIcon } from "./icons.tsx";
import { useEffect, useRef, useState, type CSSProperties } from "react";
import { api, bytes, dayShort, files, thumb, type Library, type Trial } from "./api.ts";
import { Choice } from "./Choice.tsx";
import { TextField } from "./fields.tsx";
import { useAction } from "./forms.tsx";
import { Help, Named } from "./Help.tsx";
import { follow } from "./jobs.ts";
import { change, codecs, containers, grade, keepSettings, lastSettings, looks, presets, rates, regrade, sounds, tunes, worst, type Grade, type PhotoSettings, type Settings, type VideoSettings } from "./squeeze.ts";
import { Switch } from "./Switch.tsx";
import { Button, say } from "./ui.tsx";

const time = (s: number) => (s < 90 ? "about a minute" : s < 5400 ? `about ${Math.round(s / 60)} minutes` : `about ${Math.round(s / 3600)} hours`);

/** Settings on one side and the files on the other. An estimate is only made when asked for. */
export default function Compress({ ids, lib, encoder, cards, onStarted, onClose }: { ids: number[]; lib: Library; encoder?: string; cards?: string[]; onStarted: () => void; onClose: () => void }) {
  const [l, setL] = useState(ids);
  const [s, setS] = useState<Settings>(() => { const s = lastSettings(); return encoder ? s : { ...s, video: change(s.video, { processor: true }) }; });
  const [known, setKnown] = useState<ReadonlyMap<number, { name: string; size: number }>>(new Map());
  const [found, setFound] = useState<ReadonlyMap<number, Trial>>(new Map());
  const [trying, setTrying] = useState(0);
  const [seeing, setSeeing] = useState(0);
  const { busy, run, clear, error } = useAction();
  const stop = useRef<AbortController>(null);
  const list = useRef(l);
  list.current = l;

  useEffect(() => { // names and sizes, for as many as are likely to be looked at
    let on = true;
    void (async () => {
      for (const id of ids.slice(0, 60)) {
        const i = await api.item(id).catch(() => null);
        if (!on) return;
        if (i) setKnown((m) => new Map(m).set(id, i));
      }
    })();
    return () => { on = false; stop.current?.abort(); };
  }, [ids]);

  const kind = (id: number) => lib.k[lib.id.indexOf(id)];
  const videos = l.some((id) => kind(id) === 2), photos = l.some((id) => kind(id) !== 2);
  const how = { ...(videos ? { video: s.video } : {}), ...(photos ? { photo: s.photo } : {}), keep: s.keep };
  const halt = () => { stop.current?.abort(); stop.current = null; setTrying(0); };
  const set = (n: Settings) => { setS(n); keepSettings(n); halt(); clear(); setFound(new Map()); }; // what was found is about other settings
  const video = (to: Partial<VideoSettings>) => set({ ...s, video: change(s.video, to) });
  const photo = (to: Partial<PhotoSettings>) => set({ ...s, photo: { ...s.photo, ...to } });

  const estimate = () => {
    halt();
    const c = stop.current = new AbortController();
    void (async () => {
      for (const id of l) {
        if (!list.current.includes(id) || found.has(id)) continue;
        setTrying(id);
        let t: Trial;
        try { t = await api.tryCompress(id, how, c.signal); } catch (e) { t = { name: known.get(id)?.name ?? "", size: 0, why: (e as Error).message }; }
        if (c.signal.aborted) return;
        setFound((m) => new Map(m).set(id, t));
      }
      setTrying(0);
    })();
  };
  const grew = (t?: Trial) => !s.keep && !!t?.after && t.after >= 0.98 * t.size;
  const go = l.filter((id) => !found.get(id)?.why && !grew(found.get(id)));
  const good = go.filter((id) => found.has(id)), done = l.filter((id) => found.has(id)).length;
  const saved = good.reduce((n, id) => n + found.get(id)!.size - found.get(id)!.after!, 0), takes = good.reduce((n, id) => n + (found.get(id)!.seconds ?? 0), 0);
  const begin = () => {
    halt();
    void run(async () => {
      const { jobs, left } = await api.compress(go, how);
      if (left.length) say({ type: jobs ? undefined : "error", title: `${files(left.length)} left out`, description: left[0].why });
      if (!jobs && left.length) throw new Error(left[0].why);
    }).then((ok) => { if (ok) { follow(); onStarted(); onClose(); } });
  };

  const seen = found.get(seeing);
  if (seen?.picture) {
    return (
      <>
        <Dialog.Title>{seen.name}</Dialog.Title>
        <Dialog.Description>{bytes(seen.size)} → {bytes(seen.after!)}{seen.like ? `, ${looks(seen.like)}` : ""}</Dialog.Description>
        <div className="body"><Beside picture={seen.picture} /></div>
        <div className="foot"><Button look="soft" onClick={() => setSeeing(0)}><CaretLeftIcon />Back</Button></div>
      </>
    );
  }
  const g = grade(s, videos, photos);
  return (
    <>
      <Dialog.Title>Compress {files(l.length)}</Dialog.Title>
      <div className="body squeeze">
        <div className="stack set">
          <div className="stack">
            <Named about="quality" help="Sets CRF for videos and quality for photos. Change those below for anything in between."><h2>Quality</h2></Named>
            <Switch label="Quality" value={g} items={[["high", "High"], ["balanced", "Balanced"], ["small", "Small"], ["custom", "Custom"]]} onChange={(v) => { if (v !== "custom") set(regrade(s, v as Grade)); }} />
          </div>
          {videos && <Video v={s.video} set={video} cards={encoder ? cards ?? [] : undefined} />}
          {photos && <Photo p={s.photo} set={photo} />}
        </div>
        <div className="stack">
          <h2>Files</h2>
          <ul className="shrinks">
            {l.map((id) => {
              const i = lib.id.indexOf(id), t = found.get(id), k = known.get(id), name = t?.name || k?.name || (i >= 0 ? dayShort(lib.t[i]) : "");
              return (
                <li key={id} data-off={t?.why || grew(t) ? "" : undefined}>
                  {i >= 0 && <img src={thumb(lib, i)} alt="" loading="lazy" />}
                  <span>
                    <strong>{name}</strong>
                    <small>{t?.why ?? (t ? <Outcome t={t} grew={grew(t)} /> : id === trying ? "Estimating…" : k ? bytes(k.size) : "")}</small>
                    {t?.lost?.map((x) => <small key={x}>{x}</small>)}
                  </span>
                  {t?.picture && <Button look="small soft" aria-label={`Compare ${name} before and after`} onClick={() => setSeeing(id)}>Compare</Button>}
                  {l.length > 1 && <Button look="small icon" aria-label={`Leave out ${name}`} title="Leave out" onClick={() => setL(l.filter((x) => x !== id))}><XIcon /></Button>}
                </li>
              );
            })}
          </ul>
          <Named about="originals" help={s.keep ? "Saves the new file in Converted. The original stays." : "Originals stay in the trash for 30 days, then they are deleted."}><h2>Originals</h2></Named>
          <Switch label="Originals" value={s.keep ? "keep" : "replace"} items={[["replace", "Replace"], ["keep", "Keep both"]]} onChange={(v) => set({ ...s, keep: v === "keep" })} />
        </div>
      </div>
      <div className="foot shrink-foot">
        {error}
        <p role="status">{good.length > 0 && <b>{saved >= 0 ? `Saves ${bytes(saved)}` : `${bytes(-saved)} bigger`}</b>}{trying ? `Estimated ${done} of ${l.length}` : good.length ? `Takes ${time(takes)}` : ""}</p>
        {trying ? <Button look="soft" onClick={halt}>Stop</Button> : done < l.length && <Button look="soft" onClick={estimate}>Estimate</Button>}
        <Button look="solid" busy={busy} disabled={!go.length} onClick={begin}>Compress{l.length > 1 && ` ${files(go.length)}`}</Button>
      </div>
    </>
  );
}

function Outcome({ t, grew }: { t: Trial; grew: boolean }) {
  const less = Math.round(100 * (1 - t.after! / t.size));
  return <>{bytes(t.size)} → {bytes(t.after!)} <b>{less >= 0 ? `${less}% smaller` : `${-less}% bigger`}</b>{grew ? ", will be skipped" : t.like ? `, ${looks(t.like)}` : ""}</>;
}

/** A slider with its name, a ? and a number that can be typed too. */
function Dial({ label, tip, value, min, max, onChange }: { label: string; tip: string; value: number; min: number; max: number; onChange: (n: number) => void }) {
  return (
    <Slider.Root className="dial" min={min} max={max} value={[value]} thumbAlignment="center" onValueChange={(d) => onChange(d.value[0])}>
      <div className="name">
        <Named help={tip} about={label}><Slider.Label>{label}</Slider.Label></Named>
        <input className="input" type="number" aria-label={label} min={min} max={max} value={value} onChange={(e) => { const n = Math.round(Number(e.target.value)); if (n >= min && n <= max) onChange(n); }} />
      </div>
      <Slider.Control><Slider.Track><Slider.Range /></Slider.Track><Slider.Thumb index={0}><Slider.HiddenInput /></Slider.Thumb></Slider.Control>
    </Slider.Root>
  );
}

function Tick({ on, tip, children, onChange }: { on: boolean; tip: string; children: string; onChange: (on: boolean) => void }) {
  return (
    <div className="named">
      <Checkbox.Root checked={on} onCheckedChange={(d) => onChange(d.checked === true)}>
        <Checkbox.Control><Checkbox.Indicator><CheckIcon /></Checkbox.Indicator></Checkbox.Control>
        <Checkbox.Label>{children}</Checkbox.Label>
        <Checkbox.HiddenInput />
      </Checkbox.Root>
      <Help about={children}>{tip}</Help>
    </div>
  );
}

const limits: [string, string][] = [["0", "None"], ...[90, 80, 70, 60, 50, 40, 30, 20].map((n): [string, string] => [String(n), `${n}% of original`])];
const limitTip = "Lowers quality when a file would still be larger than this.";
const original: [string, string] = ["0", "Original"];
const whole = (n: string) => Math.max(0, Math.round(Number(n)) || 0);

/** cards are the codecs that the graphics card can make, if there is one. */
function Video({ v, set, cards }: { v: VideoSettings; set: (to: Partial<VideoSettings>) => void; cards?: string[] }) {
  const copy = v.codec === "copy", soundless = v.audio === "none" || v.audio === "copy", able = !!cards?.includes(v.codec), soft = v.processor || !able;
  return (
    <>
      <section className="stack">
        <h2>Video</h2>
        <div className="knobs">
          <Choice label="Container" help="The kind of file. MP4 plays almost everywhere. MKV holds anything, but Safari cannot play it." value={v.container} items={containers} onChange={(container) => set({ container })} />
          <Choice label="Codec" help="HEVC is small and plays on recent devices. H.264 plays everywhere but is larger. AV1 is smallest and slow." value={v.codec} items={codecs(v)} onChange={(codec) => set({ codec })} />
        </div>
        {!copy && <>
          <Named about="rate control" help="CRF keeps the quality even and lets the size vary. Bitrate keeps the size predictable."><Switch label="Rate control" value={v.rate ? "rate" : "crf"} items={[["crf", "CRF"], ["rate", "Bitrate"]]} onChange={(x) => set({ rate: x === "rate" ? 8000 : 0 })} /></Named>
          {v.rate ? <TextField label="Video bitrate, kbit/s" tip="Average for the picture. 4K: 12000 to 20000. 1080p: 4000 to 8000." type="number" inputMode="numeric" min={50} max={400000} value={v.rate} onChange={(e) => set({ rate: Math.max(1, whole(e.target.value)) })} />
            : <Dial label="CRF" tip="Lower looks better and is larger. About 6 more halves the size." value={v.crf} min={1} max={worst(v.codec)} onChange={(crf) => set({ crf })} />}
          <div className="knobs">
            {!v.rate && <Choice label="Size limit" help={limitTip} value={String(v.most)} items={limits} onChange={(x) => set({ most: Number(x) })} />}
            {cards && <Choice label="Encoder" help={able ? "The graphics card is many times faster. The processor makes smaller files at the same quality." : "The server's graphics card cannot make this codec, so the processor does."} value={soft ? "cpu" : "gpu"} items={able ? [["gpu", "Graphics card"], ["cpu", "Processor"]] : [["cpu", "Processor"]]} onChange={(x) => { if (able) set({ processor: x === "cpu" }); }} />}
            <Choice label="Speed" help={`Slower compresses better: a smaller file at the same CRF, or a better picture at the same bitrate. Faster saves time, but compresses worse.${soft ? "" : " The graphics card has a speed of its own, so this only counts when the processor has to take over."}`} value={v.preset} items={presets(v.codec)} onChange={(preset) => set({ preset })} />
            {soft && tunes(v.codec).length > 1 && <Choice label="Tune" help="Fits the encoder to the material. Grain keeps film grain and makes larger files." value={v.tune} items={tunes(v.codec)} onChange={(tune) => set({ tune })} />}
            <Choice label="Resolution" help="Shrinks videos that are larger. Smaller ones stay as they are." value={String(v.side)} items={[original, ["2160", "4K"], ["1440", "1440p"], ["1080", "1080p"], ["720", "720p"], ["480", "480p"], ["360", "360p"]]} onChange={(x) => set({ side: Number(x) })} />
            <Choice label="Frame rate" help="A lower limit saves space. Slow motion loses its extra frames." value={String(v.fps)} items={[original, ["60", "60 fps"], ["50", "50 fps"], ["30", "30 fps"], ["25", "25 fps"], ["24", "24 fps"]]} onChange={(x) => set({ fps: Number(x) })} />
            {v.codec !== "h264" && <Choice label="Bit depth" help="10-bit avoids bands in skies. HDR always uses it." value={String(v.bits)} items={[original, ["8", "8-bit"], ["10", "10-bit"]]} onChange={(x) => set({ bits: Number(x) })} />}
            {v.codec !== "h264" && <Choice label="HDR" help="SDR looks right on every screen, but loses HDR's extra brightness." value={v.sdr ? "sdr" : ""} items={[["", "Keep"], ["sdr", "Convert to SDR"]]} onChange={(x) => set({ sdr: x === "sdr" })} />}
            <Choice label="Denoise" help="Grain is costly to store. Removing some makes dark videos much smaller, and a little softer." value={String(v.denoise)} items={[["0", "Off"], ["1", "Light"], ["2", "Strong"]]} onChange={(x) => set({ denoise: Number(x) })} />
            <TextField label="Keyframe interval" tip="Most frames between complete pictures. Larger is smaller in size, but slower to seek." type="number" inputMode="numeric" min={0} max={10000} placeholder="Auto" value={v.keys || ""} onChange={(e) => set({ keys: whole(e.target.value) })} />
          </div>
          <Tick on={v.deinterlace} tip="Removes the comb lines of old camcorder and TV recordings. Other videos are not touched." onChange={(deinterlace) => set({ deinterlace })}>Deinterlace</Tick>
        </>}
      </section>
      <section className="stack">
        <h2>Audio</h2>
        <div className="knobs">
          <Choice label="Audio codec" help="Copy keeps the sound exactly. It is small next to the picture." value={v.audio} items={sounds(v)} onChange={(audio) => set({ audio })} />
          {!soundless && v.audio !== "flac" && <Choice label="Audio bitrate" help="128 is fine for speech, 192 for music. Opus needs about a third less." value={String(v.audioRate)} items={[64, 96, 128, 160, 192, 256, 320].map((n) => [String(n), `${n} kbit/s`])} onChange={(x) => set({ audioRate: Number(x) })} />}
          {!soundless && <Choice label="Channels" help="Stereo turns surround sound into two channels." value={String(v.channels)} items={[original, ["2", "Stereo"], ["1", "Mono"]]} onChange={(x) => set({ channels: Number(x) })} />}
          {!soundless && <Choice label="Sample rate" help="Leave this alone unless a device needs it." value={v.hz ? String(v.hz) : ""} items={rates(v.audio)} onChange={(x) => set({ hz: Number(x) })} />}
        </div>
      </section>
      <section className="stack">
        <h2>Other</h2>
        <Tick on={v.strip} tip="Leaves out the date, place and camera. Storedit still knows the date." onChange={(strip) => set({ strip })}>Remove metadata</Tick>
        {!copy && <TextField label="Extra ffmpeg arguments" tip="Encoder options only, such as -x265-params aq-mode=3 or -maxrate 20M. Filters and file names are refused. Uses the processor." autoComplete="off" autoCapitalize="off" spellCheck={false} placeholder="-x265-params aq-mode=3" value={v.extra} onChange={(e) => set({ extra: e.target.value })} />}
      </section>
    </>
  );
}

function Photo({ p, set }: { p: PhotoSettings; set: (to: Partial<PhotoSettings>) => void }) {
  return (
    <section className="stack">
      <h2>Photos</h2>
      <Dial label="Photo quality" tip="80 is hard to tell from the original. Below 60 shows." value={p.quality} min={1} max={100} onChange={(quality) => set({ quality })} />
      <div className="knobs">
        <Choice label="Size limit" help={limitTip} value={String(p.most)} items={limits} onChange={(x) => set({ most: Number(x) })} />
        <Choice label="Format" help="WebP is about a third smaller than JPEG. JPEG opens everywhere." value={p.format} items={[["webp", "WebP"], ["jpeg", "JPEG"]]} onChange={(format) => set({ format })} />
        <Choice label="Longest side" help="Shrinks photos that are larger." value={String(p.side)} items={[original, ...[6000, 4000, 3000, 2000, 1000].map((n): [string, string] => [String(n), `${n} px`])]} onChange={(x) => set({ side: Number(x) })} />
      </div>
      <Tick on={p.exact} tip="Screenshots become lossless WebP, the same in every pixel." onChange={(exact) => set({ exact })}>Keep PNGs lossless</Tick>
      <Tick on={p.strip} tip="Leaves out the date, place and camera. Storedit still knows the date." onChange={(strip) => set({ strip })}>Remove metadata</Tick>
    </section>
  );
}

/** One piece of a file before and after, with a line between them that can be dragged. */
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
