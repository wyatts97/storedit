// Finds what stands out in a photo, away from the page, with BiRefNet lite in Transformers.js.
import { AutoModel, env, Tensor } from "@huggingface/transformers";
import cardScript from "onnxruntime-web/ort-wasm-simd-threaded.asyncify.mjs?url";
import cardCode from "onnxruntime-web/ort-wasm-simd-threaded.asyncify.wasm?url";
import plainScript from "onnxruntime-web/ort-wasm-simd-threaded.mjs?url";
import plainCode from "onnxruntime-web/ort-wasm-simd-threaded.wasm?url";

/** The model takes pictures of this size only. */
const SIDE = 1024;
export interface Ask { pixels: Uint8ClampedArray<ArrayBuffer>; card: boolean }
export type Answer = { step: "working" } | { found: Uint8ClampedArray<ArrayBuffer> } | { error: string };

// Everything comes from Storedit: nothing is asked of other servers.
env.allowRemoteModels = false;
env.allowLocalModels = true;
env.localModelPath = "/";
env.useBrowserCache = false;
env.useWasmCache = false;
env.fetch = (async (url: string | URL, o?: RequestInit) => {
  const u = String(url);
  if (u.endsWith("config.json")) return new Response('{"model_type":"swin"}', { headers: { "Content-Type": "application/json" } }); // the part of BiRefNet that it knows; the file says the rest
  return u.endsWith(".onnx") ? fetch("/api/cutout/model", o) : new Response("", { status: 404 });
}) as typeof env.fetch;

async function find({ pixels, card }: Ask): Promise<Uint8ClampedArray<ArrayBuffer>> {
  const wasm = env.backends.onnx.wasm!;
  wasm.numThreads = 1; // more need a page that is cut off from others, and https
  wasm.wasmPaths = card ? { mjs: cardScript, wasm: cardCode } : { mjs: plainScript, wasm: plainCode };
  // These steps have more results than a graphics card can write at once.
  const splits = Array.from({ length: 50 }, (_, n) => `/decoder/Split${n ? `_${n}` : ""}`);
  const model = await AutoModel.from_pretrained("cutout", {
    device: card ? "webgpu" : "wasm", dtype: "fp16",
    session_options: { enableCpuMemArena: false, enableMemPattern: false, ...(card ? { executionProviders: [{ name: "webgpu", forceCpuNodeNames: splits }] } : {}) } as object,
  });
  self.postMessage({ step: "working" } satisfies Answer);
  const all = SIDE * SIDE, input = new Float32Array(3 * all), mean = [0.485, 0.456, 0.406], spread = [0.229, 0.224, 0.225];
  for (let c = 0; c < 3; c++) for (let i = 0; i < all; i++) input[c * all + i] = (pixels[i * 4 + c] / 255 - mean[c]) / spread[c];
  const { output_image } = await model({ input_image: new Tensor("float32", input, [1, 3, SIDE, SIDE]) }) as { output_image: Tensor };
  const out = output_image.data as Float32Array, found = new Uint8ClampedArray(all * 4).fill(255);
  for (let i = 0; i < all; i++) found[i * 4 + 3] = 255 / (1 + Math.exp(-out[i]));
  return found;
}

self.onmessage = (e: MessageEvent<Ask>) => {
  find(e.data).then((found) => self.postMessage({ found } satisfies Answer, { transfer: [found.buffer] }),
    (err: unknown) => self.postMessage({ error: String((err as Error)?.message ?? err) } satisfies Answer));
};
