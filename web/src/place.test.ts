import assert from "node:assert/strict";
import { test } from "node:test";
import type { View } from "./App.tsx";
import { listOf, toHash, toView } from "./place.ts";
import { everything, newest } from "./sorting.ts";

test("every view comes back from its address", () => {
  const all: View[] = [{ at: "all" }, { at: "shelf" }, { at: "favourites" }, { at: "trash" }, { at: "locked" }, { at: "folder", folder: "Trips/100% sun #2/Åre?" }, { at: "automatic", name: "4K" }];
  for (const v of all) assert.deepEqual(toView(toHash(v)), v);
  assert.deepEqual(toView(toHash({ at: "albums", id: 12, name: "Beach" })), { at: "albums", id: 12, name: "" });
  assert.deepEqual(toView(toHash({ at: "private", id: 3, name: "Gifts" })), { at: "private", id: 3, name: "" });
});

test("an address that means nothing is the whole library", () => {
  for (const h of ["", "#/", "#setup=abc", "#/albums/x", "#/albums/", "#/private/0", "#/private", "#/folder/%E0%A4%A", "#/folder", "#/nothing/1"]) assert.deepEqual(toView(h), { at: "all" }, h);
});

test("a new name does not make it another list, other filters do", () => {
  const p = { view: { at: "albums", id: 1, name: "A" } as View, kind: "0", sort: newest, filters: everything, query: "" };
  assert.equal(listOf(p), listOf({ ...p, view: { at: "albums", id: 1, name: "B" } }));
  assert.notEqual(listOf(p), listOf({ ...p, filters: { ...everything, over: "5" } }));
});
