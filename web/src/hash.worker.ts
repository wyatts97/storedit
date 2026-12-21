// Works out SHA-256 sums away from the page, so a phone stays smooth while
// thousands of files are checked. The browser's own crypto cannot add to a sum
// piece by piece, and is missing over plain http.
import { feed, hex, newSum, sampleOf, type Sum } from "./sample.ts";

export type Ask =
  | { op: "sample"; reply: number; file: Blob }
  | { op: "add"; key: number; file: Blob; from: number; to: number }
  | { op: "sum"; reply: number; key: number; file: Blob }
  | { op: "drop"; key: number };
export type Answer = { reply: number; hex?: string; error?: string };

const sums = new Map<number, { h: Sum; at: number }>();

async function handle(m: Ask): Promise<string | undefined> {
  if (m.op === "sample") return sampleOf(m.file);
  if (m.op === "drop") { sums.delete(m.key); return; }
  let s = sums.get(m.key);
  if (m.op === "add") {
    if (!s || s.at !== m.from) { // out of step: start over
      s = { h: newSum(), at: 0 };
      await feed(s.h, m.file, 0, m.from);
    }
    await feed(s.h, m.file, m.from, m.to);
    s.at = m.to;
    sums.set(m.key, s);
    return;
  }
  // The whole file: what is summed so far, and the rest on a copy, which leaves the sum as it was.
  const size = m.file.size;
  let h: Sum;
  if (s && s.at <= size) { h = s.h.clone(); await feed(h, m.file, s.at, size); }
  else { h = newSum(); await feed(h, m.file, 0, size); }
  return hex(h.digest());
}

// One at a time, in the order asked, so adding to a sum always comes before reading it.
let queue = Promise.resolve();
self.onmessage = (e: MessageEvent<Ask>) => {
  const m = e.data;
  queue = queue.then(async () => {
    try {
      const v = await handle(m);
      if ("reply" in m) self.postMessage({ reply: m.reply, hex: v } satisfies Answer);
    } catch (err) {
      if ("reply" in m) self.postMessage({ reply: m.reply, error: (err as Error).message || "The file could not be read." } satisfies Answer);
      else sums.delete((m as { key: number }).key);
    }
  });
};
