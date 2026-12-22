import { bytes, clock, type Facts, type Item } from "./api.ts";

/** 4K, 1080p and so on, or the size in pixels. */
export function shape(w: number, h: number, video: boolean): string {
  if (!w || !h) return "";
  const long = Math.max(w, h), short = Math.min(w, h);
  const name = video && ({ 4320: "8K", 2160: "4K", 1440: "1440p", 1080: "1080p", 720: "720p", 480: "480p" } as Record<number, string>)[short];
  return name && long >= short * 1.3 && long <= short * 1.9 ? name : `${w} × ${h}`;
}

const names: Record<string, string> = { h264: "H.264", hevc: "HEVC", av1: "AV1", vp8: "VP8", vp9: "VP9", prores: "ProRes", mpeg4: "MPEG-4", mpeg2video: "MPEG-2", mjpeg: "Motion JPEG" };
export const codec = (c: string) => names[c] ?? c.toUpperCase();

/** Bits a second, for people. */
export const rate = (n: number) => (n < 1e6 ? `${Math.round(n / 1000)} kbit/s` : `${n < 1e7 ? (n / 1e6).toFixed(1).replace(".0", "") : Math.round(n / 1e6)} Mbit/s`);

const list = (l: (string | false | undefined)[]) => l.filter(Boolean).join(", ");
const ending = (name: string) => { const dot = name.lastIndexOf("."); return dot > 0 ? name.slice(dot + 1).toUpperCase().replace("JPG", "JPEG") : ""; };

/** The bytes of what is shown. An edited photo is made as it is asked for, so it has none. */
export const sizeOf = (i: Item, f: Facts | null) => { const n = i.edit ? f?.size : i.size; return n ? bytes(n) : ""; };

export const picture = (i: Item, f: Facts | null) => {
  const video = i.kind === 2;
  return list([shape(i.w, i.h, video), video ? !!f?.fps && `${Math.round(f.fps)} fps` : !i.edit && ending(i.name), video && !!f?.codec && codec(f.codec), video && f?.hdr && "HDR"]);
};

/** The most telling details, on one line. */
export const brief = (i: Item) => list([sizeOf(i, null), shape(i.w, i.h, i.kind === 2), i.kind === 2 && i.durationMs > 0 && clock(i.durationMs / 1000)]);
