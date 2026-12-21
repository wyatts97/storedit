// Sums of files, worked out by hash.worker.ts. Samples have a worker of their
// own, so checking a camera roll never waits behind a large video being summed.
import type { Answer, Ask } from "./hash.worker.ts";

const make = () => {
  const w = new Worker(new URL("./hash.worker.ts", import.meta.url), { type: "module" });
  w.onmessage = (e: MessageEvent<Answer>) => {
    const p = waiting.get(e.data.reply);
    waiting.delete(e.data.reply);
    if (e.data.error) p?.no(new Error(e.data.error));
    else p?.ok(e.data.hex!);
  };
  return w;
};
let samples: Worker | null = null, sums: Worker | null = null;
const waiting = new Map<number, { ok: (v: string) => void; no: (e: Error) => void }>();
let n = 0;

type Question = Extract<Ask, { reply: number }>;
function ask(w: Worker, m: Question extends infer Q ? Q extends Question ? Omit<Q, "reply"> : never : never) {
  const reply = ++n;
  return new Promise<string>((ok, no) => { waiting.set(reply, { ok, no }); w.postMessage({ ...m, reply }); });
}

/** The SHA-256 of a file's first and last 64 KB, as the server reads it. Two files of one size and sample are the same. */
export const sample = (file: Blob) => ask(samples ??= make(), { op: "sample", file });

/** The SHA-256 of one file, kept as far as the server has it, so the whole is quick to have at the end. */
export class Sum {
  private key = ++n;
  private hashed = 0;
  constructor(private file: Blob) {}
  /** The server has this much. */
  to(offset: number) {
    const w = sums ??= make();
    if (offset < this.hashed) { w.postMessage({ op: "drop", key: this.key } satisfies Ask); this.hashed = 0; }
    if (offset > this.hashed) { w.postMessage({ op: "add", key: this.key, file: this.file, from: this.hashed, to: offset } satisfies Ask); this.hashed = offset; }
  }
  /** The sum of the whole file. */
  whole() { return ask(sums ??= make(), { op: "sum", key: this.key, file: this.file }); }
  drop() { sums?.postMessage({ op: "drop", key: this.key } satisfies Ask); }
}
