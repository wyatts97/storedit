import assert from "node:assert/strict";
import { test } from "node:test";
import { change, codecs, containers, grade, regrade, sounds, start, worst } from "./squeeze.ts";

test("every combination that can be picked goes together", () => {
  for (const [container] of containers) for (const [codec] of codecs({ ...start.video, container })) for (const [audio] of sounds({ ...start.video, container })) for (const [to] of containers) {
    const v = change(change(start.video, { container, codec, audio, processor: true }), { container: to });
    assert.ok(codecs(v).some(([k]) => k === v.codec) && sounds(v).some(([k]) => k === v.audio), `${container} ${codec} ${audio} to ${to}`);
    assert.ok(v.crf >= 1 && (v.codec === "copy" || v.crf <= worst(v.codec)));
    assert.equal(v.preset === "", v.codec === "copy");
  }
});

test("a speed that was picked stays, and otherwise goes with the encoder", () => {
  const card = change(start.video, {}), cpu = change(card, { processor: true });
  assert.deepEqual([card.preset, cpu.preset, change(cpu, { processor: false }).preset], ["fast", "medium", "fast"]);
  const slow = change(card, { preset: "slow" });
  assert.deepEqual([slow.processor, change(slow, { crf: 20 }).preset, change(slow, { processor: true }).preset], [false, "slow", "slow"]);
  assert.equal(change(slow, { codec: "av1" }).preset, "8", "each codec has speeds of its own");
});

test("another codec keeps the quality that was picked", () => {
  const small = regrade(start, "small");
  assert.equal(grade(small, true, true), "small");
  const av1 = { ...small, video: change(small.video, { codec: "av1" }) };
  assert.equal(grade(av1, true, true), "small");
  assert.notEqual(av1.video.crf, small.video.crf);
  assert.equal(grade({ ...small, video: change(small.video, { crf: 31 }) }, true, false), "custom");
  assert.equal(grade({ ...small, video: change(small.video, { rate: 4000 }) }, false, true), "small");
});

test("a quality brings back a picture that was only copied", () => {
  const s = { ...start, video: change(start.video, { codec: "copy", container: "webm" }) };
  assert.equal(regrade(s, "high").video.codec, "av1");
});
