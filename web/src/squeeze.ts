// The settings of the Compress window: what goes with what, and what they start as.
// The server checks them again (internal/clip/settings.go).

export interface VideoSettings {
  container: string; codec: string; crf: number; rate: number; most: number; processor: boolean; preset: string; tune: string;
  side: number; fps: number; bits: number; sdr: boolean; keys: number; denoise: number; deinterlace: boolean;
  audio: string; audioRate: number; channels: number; hz: number; strip: boolean; extra: string;
}
export interface PhotoSettings { format: string; quality: number; most: number; side: number; exact: boolean; strip: boolean }
export interface Settings { video: VideoSettings; photo: PhotoSettings; keep: boolean }

export type Grade = "high" | "balanced" | "small";
type Pair = [value: string, text: string];

/** CRF for each grade. The numbers mean something else to every codec. */
const grades: Record<string, Record<Grade, number>> = {
  hevc: { high: 22, balanced: 26, small: 30 }, h264: { high: 19, balanced: 23, small: 28 },
  av1: { high: 26, balanced: 33, small: 42 }, vp9: { high: 27, balanced: 33, small: 40 },
};
const photoGrades: Record<Grade, number> = { high: 90, balanced: 80, small: 65 };
/** Percent of the original that a grade may take at most. */
const limits: Record<Grade, number> = { high: 80, balanced: 60, small: 40 };

export const start: Settings = {
  video: { container: "", codec: "hevc", crf: 26, rate: 0, most: 60, processor: false, preset: "", tune: "", side: 0, fps: 0, bits: 0, sdr: false, keys: 0, denoise: 0, deinterlace: false,
    audio: "copy", audioRate: 192, channels: 0, hz: 0, strip: false, extra: "" },
  photo: { format: "webp", quality: 80, most: 60, side: 0, exact: true, strip: false },
  keep: false,
};

const videoIn: Record<string, string[]> = { "": ["hevc", "h264", "av1", "vp9"], mp4: ["hevc", "h264", "av1", "vp9"], mov: ["hevc", "h264"], mkv: ["hevc", "h264", "av1", "vp9"], webm: ["av1", "vp9"] };
const soundIn: Record<string, string[]> = { "": ["aac", "opus", "mp3", "ac3", "flac"], mp4: ["aac", "opus", "mp3", "ac3", "flac"], mov: ["aac", "mp3", "ac3"], mkv: ["aac", "opus", "mp3", "ac3", "flac"], webm: ["opus"] };
const names: Record<string, string> = { hevc: "HEVC (H.265)", h264: "H.264", av1: "AV1", vp9: "VP9", copy: "Copy", aac: "AAC", opus: "Opus", mp3: "MP3", ac3: "AC-3", flac: "FLAC", none: "Remove" };
const named = (l: string[]): Pair[] => l.map((k) => [k, names[k]]);

export const containers: Pair[] = [["", "Original"], ["mp4", "MP4"], ["mov", "MOV"], ["mkv", "MKV"], ["webm", "WebM"]];
export const codecs = (v: VideoSettings) => named([...videoIn[v.container], "copy"]);
export const sounds = (v: VideoSettings) => named(["copy", ...soundIn[v.container], "none"]);
export const worst = (codec: string) => (codec === "av1" || codec === "vp9" ? 63 : 51);

const numbers = (from: number, to: number, first: string, last: string): Pair[] =>
  Array.from({ length: to - from + 1 }, (_, n) => [String(from + n), from + n === from ? `${from}, ${first}` : from + n === to ? `${to}, ${last}` : String(from + n)]);
/** How fast the processor works, in the encoder's own words. */
export function presets(codec: string): Pair[] {
  if (codec === "av1") return numbers(2, 13, "smallest", "fastest");
  if (codec === "vp9") return numbers(0, 8, "smallest", "fastest");
  return ["ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"].map((p) => [p, p[0].toUpperCase() + p.slice(1)]);
}
/** The few speeds of graphics cards, as presets that the processor knows too, for when it has to take over. */
export const paces = (codec: string): Pair[] => (codec === "av1" ? [["10", "Fast"], ["8", "Balanced"], ["5", "Slow"]] : [["veryfast", "Fast"], ["fast", "Balanced"], ["slow", "Slow"]]);
/** Which of those a preset is, as the server works it out. */
export function pace(codec: string, preset: string): Pair {
  const l = paces(codec), n = Number(preset), i = presets(codec).findIndex(([p]) => p === preset);
  return l[codec === "av1" ? (n > 8 ? 0 : n > 6 ? 1 : 2) : i > 5 ? 2 : i > 3 ? 1 : 0];
}
/** The first when someone chose the processor for its smaller files, the second for when it takes over from the graphics card. */
const usual = (v: VideoSettings) => (({ hevc: ["medium", "fast"], h264: ["medium", "veryfast"], av1: ["7", "8"], vp9: ["3", "4"] } as Record<string, string[]>)[v.codec]?.[v.processor ? 0 : 1] ?? "");
export const tunes = (codec: string): Pair[] => [["", "None"], ...(codec === "h264" ? [["film", "Film"], ["animation", "Animation"], ["grain", "Grain"], ["stillimage", "Still image"]] : codec === "hevc" ? [["animation", "Animation"], ["grain", "Grain"]] : []) as Pair[]];
export const rates = (codec: string): Pair[] => ([["", "Original"], ["48000", "48 kHz"], ["44100", "44.1 kHz"], ["32000", "32 kHz"]] as Pair[]).filter(([k]) => codec !== "opus" || k === "" || k === "48000");

/** Changes some settings and brings the others in line, so that every choice shown can be made. */
export function change(v: VideoSettings, to: Partial<VideoSettings>): VideoSettings {
  const n = { ...v, ...to };
  if (!codecs(n).some(([k]) => k === n.codec)) n.codec = videoIn[n.container][0];
  if (!sounds(n).some(([k]) => k === n.audio)) n.audio = soundIn[n.container][0];
  if (n.codec !== v.codec) {
    n.crf = n.codec === "copy" ? n.crf : grades[n.codec][gradeOf(v) ?? "balanced"];
    n.tune = "";
    n.preset = "";
  }
  if (n.codec === "h264" && n.bits === 10) n.bits = 0;
  if (n.audio === "opus" && n.hz !== 48000) n.hz = 0;
  if (n.processor !== v.processor && v.preset === usual(v)) n.preset = "";
  if (v.processor && !n.processor) n.tune = "";
  if (n.codec === "copy") n.preset = ""; else n.preset ||= usual(n);
  return n;
}

export const gradeOf = (v: VideoSettings): Grade | undefined => (v.rate || !grades[v.codec] ? undefined : (Object.keys(grades[v.codec]) as Grade[]).find((g) => grades[v.codec][g] === v.crf && limits[g] === v.most));
export const photoGrade = (p: PhotoSettings): Grade | undefined => (Object.keys(photoGrades) as Grade[]).find((g) => photoGrades[g] === p.quality && limits[g] === p.most);
/** One word for all: the quality of videos and photos together. */
export function grade(s: Settings, videos: boolean, photos: boolean): Grade | "custom" {
  const a = videos ? gradeOf(s.video) : photoGrade(s.photo), b = photos ? photoGrade(s.photo) : a;
  return a && a === b ? a : "custom";
}
export function regrade(s: Settings, g: Grade): Settings {
  const codec = s.video.codec === "copy" ? "hevc" : s.video.codec;
  const video = change(s.video, videoIn[s.video.container].includes(codec) ? { codec } : { codec: videoIn[s.video.container][0] });
  return { ...s, video: { ...video, rate: 0, crf: grades[video.codec][g], most: limits[g] }, photo: { ...s.photo, quality: photoGrades[g], most: limits[g] } };
}

/** What was used last on this device. */
export function lastSettings(): Settings {
  try {
    const s = JSON.parse(localStorage.getItem("compress") ?? "{}") as Partial<Settings>;
    return { video: change({ ...start.video, ...s.video }, {}), photo: { ...start.photo, ...s.photo }, keep: s.keep === true };
  } catch { return start; }
}
export function keepSettings(s: Settings) { try { localStorage.setItem("compress", JSON.stringify(s)); } catch { /* private window */ } }

/** What a likeness from 0 to 1 means to someone looking. */
export const looks = (like: number) => (like >= 0.97 ? "looks the same" : like >= 0.93 ? "slight difference" : "visible difference");
