import assert from "node:assert/strict";
import { test } from "node:test";
import { hop, lastKey, ready } from "./spans.ts";

test("how much is ready counts only the stretch being shown", () => {
  assert.equal(ready([], 3), 0);
  assert.equal(ready([[0, 10], [20, 40]], 4), 6);
  assert.equal(ready([[0, 10], [20, 40]], 10), 0);
  assert.equal(ready([[0, 10], [20, 40]], 15), 0);
  assert.equal(ready([[0.08, 10]], 0), 10); // browsers start here by themselves
});

test("only a small gap is hopped over", () => {
  assert.equal(hop([[0.5, 10]], 0), 0.51);
  assert.equal(hop([[0, 10]], 5), null);
  assert.equal(hop([[0, 10], [10.4, 20]], 10), 10.41);
  assert.equal(hop([[0, 10], [15, 20]], 10), null);
  assert.equal(hop([], 0), null);
});

test("what was shown is let go up to a complete picture", () => {
  assert.equal(lastKey([0, 3, 6, 9], 5.5), 3);
  assert.equal(lastKey([0, 3, 6, 9], 6), 6);
  assert.equal(lastKey([3, 6], 2), null);
});
