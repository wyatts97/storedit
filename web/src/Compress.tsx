import { Dialog } from "@ark-ui/react/dialog";
import { Slider } from "@ark-ui/react/slider";
import { Switch as Toggle } from "@ark-ui/react/switch";
import { CaretLeftIcon, CaretRightIcon, DotsThreeIcon, FilmStripIcon, FrameCornersIcon, ImagesIcon, SlidersHorizontalIcon, SpeakerHighIcon, XIcon } from "./icons.tsx";
import { useEffect, useRef, useState, type FC, type SVGProps } from "react";
import { api, bytes, dayShort, files, placeOf, thumb, type Library, type Trial } from "./api.ts";
import { Choice } from "./Choice.tsx";
import { TextField } from "./fields.tsx";
import { useAction } from "./forms.tsx";
import { Named } from "./Help.tsx";
import { follow } from "./jobs.ts";
import { Card } from "./Rows.tsx";
import { change, codecs, containers, grade, keepSettings, lastSettings, looks, pace, paces, presets, rates, regrade, sounds, tunes, worst, type Grade, type PhotoSettings, type Settings, type VideoSettings } from "./squeeze.ts";
import { Switch } from "./Switch.tsx";
import { Button, say } from "./ui.tsx";

const time = (s: number) => (s < 90 ? "about a minute" : s < 5400 ? `about ${Math.round(s / 60)} minutes` : `about ${Math.round(s / 3600)} hours`);

const ROWS = 60;

type Page = "quality" | "video" | "picture" | "audio" | "other" | "photos";
const names: Record<Page, string> = { quality: "Quality", video: "Video", picture: "Picture", audio: "Audio", other: "Other", photos: "Photos" };
const icons: Record<Page, FC<SVGProps<SVGSVGElement>>> = { quality: SlidersHorizontalIcon, video: FilmStripIcon, picture: FrameCornersIcon, audio: SpeakerHighIcon, other: DotsThreeIcon, photos: ImagesIcon };

/** A menu with its settings beside it, as in Settings. On a phone the files and the quality are above the menu. An estimate is only made when asked for. */
export default function Compress({ ids, lib, encoder, cards, paced, phone, locked, onStarted, onClose }: { ids: number[]; /** In the locked or a private album, where the originals always stay. */ locked: boolean; phone: boolean; lib: Library; encoder?: string; cards?: string[]; paced?: boolean; onStarted: () => void; onClose: () => void }) {
  const [l, setL] = useState(ids);
  const [s, setS] = useState<Settings>(() => { const s = lastSettings(); return encoder ? s : { ...s, video: change(s.video, { processor: true }) }; });
  const [known, setKnown] = useState<ReadonlyMap<number, { name: string; size: number }>>(new Map());
  const [found, setFound] = useState<ReadonlyMap<number, Trial>>(new Map());
  const [trying, setTrying] = useState(0);
  const [many, setMany] = useState(ROWS); // rows drawn so far
  const [page, setPage] = useState<Page | null>(null);
  const back = useRef<HTMLButtonElement>(null), menu = useRef<HTMLElement>(null);
  const { busy, run, clear, error } = useAction();
  const stop = useRef<AbortController>(null);
  const list = useRef(l);
  list.current = l;

  useEffect(() => { // names and sizes, for as many as are likely to be looked at
    let on = true;
    void (async () => {
      for (const id of ids.slice(0, ROWS)) {
        const i = await api.item(id).catch(() => null);
        if (!on) return;
        if (i) setKnown((m) => new Map(m).set(id, i));
      }
    })();
    return () => { on = false; stop.current?.abort(); };
  }, [ids]);

  const kind = (id: number) => lib.k[placeOf(lib, id)];
  const videos = l.some((id) => kind(id) === 2), photos = l.some((id) => kind(id) !== 2);
  const both = locked || s.keep;
  const how = { ...(videos ? { video: s.video } : {}), ...(photos ? { photo: s.photo } : {}), keep: both };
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
  const grew = (t?: Trial) => !both && !!t?.after && t.after >= 0.98 * t.size;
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

  const g = grade(s, videos, photos), v = s.video, copy = v.codec === "copy", most = videos ? v.most : s.photo.most;
  const rated = videos && !copy, rate = rated ? (v.rate ? `${v.rate} kbit/s` : `CRF ${v.crf}`) : String(s.photo.quality);
  const card = !v.processor && !!encoder && !!cards?.includes(v.codec); // it makes the videos
  const speed = !card ? `${/^\d/.test(v.preset) ? "speed " : ""}${v.preset}` : paced ? pace(v.codec, v.preset)[1].toLowerCase() : "";
  const pages: [Page, string][] = [...(!phone || rated || photos ? [["quality", rate]] : []) as [Page, string][],
    ...(videos ? [["video", copy ? "Copy" : [named(codecs(v), v.codec), speed].filter(Boolean).join(", ")]] : []) as [Page, string][],
    ...(videos && !copy ? [["picture", changes(v)]] : []) as [Page, string][],
    ...(videos ? [["audio", named(sounds(v), v.audio)], ["other", v.strip ? "No metadata" : ""]] : []) as [Page, string][],
    ...(photos ? [["photos", `${s.photo.format === "webp" ? "WebP" : "JPEG"}${s.photo.side ? `, ${s.photo.side} px` : ""}`]] : []) as [Page, string][]];
  const open = pages.some(([k]) => k === page) ? page : null, at = open ?? "quality"; // leaving out the last video closes its pages
  const move = (to: Page | null) => {
    setPage(to);
    requestAnimationFrame(() => { // where the button that was pressed went away
      if (phone) (to ? back.current : menu.current?.querySelector<HTMLElement>(`[data-page="${at}"]`))?.focus();
    });
  };
  const title = (k: Page) => (phone && k === "quality" ? "Fine-tune" : names[k]); // Quality itself is above the menu there
  const item = (k: Page, value: string) => {
    const Icon = icons[k];
    return <button key={k} type="button" className="item" data-page={k} aria-current={!phone && k === at ? "page" : undefined} onClick={() => move(k)}><Icon /><span>{title(k)}</span>{value && <small>{value}</small>}<CaretRightIcon /></button>;
  };
  const fine = <>{rated && <Rate v={v} set={video} />}{photos && <PhotoRate p={s.photo} set={photo} />}</>;
  const rows = (
    <ul className="shrinks plate">
      {l.slice(0, many).map((id) => {
        const i = placeOf(lib, id), t = found.get(id), k = known.get(id), name = t?.name || k?.name || (i >= 0 ? dayShort(lib.t[i]) : "");
        return (
          <li key={id} data-off={t?.why || grew(t) ? "" : undefined}>
            {i >= 0 && <img src={thumb(lib, i)} alt="" loading="lazy" />}
            <span>
              <strong>{name}</strong>
              <small>{t?.why ?? (t ? <Outcome t={t} grew={grew(t)} /> : id === trying ? "Estimating…" : k ? bytes(k.size) : "")}</small>
              {t?.lost?.map((x) => <small key={x}>{x}</small>)}
            </span>
            {l.length > 1 && <Button look="small icon" aria-label={`Leave out ${name}`} title="Leave out" onClick={() => setL(l.filter((x) => x !== id))}><XIcon /></Button>}
          </li>
        );
      })}
      {many < l.length && <More key={many} onSeen={() => setMany(many + ROWS)} />}
    </ul>
  );
  const first = (
    <>
      {phone && rows}
      <Card>
        <div className="line" data-wide="">
          <div><Named about="quality" help="Sets CRF for videos and quality for photos. Change those yourself for anything in between."><b>Quality</b></Named>
            {g !== "custom" && <small>At most {most}% of the original size</small>}</div>
          <Switch label="Quality" value={g} items={[["high", "High"], ["balanced", "Balanced"], ["small", "Small"], ["custom", "Custom"]]} onChange={(x) => { if (x !== "custom") set(regrade(s, x as Grade)); }} />
        </div>
        {!locked && <div className="line" data-wide="">
          <Named about="originals" help={s.keep ? "Saves the new file in Converted. The original stays." : "Originals stay in the trash for 30 days, then they are deleted."}><b>Originals</b></Named>
          <Switch label="Originals" value={s.keep ? "keep" : "replace"} items={[["replace", "Replace"], ["keep", "Keep both"]]} onChange={(x) => set({ ...s, keep: x === "keep" })} />
        </div>}
      </Card>
      {!phone && <>{fine}<h3>Files</h3>{rows}</>}
    </>
  );
  const face = placeOf(lib, l[0]), before = good.reduce((n, id) => n + found.get(id)!.size, 0), less = Math.round(100 * saved / before);
  const size = l.every((id) => known.has(id)) ? bytes(l.reduce((n, id) => n + known.get(id)!.size, 0)) : "";
  const why = l.length === 1 ? found.get(l[0])?.why : undefined;
  const which = l.length === 1 ? known.get(l[0])?.name ?? "" : files(l.length);
  return (
    <>
      <div className="prefs squeeze" data-open={open ? "" : undefined}>
        <nav ref={menu} aria-label="Settings">
          <Dialog.Title>Compress {files(l.length)}</Dialog.Title>
          {phone && <section className="settings">{first}</section>}
          <div>{pages.map(([k, value]) => item(k, value))}</div>
        </nav>
        <section className="page" aria-label={title(at)}>
          <header>
            <Button ref={back} look="icon" aria-label="Back" onClick={() => move(null)}><CaretLeftIcon /></Button>
            <h2>{title(at)}</h2>
          </header>
          <div className="body settings" key={at}>
            {at === "video" ? <Video v={v} set={video} cards={encoder ? cards ?? [] : undefined} paced={paced} />
              : at === "picture" ? <Picture v={v} set={video} />
              : at === "audio" ? <Audio v={v} set={video} />
              : at === "other" ? <Other v={v} set={video} />
              : at === "photos" ? <Photo p={s.photo} set={photo} />
              : phone ? fine : first}
          </div>
        </section>
      </div>
      <div className="foot shrink-foot">
        {error}
        <div className="sum" title={why} data-news={good.length > 0 || trying > 0 || !!why || undefined}>
          {face >= 0 && <img src={thumb(lib, face)} alt="" />}
          <p role="status">
            <b>{good.length ? <>{bytes(before)} → {bytes(before - saved)} <em data-good={less > 0 || undefined}>{less >= 0 ? `${less}% smaller` : `${-less}% bigger`}</em></> : size || which}</b>
            {why ? why : trying ? `Estimated ${done} of ${l.length}` : good.length ? `Takes ${time(takes)}${good.length < go.length ? `, ${good.length} of ${files(go.length)}` : ""}` : size && which}
          </p>
        </div>
        {trying ? <Button look="soft" onClick={halt}>Stop</Button> : done < l.length && <Button look="soft" onClick={estimate}>Estimate</Button>}
        <Button look="solid" busy={busy} disabled={!go.length} onClick={begin}>Compress{l.length > 1 && ` ${files(go.length)}`}</Button>
      </div>
    </>
  );
}

/** The end of a long list: more is drawn when it comes into view. */
function More({ onSeen }: { onSeen: () => void }) {
  const end = useRef<HTMLLIElement>(null), seen = useRef(onSeen);
  seen.current = onSeen;
  useEffect(() => {
    const o = new IntersectionObserver((l) => { if (l.some((e) => e.isIntersecting)) seen.current(); });
    o.observe(end.current!);
    return () => o.disconnect();
  }, []);
  return <li ref={end} aria-hidden />;
}

const named = (items: [string, string][], k: string) => items.find(([x]) => x === k)?.[1] ?? "";

/** What is done to the picture, in a few words. */
function changes(v: VideoSettings) {
  const l = [v.side && (v.side === 2160 ? "4K" : `${v.side}p`), v.fps && `${v.fps} fps`, v.bits && `${v.bits}-bit`, v.sdr && "SDR", v.denoise && "Denoise", v.deinterlace && "Deinterlace"].filter(Boolean);
  return l.length > 2 ? `${l.length} changes` : l.join(", ") || "Original";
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
    <div className="line">
      <Named about={children} help={tip}><b>{children}</b></Named>
      <Toggle.Root checked={on} onCheckedChange={(d) => onChange(d.checked)}><Toggle.Control><Toggle.Thumb /></Toggle.Control><Toggle.HiddenInput aria-label={children} /></Toggle.Root>
    </div>
  );
}

const limits: [string, string][] = [["0", "None"], ...[90, 80, 70, 60, 50, 40, 30, 20].map((n): [string, string] => [String(n), `${n}% of original`])];
const limitTip = "Lowers quality when a file would still be larger than this.";
const original: [string, string] = ["0", "Original"];
const whole = (n: string) => Math.max(0, Math.round(Number(n)) || 0);

interface PhotoPart { p: PhotoSettings; set: (to: Partial<PhotoSettings>) => void }
interface Part { v: VideoSettings; set: (to: Partial<VideoSettings>) => void }

/** How much quality is given up for a smaller file. */
function Rate({ v, set }: Part) {
  return (
    <Card>
      <div className="line"><Named about="rate control" help="CRF keeps the quality even and lets the size vary. Bitrate keeps the size predictable."><b>Rate control</b></Named><Switch label="Rate control" value={v.rate ? "rate" : "crf"} items={[["crf", "CRF"], ["rate", "Bitrate"]]} onChange={(x) => set({ rate: x === "rate" ? 8000 : 0 })} /></div>
      {v.rate ? <TextField label="Video bitrate, kbit/s" tip="Average for the picture. 4K: 12000 to 20000. 1080p: 4000 to 8000." type="number" inputMode="numeric" min={50} max={400000} value={v.rate} onChange={(e) => set({ rate: Math.max(1, whole(e.target.value)) })} />
        : <Dial label="CRF" tip="Lower looks better and is larger. About 6 more halves the size." value={v.crf} min={1} max={worst(v.codec)} onChange={(crf) => set({ crf })} />}
      {!v.rate && <Choice label="Size limit" help={limitTip} value={String(v.most)} items={limits} onChange={(x) => set({ most: Number(x) })} />}
    </Card>
  );
}

function PhotoRate({ p, set }: PhotoPart) {
  return (
    <Card>
      <Dial label="Photo quality" tip="80 is hard to tell from the original. Below 60 shows." value={p.quality} min={1} max={100} onChange={(quality) => set({ quality })} />
      <Choice label="Size limit" help={limitTip} value={String(p.most)} items={limits} onChange={(x) => set({ most: Number(x) })} />
    </Card>
  );
}

/** cards are the codecs that the graphics card can make, if there is one, and paced is whether it has speeds. */
function Video({ v, set, cards, paced }: Part & { cards?: string[]; paced?: boolean }) {
  const able = !!cards?.includes(v.codec), soft = v.processor || !able;
  return (
    <Card>
      <Choice label="Container" help="The kind of file. MP4 plays almost everywhere. MKV holds anything, but Safari cannot play it." value={v.container} items={containers} onChange={(container) => set({ container })} />
      <Choice label="Codec" help="HEVC is small and plays on recent devices. H.264 plays everywhere but is larger. AV1 is smallest and slow." value={v.codec} items={codecs(v)} onChange={(codec) => set({ codec })} />
      {v.codec !== "copy" && <>
        {cards && <Choice label="Encoder" help={able ? "The graphics card is many times faster. The processor makes smaller files at the same quality." : "The server's graphics card cannot make this codec, so the processor does."} value={soft ? "cpu" : "gpu"} items={able ? [["gpu", "Graphics card"], ["cpu", "Processor"]] : [["cpu", "Processor"]]} onChange={(x) => { if (able) set({ processor: x === "cpu" }); }} />}
        {soft || paced ? <Choice label="Speed" help={`Slower compresses better: a smaller file at the same CRF, or a better picture at the same bitrate. Faster saves time, but compresses worse.${soft ? "" : " Graphics cards have only a few speeds, and they differ less than the processor's."}`}
          value={soft ? v.preset : pace(v.codec, v.preset)[0]} items={soft ? presets(v.codec) : paces(v.codec)} onChange={(preset) => set({ preset })} />
          : <Choice label="Speed" help="This graphics card has one speed. The processor has more." disabled value="" items={[["", "Set by the card"]]} />}
        {soft && tunes(v.codec).length > 1 && <Choice label="Tune" help="Fits the encoder to the material. Grain keeps film grain and makes larger files." value={v.tune} items={tunes(v.codec)} onChange={(tune) => set({ tune })} />}
        <TextField label="Keyframe interval" tip="Most frames between complete pictures. Larger is smaller in size, but slower to seek." type="number" inputMode="numeric" min={0} max={10000} placeholder="Auto" value={v.keys || ""} onChange={(e) => set({ keys: whole(e.target.value) })} />
      </>}
    </Card>
  );
}

function Picture({ v, set }: Part) {
  return (
    <Card>
      <Choice label="Resolution" help="Shrinks videos that are larger. Smaller ones stay as they are." value={String(v.side)} items={[original, ["2160", "4K"], ["1440", "1440p"], ["1080", "1080p"], ["720", "720p"], ["480", "480p"], ["360", "360p"]]} onChange={(x) => set({ side: Number(x) })} />
      <Choice label="Frame rate" help="A lower limit saves space. Slow motion loses its extra frames." value={String(v.fps)} items={[original, ["60", "60 fps"], ["50", "50 fps"], ["30", "30 fps"], ["25", "25 fps"], ["24", "24 fps"]]} onChange={(x) => set({ fps: Number(x) })} />
      {v.codec !== "h264" && <Choice label="Bit depth" help="10-bit avoids bands in skies. HDR always uses it." value={String(v.bits)} items={[original, ["8", "8-bit"], ["10", "10-bit"]]} onChange={(x) => set({ bits: Number(x) })} />}
      {v.codec !== "h264" && <Choice label="HDR" help="SDR looks right on every screen, but loses HDR's extra brightness." value={v.sdr ? "sdr" : ""} items={[["", "Keep"], ["sdr", "Convert to SDR"]]} onChange={(x) => set({ sdr: x === "sdr" })} />}
      <Choice label="Denoise" help="Grain is costly to store. Removing some makes dark videos much smaller, and a little softer." value={String(v.denoise)} items={[["0", "Off"], ["1", "Light"], ["2", "Strong"]]} onChange={(x) => set({ denoise: Number(x) })} />
      <Tick on={v.deinterlace} tip="Removes the comb lines of old camcorder and TV recordings. Other videos are not touched." onChange={(deinterlace) => set({ deinterlace })}>Deinterlace</Tick>
    </Card>
  );
}

function Audio({ v, set }: Part) {
  const soundless = v.audio === "none" || v.audio === "copy";
  return (
    <Card>
      <Choice label="Codec" help="Copy keeps the sound exactly. It is small next to the picture." value={v.audio} items={sounds(v)} onChange={(audio) => set({ audio })} />
      {!soundless && v.audio !== "flac" && <Choice label="Bitrate" help="128 is fine for speech, 192 for music. Opus needs about a third less." value={String(v.audioRate)} items={[64, 96, 128, 160, 192, 256, 320].map((n) => [String(n), `${n} kbit/s`])} onChange={(x) => set({ audioRate: Number(x) })} />}
      {!soundless && <Choice label="Channels" help="Stereo turns surround sound into two channels." value={String(v.channels)} items={[original, ["2", "Stereo"], ["1", "Mono"]]} onChange={(x) => set({ channels: Number(x) })} />}
      {!soundless && <Choice label="Sample rate" help="Leave this alone unless a device needs it." value={v.hz ? String(v.hz) : ""} items={rates(v.audio)} onChange={(x) => set({ hz: Number(x) })} />}
    </Card>
  );
}

function Other({ v, set }: Part) {
  return (
    <Card>
      <Tick on={v.strip} tip="Leaves out the date, place and camera. Storedit still knows the date." onChange={(strip) => set({ strip })}>Remove metadata</Tick>
      {v.codec !== "copy" && <TextField label="Extra ffmpeg arguments" tip="Encoder options only, such as -x265-params aq-mode=3 or -maxrate 20M. Filters and file names are refused. Uses the processor." autoComplete="off" autoCapitalize="off" spellCheck={false} placeholder="-x265-params aq-mode=3" value={v.extra} onChange={(e) => set({ extra: e.target.value })} />}
    </Card>
  );
}

function Photo({ p, set }: PhotoPart) {
  return (
    <Card>
      <Choice label="Format" help="WebP is about a third smaller than JPEG. JPEG opens everywhere." value={p.format} items={[["webp", "WebP"], ["jpeg", "JPEG"]]} onChange={(format) => set({ format })} />
      <Choice label="Longest side" help="Shrinks photos that are larger." value={String(p.side)} items={[original, ...[6000, 4000, 3000, 2000, 1000].map((n): [string, string] => [String(n), `${n} px`])]} onChange={(x) => set({ side: Number(x) })} />
      <Tick on={p.exact} tip="Screenshots become lossless WebP, the same in every pixel." onChange={(exact) => set({ exact })}>Keep PNGs lossless</Tick>
      <Tick on={p.strip} tip="Leaves out the date, place and camera. Storedit still knows the date." onChange={(strip) => set({ strip })}>Remove metadata</Tick>
    </Card>
  );
}
