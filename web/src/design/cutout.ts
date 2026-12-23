// Removes the background of a photo: gets the model onto the server, has a worker
// find what stands out, and keeps that as a small picture inside the design.
import { api } from "../api.ts";
import type { Medium } from "../studio/state.ts";
import type { Answer, Ask } from "./cutout.worker.ts";

const SIDE = 1024;
const made = new Map<string, string>(); // so that doing it again after putting it back takes no time
let card = isSecureContext && "gpu" in navigator; // graphics cards can only be used over https

const wait = (ms: number, signal: AbortSignal) => new Promise<void>((ok, no) => {
  const t = setTimeout(ok, ms);
  signal.addEventListener("abort", () => { clearTimeout(t); no(signal.reason); }, { once: true });
});

async function model(tell: (s: string) => void, signal: AbortSignal) {
  let is = await api.cutout(signal);
  if (is.ready) return;
  is = await api.getCutout();
  while (!is.ready) {
    if (is.error) throw new Error(is.error);
    tell(`Downloading the model, ${Math.floor((100 * is.bytes) / is.size)}%`);
    await wait(700, signal);
    is = await api.cutout(signal);
  }
}

function sheet(): [HTMLCanvasElement, CanvasRenderingContext2D] {
  const c = document.createElement("canvas");
  c.width = c.height = SIDE;
  return [c, c.getContext("2d", { willReadFrequently: true })!];
}

function ask(pixels: Ask["pixels"], card: boolean, tell: (s: string) => void, signal: AbortSignal) {
  return new Promise<Uint8ClampedArray<ArrayBuffer>>((ok, no) => {
    // A new one each time, as it takes over a gigabyte of memory that only comes back when it ends.
    const w = new Worker(new URL("./cutout.worker.ts", import.meta.url), { type: "module" });
    const end = () => { w.terminate(); signal.removeEventListener("abort", stop); };
    const stop = () => { end(); no(signal.reason); };
    signal.addEventListener("abort", stop);
    w.onmessage = (e: MessageEvent<Answer>) => {
      if ("step" in e.data) { tell("Removing the background"); return; }
      end();
      if ("found" in e.data) ok(e.data.found); else no(new Error(e.data.error));
    };
    w.onerror = (e) => { end(); no(new Error(e.message || "The worker did not start.")); };
    w.postMessage({ pixels, card } satisfies Ask);
  });
}

/** What stays of a photo, as a picture that is see-through where the background was. */
export async function cutOut(m: Medium, tell: (s: string) => void, signal: AbortSignal): Promise<string> {
  const key = `${m.id} ${m.v}`, had = made.get(key);
  if (had) return had;
  await model(tell, signal);
  tell("Getting ready");
  const img = new Image();
  img.src = `/api/studio/file/${m.id}?v=${m.v}`;
  await img.decode().catch(() => { throw new Error(`${m.name} could not be read.`); });
  const [canvas, g] = sheet();
  g.drawImage(img, 0, 0, SIDE, SIDE);
  const pixels = g.getImageData(0, 0, SIDE, SIDE).data as Ask["pixels"];
  signal.throwIfAborted();
  let found: Uint8ClampedArray<ArrayBuffer> | undefined;
  if (card) found = await ask(pixels, true, tell, signal).catch((e) => { signal.throwIfAborted(); console.warn("Not on the graphics card:", e); card = false; return undefined; });
  found ??= await ask(pixels, false, tell, signal).catch((e) => { signal.throwIfAborted(); console.error(e); throw new Error("The background could not be removed. This browser may not have enough memory for it."); });
  let sum = 0;
  for (let i = 3; i < found.length; i += 4) sum += found[i];
  if (sum < 0.002 * 255 * SIDE * SIDE) throw new Error("Nothing stands out from the background in this photo.");
  g.putImageData(new ImageData(found, SIDE, SIDE), 0, 0);
  const url = canvas.toDataURL("image/webp", 0.9); // a PNG in browsers that cannot make those
  made.set(key, url);
  return url;
}
