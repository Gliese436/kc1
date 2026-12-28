// node --test js/kc1.test.js
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import { Decoder, ctxFor } from "./kc1.js";

const root = new URL("../", import.meta.url);
const load = (name) => readFile(new URL(name === "hanzi" ? "hanzi.txt" : `models/${name}.txt`, root), "utf8");
const vectors = JSON.parse(await readFile(process.env.KC1_VECTORS ?? new URL("js/testdata/vectors.json", root), "utf8"));
const bytes = (s) => new Uint8Array(Buffer.from(s, "base64"));
const { phrases } = vectors;

test("texts", async () => {
  const d = new Decoder({ phrases, load });
  for (const { ctx, text, data } of vectors.texts) {
    assert.equal(await d.decodeText(ctx, bytes(data)), text, `context ${ctx}`);
  }
});

test("batch", async () => {
  const d = new Decoder({ phrases, load });
  assert.deepEqual(await d.decodeBatch(bytes(vectors.batch.data)), vectors.batch.messages);
  assert.deepEqual(await d.decodeBatch(new Uint8Array([0x4b, 0x43, 3, 0])), []);
});

test("only the files that are needed are loaded, once", async () => {
  const names = [];
  const d = new Decoder({ phrases, load: (n) => (names.push(n), load(n)) });
  const { data, text } = vectors.texts.findLast((v) => v.ctx === ctxFor("th"));
  assert.deepEqual(await Promise.all([1, 2].map(() => d.decodeText(ctxFor("th"), bytes(data)))), [text, text]);
  assert.deepEqual(names, ["th"]);
});

test("results come in order", async () => {
  const slow = (n) => new Promise((ok) => setTimeout(ok, 20)).then(() => load(n));
  const d = new Decoder({ phrases, load: slow });
  const th = vectors.texts.findLast((v) => v.ctx === ctxFor("th"));
  const order = [];
  await Promise.all([
    d.decodeText(th.ctx, bytes(th.data)).then(() => order.push("th")),
    d.decodeText(0, new Uint8Array()).then(() => order.push("empty")),
  ]);
  assert.deepEqual(order, ["th", "empty"]);
});

test("a failed load can be tried again", async () => {
  let fail = true;
  const d = new Decoder({
    phrases,
    load: async (n) => {
      if (fail) throw new Error("offline");
      return load(n);
    },
  });
  const v = vectors.texts.findLast((t) => t.ctx === ctxFor("th"));
  await assert.rejects(d.decodeText(v.ctx, bytes(v.data)), /offline/);
  fail = false;
  assert.equal(await d.decodeText(v.ctx, bytes(v.data)), v.text);
});

test("bad data is an error or text, and always ends", async () => {
  const d = new Decoder({ phrases, load });
  await assert.rejects(d.decodeBatch(new Uint8Array([1, 2, 3, 4])), /not a batch/);
  await assert.rejects(d.decodeBatch(new Uint8Array([0x4b, 0x43, 2, 1])), /version 2/);
  const batch = bytes(vectors.batch.data);
  for (let n = 0; n < batch.length; n++) await assert.rejects(d.decodeBatch(batch.subarray(0, n)));
  let seed = 1;
  for (let i = 0; i < 3000; i++) {
    const data = Uint8Array.from({ length: 40 }, () => {
      seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
      return seed >>> 24;
    });
    await d.decodeText(i % 15, data).then((s) => assert.equal(typeof s, "string"), (e) => assert.match(e.message, /^kc1: /));
  }
});
