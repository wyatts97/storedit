import assert from "node:assert/strict";
import { test } from "node:test";
import { nameIn } from "./downloads.ts";

test("finds the name of a download", () => { // as Go's mime.FormatMediaType writes them
  assert.equal(nameIn("attachment; filename=IMG_1234.HEIC"), "IMG_1234.HEIC");
  assert.equal(nameIn('attachment; filename="day 1 (2).jpg"'), "day 1 (2).jpg");
  assert.equal(nameIn('attachment; filename="a \\"b\\"; c.jpg"'), 'a "b"; c.jpg');
  assert.equal(nameIn("attachment; filename*=utf-8''caf%C3%A9%20%E2%98%95.mp4"), "café ☕.mp4");
  assert.equal(nameIn("attachment"), "file");
  assert.equal(nameIn(null), "file");
});
