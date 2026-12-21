// The sample of a file, as the server reads it in internal/server/backup.go:
// the SHA-256 of its first and last 64 KB, or of all of it when it is smaller.
import { sha256 } from "@noble/hashes/sha2.js";

export const EDGE = 64 * 1024;
const STEP = 4 * 1024 * 1024; // read this much at a time

export type Sum = ReturnType<typeof sha256.create>;
export const newSum = () => sha256.create();
export const hex = (b: Uint8Array) => Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");

/** Adds part of a file to a sum. */
export async function feed(h: Sum, file: Blob, from: number, to: number) {
  for (let a = from; a < to; a += STEP) h.update(new Uint8Array(await file.slice(a, Math.min(to, a + STEP)).arrayBuffer()));
}

export async function sampleOf(file: Blob) {
  const h = newSum();
  if (file.size <= 2 * EDGE) await feed(h, file, 0, file.size);
  else { await feed(h, file, 0, EDGE); await feed(h, file, file.size - EDGE, file.size); }
  return hex(h.digest());
}
