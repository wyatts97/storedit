// Small pictures of files that are waiting to be sent, made in the page. One at a
// time: a phone that decodes ten photos of 48 megapixels at once runs out of memory.
import { useEffect, useState } from "react";

const SIDE = 112; // twice the size it is shown at
const PATIENCE = 6000;

const made = new WeakMap<File, string>(); // "" when it cannot be made
let queue: { file: File; tell: (url: string) => void }[] = [];
let busy = false;

const video = (f: File) => f.type.startsWith("video/") || /\.(mp4|mov|m4v|mkv|webm)$/i.test(f.name);

/** Resolves on any of the events, and rejects on an error or after a while. */
const until = (el: HTMLElement, ...events: string[]) => new Promise<void>((ok, no) => {
  const t = setTimeout(() => no(new Error("too slow")), PATIENCE);
  for (const e of events) el.addEventListener(e, () => { clearTimeout(t); ok(); }, { once: true });
  el.addEventListener("error", () => { clearTimeout(t); no(new Error("not readable here")); }, { once: true });
});

function draw(from: HTMLImageElement | HTMLVideoElement, w: number, h: number) {
  if (!w || !h) return "";
  const c = document.createElement("canvas"), k = SIDE / Math.min(w, h);
  c.width = c.height = SIDE;
  c.getContext("2d")!.drawImage(from, (SIDE - w * k) / 2, (SIDE - h * k) / 2, w * k, h * k);
  const url = c.toDataURL("image/jpeg", 0.7);
  c.width = c.height = 0; // Safari keeps the memory otherwise
  return url;
}

async function make(file: File): Promise<string> {
  const url = URL.createObjectURL(file);
  try {
    if (!video(file)) {
      const i = new Image();
      const ready = until(i, "load");
      i.src = url;
      await ready;
      return draw(i, i.naturalWidth, i.naturalHeight);
    }
    const v = document.createElement("video");
    v.muted = v.playsInline = true;
    v.preload = "auto";
    try {
      const ready = until(v, "loadeddata");
      v.src = url;
      void v.play().then(() => v.pause(), () => {}); // an iPhone loads nothing before it plays
      await ready;
      return draw(v, v.videoWidth, v.videoHeight);
    } finally { v.pause(); v.removeAttribute("src"); v.load(); }
  } catch { return ""; } finally { URL.revokeObjectURL(url); }
}

async function work() {
  if (busy) return;
  busy = true;
  for (let next; (next = queue.shift());) {
    const url = made.get(next.file) ?? await make(next.file);
    made.set(next.file, url);
    next.tell(url);
  }
  busy = false;
}

/** A small picture of a file: undefined until it is made, "" if this browser cannot. */
export function useSmallPicture(file: File) {
  const [url, setUrl] = useState(() => made.get(file));
  useEffect(() => {
    if (made.has(file)) { setUrl(made.get(file)); return; }
    const job = { file, tell: setUrl };
    queue.push(job);
    void work();
    return () => { queue = queue.filter((x) => x !== job); }; // scrolled out of view
  }, [file]);
  return url;
}
