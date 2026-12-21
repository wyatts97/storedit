import assert from "node:assert/strict";
import { test } from "node:test";
import { feed, hex, newSum, sampleOf } from "./sample.ts";

// The same files and answers as TestSampleMatchesThePage in internal/server/backup_test.go.
const made = (n: number) => new Blob([Uint8Array.from({ length: n }, (_, i) => (i * 7 + 3) & 255)]);

test("samples match the server's", async () => {
  assert.equal(await sampleOf(made(200_000)), "815eb19a8701490752a4b3b4bf4f1337932abc4cbab6abb8ccbf0e411bb1e941");
  assert.equal(await sampleOf(made(1000)), "1e9bc38cbf860b9ec31918b065f9b52476c549a782e0e7990bed8ce3868d2371");
});

test("a sum built in pieces, and finished on a copy, is the sum of the whole", async () => {
  const f = made(200_000), h = newSum();
  await feed(h, f, 0, 70_000);
  await feed(h, f, 70_000, 150_000);
  const whole = h.clone();
  await feed(whole, f, 150_000, f.size);
  assert.equal(hex(whole.digest()), "ec0ebf98b6f2954bf0f7b839402b1ba245996c39d18e155414e91a2b4353c157");
  await feed(h, f, 150_000, f.size); // the copy left it where it was
  assert.equal(hex(h.digest()), "ec0ebf98b6f2954bf0f7b839402b1ba245996c39d18e155414e91a2b4353c157");
});
