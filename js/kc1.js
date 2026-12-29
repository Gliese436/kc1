// Decoder of kc1 (https://github.com/Gliese436/kc1) for browsers and Node.js.
//
// It mirrors the Go package, and reads the same model files.

import * as tables from "./tables.js";

const files = {
  hanzi: () => new URL("../hanzi.txt", import.meta.url),
  ar: () => new URL("../models/ar.txt", import.meta.url),
  cs: () => new URL("../models/cs.txt", import.meta.url),
  de: () => new URL("../models/de.txt", import.meta.url),
  el: () => new URL("../models/el.txt", import.meta.url),
  en: () => new URL("../models/en.txt", import.meta.url),
  es: () => new URL("../models/es.txt", import.meta.url),
  fa: () => new URL("../models/fa.txt", import.meta.url),
  fi: () => new URL("../models/fi.txt", import.meta.url),
  fr: () => new URL("../models/fr.txt", import.meta.url),
  he: () => new URL("../models/he.txt", import.meta.url),
  hi: () => new URL("../models/hi.txt", import.meta.url),
  hu: () => new URL("../models/hu.txt", import.meta.url),
  id: () => new URL("../models/id.txt", import.meta.url),
  it: () => new URL("../models/it.txt", import.meta.url),
  ja: () => new URL("../models/ja.txt", import.meta.url),
  ko: () => new URL("../models/ko.txt", import.meta.url),
  ms: () => new URL("../models/ms.txt", import.meta.url),
  nl: () => new URL("../models/nl.txt", import.meta.url),
  pl: () => new URL("../models/pl.txt", import.meta.url),
  pt: () => new URL("../models/pt.txt", import.meta.url),
  ro: () => new URL("../models/ro.txt", import.meta.url),
  ru: () => new URL("../models/ru.txt", import.meta.url),
  sv: () => new URL("../models/sv.txt", import.meta.url),
  th: () => new URL("../models/th.txt", import.meta.url),
  tl: () => new URL("../models/tl.txt", import.meta.url),
  tr: () => new URL("../models/tr.txt", import.meta.url),
  uk: () => new URL("../models/uk.txt", import.meta.url),
  vi: () => new URL("../models/vi.txt", import.meta.url),
  zh: () => new URL("../models/zh.txt", import.meta.url),
  "zh-TW": () => new URL("../models/zh-TW.txt", import.meta.url),
};

async function fetchFile(name) {
  const res = await fetch(files[name]());
  if (!res.ok) throw new Error(`kc1: loading ${name}: HTTP ${res.status}`);
  return res.text();
}

const LATIN = 0;
const KO = 1;
const HANJA = 2;

/** The context for a language code, 0 for one without a model. */
export function ctxFor(lang) {
  return lang ? Math.max(0, tables.languages.findIndex(([code]) => code === lang)) : 0;
}

/** Thrown inside the decoder when data is needed that is not loaded yet. */
class Missing {
  constructor(name) {
    this.name = name;
  }
}

export class Decoder {
  #phrases;
  #load;
  #scripts;
  #hanja = null;
  #models = new Map();
  #loading = new Map();
  #last = Promise.resolve();

  constructor({ phrases = {}, load = fetchFile } = {}) {
    const list = (...names) => names.flatMap((n) => phrases[n] ?? phrases[n.toLowerCase()] ?? []);
    this.#phrases = {
      ko: list("Korean", "Latin"),
      zh: list("Han"),
      ja: list("Japanese", "Han"),
      other: list("Latin"),
    };
    this.#load = load;
    this.#scripts = { latin: new Latin(list("Latin")), ko: new Korean(list("Korean")) };
  }

  /** Loads the models of languages ahead of time. */
  async preload(langs) {
    const known = langs.filter((l) => ctxFor(l) > 0);
    await Promise.all(known.map((l) => this.#fetch(l)));
  }

  /** Decodes the output of EncodeText with the same context. */
  decodeText(ctx, data) {
    return this.#run(() => {
      if (data.length === 0) return "";
      return this.#message(new BitReader(data), ctx, false);
    });
  }

  /** Decodes the output of EncodeBatch. */
  decodeBatch(data) {
    return this.#run(() => this.#batch(data));
  }

  // Runs decode again after each file it misses. Results come in the order of
  // the calls, so that messages stay in order while a model loads.
  #run(decode) {
    const attempt = async () => {
      for (;;) {
        try {
          return decode();
        } catch (e) {
          if (!(e instanceof Missing)) throw e;
          await this.#fetch(e.name);
        }
      }
    };
    const result = this.#last.then(attempt);
    this.#last = result.catch(() => {});
    return result;
  }

  #fetch(name) {
    if (this.#models.has(name) || (name === "hanzi" && this.#hanja)) return Promise.resolve();
    let p = this.#loading.get(name);
    if (!p) {
      p = this.#parse(name).finally(() => this.#loading.delete(name));
      this.#loading.set(name, p);
    }
    return p;
  }

  async #parse(name) {
    const text = await this.#load(name);
    if (name === "hanzi") {
      this.#hanja = new Hanja(text, this.#phrases.zh);
      return;
    }
    const kind = name.startsWith("zh") ? "zh" : name;
    this.#models.set(name, new Model(text, this.#phrases[kind] ?? this.#phrases.other));
  }

  #message(r, ctx, framed) {
    const [code, script] = tables.languages[ctx] ?? ["", LATIN];
    if (code) {
      // The model may not be needed for a message in the script tables.
      if (r.bit() === 0) {
        const model = this.#models.get(code);
        if (!model) throw new Missing(code);
        return model.read(r, framed);
      }
    }
    return this.#scriptText(r, script, framed ? r.varint() : -1);
  }

  // count is the number of characters, or -1 for as many as there are.
  #scriptText(r, ctx, count) {
    const state = { ctx, fold: false };
    let out = "";
    for (let n = 0; n !== count; ) {
      if (count < 0 && r.atPadding()) break;
      let table = this.#scripts.latin;
      if (state.ctx === KO) table = this.#scripts.ko;
      if (state.ctx === HANJA) {
        table = this.#hanja;
        if (!table) throw new Missing("hanzi");
      }
      const s = table.next(r, state);
      out += s;
      if (count >= 0) {
        for (const _ of s) n++;
        if (n > count) throw new Error("kc1: message is longer than its length");
      }
    }
    return out;
  }

  #batch(data) {
    if (data.length < 4 || data[0] !== 0x4b || data[1] !== 0x43) throw new Error("kc1: not a batch");
    if (data[2] !== tables.batchVersion) throw new Error(`kc1: batch version ${data[2]}, want ${tables.batchVersion}`);
    let pos = 3;
    const uvarint = () => {
      let v = 0n;
      for (let shift = 0n; shift < 70n; shift += 7n) {
        if (pos >= data.length) break;
        const b = data[pos++];
        v |= BigInt(b & 0x7f) << shift;
        if (b < 0x80) {
          if (v >= 1n << 64n) break;
          return v;
        }
      }
      throw new Error("kc1: invalid batch header");
    };
    const count = uvarint();
    if (count === 0n) return [];
    const zigzag = uvarint();
    let sec = Number(zigzag & 1n ? -(zigzag >> 1n) - 1n : zigzag >> 1n);

    const r = new BitReader(data.subarray(pos));
    const defaultCtx = r.bits(5);
    const out = [];
    const senders = [];
    const hist = [];
    for (let i = 0n; i < count; i++) {
      const flags = r.bits(4);
      if (r.bit()) {
        if (r.bit() === 0) {
          sec += r.bits(4);
        } else {
          const zz = r.varint();
          sec += zz & 1 ? -(zz >>> 1) - 1 : zz >>> 1;
        }
      }
      const id = readID(r);
      let sender = out.at(-1);
      if (!(flags & 1) || !sender) {
        let fromTable = false;
        if (senders.length > 1 && r.bit() === 1) {
          const idxBits = 32 - Math.clz32(senders.length - 1);
          const idx = r.bits(idxBits);
          if (idx >= senders.length) throw new Error("kc1: invalid sender table index");
          sender = senders[idx];
          fromTable = true;
        }
        if (!fromTable) {
          sender = {
            user: this.#message(r, LATIN, true),
            country: readCountry(r),
            gender: readEnum(r, 3, tables.genders),
            age: readEnum(r, 3, tables.ages),
            lang: readEnum(r, 5, tables.langCodes),
          };
          if (senders.length < 16) senders.push(sender);
        }
      }
      const { user, country, gender, age, lang } = sender;
      const wait = flags & 8 ? r.varint() : null;
      const msgCtx = lang ? ctxFor(lang) : defaultCtx;
      let text;
      if (hist.length >= 3 && r.bit() === 1) {
        const offBits = hist.length > 1 ? 32 - Math.clz32(hist.length - 1) : 0;
        text = "";
        for (;;) {
          const tag = r.bits(2);
          if (tag === 0) break;
          if (tag === 1) {
            text += this.#message(r, msgCtx, true);
          } else if (tag === 2) {
            const off = offBits > 0 ? r.bits(offBits) : 0;
            const lc = r.bits(4);
            const length = lc < 15 ? 3 + lc : 18 + r.varint();
            if (off + length > hist.length) throw new Error("kc1: invalid batch backref");
            text += hist.slice(off, off + length).join("");
          } else {
            throw new Error("kc1: invalid batch text chunk tag");
          }
        }
      } else {
        text = this.#message(r, msgCtx, true);
      }
      if (text.length > 0) {
        for (const ch of text) hist.push(ch);
        if (hist.length > 1024) hist.splice(0, hist.length - 1024);
      }
      out.push({
        id, user, country, gender, age, lang, text,
        ai: (flags & 2) !== 0,
        verified: (flags & 4) !== 0,
        wait,
        createdAtMs: sec * 1000,
      });
    }
    return out;
  }
}

// --- Bits ---

class BitReader {
  constructor(data) {
    this.data = data;
    this.pos = 0;
    this.end = data.length * 8;
  }

  bit() {
    if (this.pos >= this.end) throw new Error("kc1: unexpected end of data");
    const b = (this.data[this.pos >> 3] >> (7 - (this.pos & 7))) & 1;
    this.pos++;
    return b;
  }

  /** Up to 31 bits. */
  bits(n) {
    let v = 0;
    while (n-- > 0) v = (v << 1) | this.bit();
    return v;
  }

  /** Peeks up to 9 bits (MSB-aligned, zero-padded past EOF) without advancing. */
  peek9() {
    const rem = this.end - this.pos;
    if (rem <= 0) return -1;
    const byteIdx = this.pos >> 3;
    const bitOff = this.pos & 7;
    const b0 = this.data[byteIdx] ?? 0;
    const b1 = this.data[byteIdx + 1] ?? 0;
    const b2 = this.data[byteIdx + 2] ?? 0;
    const v = (b0 << 16) | (b1 << 8) | b2;
    return (v >>> (15 - bitOff)) & 0x1ff;
  }

  varint() {
    let v = 0;
    for (let shift = 0; shift < 35; shift += 7) {
      const b = this.bits(8);
      v |= (b & 0x7f) << shift;
      if (b < 0x80) return v >>> 0;
    }
    throw new Error("kc1: varint overflow");
  }

  /** Whether all that is left is the ones that fill the last byte. */
  atPadding() {
    const left = this.end - this.pos;
    if (left === 0) return true;
    const ones = (1 << left) - 1;
    return left <= 7 && (this.data[this.data.length - 1] & ones) === ones;
  }

  tableRune() {
    if (this.bit() === 1) {
      const v = this.bits(8);
      if (v < 192) return 0x00c0 + v;
      if (v < 196) return 0x0218 + (v - 192);
      throw new Error("kc1: invalid compact latin-ext code");
    }
    if (this.bit() === 1) return 0x1f300 + this.bits(11);
    return this.rune();
  }

  rune() {
    const v = this.bits(21);
    if (v > 0x10ffff || (v >= 0xd800 && v < 0xe000)) throw new Error("kc1: invalid character");
    return v;
  }

  string() {
    const n = this.varint();
    if (n * 8 > this.end - this.pos) throw new Error("kc1: string is longer than the data");
    const bytes = Uint8Array.from({ length: n }, () => this.bits(8));
    return new TextDecoder("utf-8", { ignoreBOM: true }).decode(bytes);
  }
}

function readID(r) {
  if (r.bit() === 0) return r.string();
  let hex = "";
  for (let i = 0; i < 16; i++) hex += r.bits(8).toString(16).padStart(2, "0");
  return hex.replace(/^(.{8})(.{4})(.{4})(.{4})/, "$1-$2-$3-$4-");
}

function readCountry(r) {
  switch (r.bits(2)) {
    case 0:
      return "";
    case 1: {
      const a = r.bits(5);
      const b = r.bits(5);
      if (a > 25 || b > 25) throw new Error("kc1: invalid country code");
      return String.fromCharCode(65 + a, 65 + b);
    }
    case 2:
      return r.string();
  }
  throw new Error("kc1: unknown country form");
}

function readEnum(r, bits, values) {
  const v = r.bits(bits);
  if (v === (1 << bits) - 1) return r.string();
  if (v >= values.length) throw new Error("kc1: unknown metadata code");
  return values[v];
}

/**
 * Canonical Huffman code. With a sentinel, the code of only ones is kept free, to
 * be told from padding.
 */
class Huffman {
  constructor(weights, sentinel = true) {
    this.size = weights.length;
    const n = this.size + (sentinel ? 1 : 0);
    // Node i < n is a leaf. Equal weights go by the lowest symbol below a node.
    const weight = new Float64Array(2 * n);
    const lowest = new Int32Array(2 * n);
    const parent = new Int32Array(2 * n);
    for (let i = 0; i < n; i++) {
      weight[i] = i < this.size ? Math.max(1, weights[i]) : 1;
      lowest[i] = i;
    }
    const less = (a, b) => weight[a] < weight[b] || (weight[a] === weight[b] && lowest[a] < lowest[b]);
    const leaves = Array.from({ length: n }, (_, i) => i).sort((a, b) => weight[a] - weight[b] || a - b);
    const heap = Int32Array.from(leaves); // a sorted array is a heap
    let len = n;
    const down = () => {
      const top = heap[0];
      let i = 0;
      for (;;) {
        let c = 2 * i + 1;
        if (c >= len) break;
        if (c + 1 < len && less(heap[c + 1], heap[c])) c++;
        if (!less(heap[c], top)) break;
        heap[i] = heap[c];
        i = c;
      }
      heap[i] = top;
    };
    let node = n;
    while (len > 1) {
      const a = heap[0];
      heap[0] = heap[--len];
      down();
      const b = heap[0];
      weight[node] = weight[a] + weight[b];
      lowest[node] = Math.min(lowest[a], lowest[b]);
      parent[a] = parent[b] = node;
      heap[0] = node++;
      down();
    }

    const depth = new Uint8Array(node);
    let longest = 0;
    for (let i = node - 2; i >= 0; i--) {
      depth[i] = depth[parent[i]] + 1;
      if (i < n) longest = Math.max(longest, depth[i]);
    }
    this.counts = new Int32Array(longest + 1);
    for (let i = 0; i < n; i++) this.counts[depth[i]]++;
    const next = new Int32Array(longest + 1);
    for (let l = 1; l <= longest; l++) next[l] = next[l - 1] + this.counts[l - 1];
    // Symbols by length. The sentinel is among the longest and comes last.
    this.symbols = new Int32Array(n);
    for (let i = 0; i < n; i++) this.symbols[next[depth[i]]++] = i;

    // 9-bit fast decode lookup table: (sym << 8) | len, or 0 for >9-bit / sentinel.
    this.lut = new Int32Array(512);
    let code = 0;
    let index = 0;
    const lutMax = Math.min(9, longest);
    for (let l = 1; l <= lutMax; l++) {
      const count = this.counts[l];
      const shift = 9 - l;
      const fill = 1 << shift;
      for (let i = 0; i < count; i++) {
        const sym = this.symbols[index++];
        if (sym !== this.size) {
          const entry = (sym << 8) | l;
          const base = code << shift;
          for (let k = 0; k < fill; k++) this.lut[base + k] = entry;
        }
        code++;
      }
      code <<= 1;
    }
  }

  read(r) {
    const idx = r.peek9();
    if (idx >= 0) {
      const entry = this.lut[idx];
      if (entry !== 0) {
        const n = entry & 0xff;
        if (n <= r.end - r.pos) {
          r.pos += n;
          return entry >>> 8;
        }
      }
    }
    // Numbers, and not bit operations, as codes may have 32 bits.
    let code = 0;
    let first = 0;
    let index = 0;
    for (let l = 1; l < this.counts.length; l++) {
      code = code * 2 + r.bit();
      first *= 2;
      const count = this.counts[l];
      if (code - first < count) {
        const sym = this.symbols[index + code - first];
        if (sym === this.size) break;
        return sym;
      }
      index += count;
      first += count;
    }
    throw new Error("kc1: invalid code");
  }
}

// --- Script tables ---

const chr = String.fromCodePoint;

class Latin {
  constructor(phrases) {
    this.tokens = [...tables.latinTokens]; // some are there twice
    const weights = [...tables.latinWeights];
    for (const p of phrases) {
      if (this.tokens.includes(p)) continue;
      this.tokens.push(p);
      weights.push(24);
    }
    weights.push(35, 18, 12, 16, 10);
    this.huff = new Huffman(weights);
  }

  next(r, state) {
    const sym = this.huff.read(r);
    const n = this.tokens.length;
    if (sym < n) return this.tokens[sym];
    switch (sym - n) {
      case 0: {
        const token = this.tokens[this.huff.read(r)];
        if (token === undefined) throw new Error("kc1: invalid shifted symbol");
        return token.replace(/^[a-z]/, (c) => c.toUpperCase());
      }
      case 1:
        state.ctx = KO;
        return "";
      case 2:
        state.ctx = HANJA;
        return "";
      case 3:
        return readScriptRun(r);
    }
    return chr(r.tableRune());
  }
}

class Korean {
  constructor(phrases) {
    const tokens = [...tables.koParticles];
    const weights = tables.koParticles.map((_, i) => 55 - (i >> 1));
    for (const p of phrases) {
      if (tokens.includes(p)) continue;
      tokens.push(p);
      weights.push(36);
    }
    const syllables = [...tables.koSyllables];
    weights.push(...syllables.map((_, i) => 48 - Math.floor(i / 3)));
    weights.push(...tables.koPunct.map((p) => (p === " " ? 130 : 30)));
    this.tokens = [...tokens, ...syllables, ...tables.koPunct];
    weights.push(240, 20, 12, 14, 12);
    this.huff = new Huffman(weights);
    this.cho = new Huffman(tables.choWeights);
    this.jung = new Huffman(tables.jungWeights);
    this.jong = new Huffman(tables.jongWeights);
  }

  next(r, state) {
    const sym = this.huff.read(r);
    const n = this.tokens.length;
    if (sym < n) return this.tokens[sym];
    switch (sym - n) {
      case 0: {
        const cho = this.cho.read(r);
        const jung = this.jung.read(r);
        return chr(0xac00 + (cho * 21 + jung) * 28 + this.jong.read(r));
      }
      case 1:
        state.ctx = LATIN;
        return "";
      case 2:
        state.ctx = HANJA;
        return "";
      case 3:
        return readScriptRun(r);
    }
    return chr(r.tableRune());
  }
}

class Hanja {
  constructor(text, phrases) {
    const entries = text.trim().split(/\s+/).map((e) => [...e]);
    this.simplified = new Map();
    const foldTo = new Map();
    for (const [trad, simp] of entries) {
      if (!simp) continue;
      this.simplified.set(trad, simp);
      if (!foldTo.has(simp)) foldTo.set(simp, trad);
    }

    const chars = new Set();
    for (const c of tables.hanjaTop) chars.add(foldTo.get(c) ?? c);
    for (const [c] of entries) chars.add(c);
    for (let c = 0x4e00; c <= 0x9fff; c++) chars.add(chr(c));
    this.chars = [...chars];

    const tokens = new Set();
    const weights = [];
    const add = (s, w) => {
      if (tokens.has(s)) return;
      tokens.add(s);
      weights.push(w);
    };
    for (const p of phrases) {
      add(p, 1000);
      add([...p].map((c) => foldTo.get(c) ?? c).join(""), 1000);
    }
    for (const [s, w] of tables.hanjaLiterals) add(s, w);
    this.phrases = [...tokens];
    for (let rank = 0; rank < this.chars.length; rank++) {
      const n = rank + 20;
      const w = Math.floor(4_000_000 / (n * Math.sqrt(Math.sqrt(n))));
      weights.push(n === 10000 ? 39 : Math.max(1, w)); // see hanzi.go
    }
    weights.push(20000, 15000, 15000, 40000, 5000, 30000);
    this.huff = new Huffman(weights);
  }

  next(r, state) {
    let sym = this.huff.read(r);
    if (sym < this.phrases.length) return this.phrases[sym];
    sym -= this.phrases.length;
    if (sym < this.chars.length) {
      const c = this.chars[sym];
      return state.fold ? (this.simplified.get(c) ?? c) : c;
    }
    switch (sym - this.chars.length) {
      case 0:
        return " ";
      case 1:
        state.ctx = LATIN;
        return "";
      case 2:
        state.ctx = KO;
        return "";
      case 3:
        return readScriptRun(r);
      case 4:
        return chr(r.tableRune());
    }
    state.fold = true;
    return "";
  }
}

const range = (from, to) => Array.from({ length: to - from + 1 }, (_, i) => chr(from + i));

// The characters of each script window, by code. A code of only ones ends a run.
const windows = [
  { width: 8, chars: [...range(0x3040, 0x30ff), ..." 。、？！ー"] },
  { width: 7, chars: [...range(0x0410, 0x044f), ..."ёЁ .,?!-0123456789"] },
  { width: 7, chars: [...range(0x0900, 0x097d), " "] },
  { width: 7, chars: [" ", ...range(0x0e01, 0x0e7e)] },
];

const classicalAlphabets = [
  " αεοιντσρηυπκμλδγάωέίόύήώςχθφβξζψϋϊ",
  " անեիրսոկտմըդհլւվգպյբզէցշքչթխծձղճջռփժօֆև",
  " יוהלמרתאנבשעכדקפצגסחטזךםןףץ",
  " აიესრნომთლდკბგუვზცწხშჩტპყძჭჯღფქჟჰ",
  " ایينمرودتبهسكلقشفزجعحخغصضطظثذپچژگکأإآةؤئٹڈڑںہھۓےى،؟",
];
const classicalPunct = ",.?!;:-";
const greekAccentUpper = new Map([["ά", "Ά"], ["έ", "Έ"], ["ή", "Ή"], ["ί", "Ί"], ["ό", "Ό"], ["ύ", "Ύ"], ["ώ", "Ώ"]]);
const classicalCoders = classicalAlphabets.map((alpha) => {
  const seen = new Set();
  const syms = [];
  const weights = [];
  const add = (c, w) => {
    if (seen.has(c)) return;
    seen.add(c);
    syms.push(c);
    weights.push(w);
  };
  let rank = 0;
  for (const c of alpha) {
    if (c === " ") add(c, 180);
    else {
      add(c, Math.max(2, Math.floor(1400 / (rank * 10 + 15))));
      rank++;
    }
  }
  for (const c of classicalPunct) add(c, 12);
  const shiftSym = syms.length;
  syms.push("");
  weights.push(18);
  const endSym = syms.length;
  syms.push("");
  weights.push(12);
  return { syms, shiftSym, endSym, huff: new Huffman(weights, false) };
});

function readClassicalRun(r) {
  const cid = r.bits(3);
  const cc = classicalCoders[cid];
  if (!cc) throw new Error("kc1: unknown classical script id");
  let out = "";
  let shifted = false;
  for (;;) {
    const sym = cc.huff.read(r);
    if (sym === cc.endSym) {
      if (shifted) throw new Error("kc1: dangling shift in classical run");
      return out;
    }
    if (sym === cc.shiftSym) {
      if (shifted) throw new Error("kc1: duplicate shift in classical run");
      shifted = true;
      continue;
    }
    let ch = cc.syms[sym];
    if (shifted) {
      const cp = ch.codePointAt(0);
      if (cid === 0) {
        if (cp >= 0x03b1 && cp <= 0x03c9 && cp !== 0x03c2) ch = chr(cp - 0x20);
        else if (greekAccentUpper.has(ch)) ch = greekAccentUpper.get(ch);
        else throw new Error("kc1: invalid shifted classical symbol");
      } else if (cid === 1 && cp >= 0x0561 && cp <= 0x0586) {
        ch = chr(cp - 0x30);
      } else {
        throw new Error("kc1: invalid shifted classical symbol");
      }
      shifted = false;
    }
    out += ch;
  }
}

const geezTopRows = [
  0x1208, 0x1218, 0x1260, 0x1270, 0x1290, 0x12a0, 0x12a8, 0x12c8,
  0x12e8, 0x12f0, 0x1308, 0x1228, 0x1230, 0x1200, 0x1240, 0x1210,
  0x1220, 0x12d8, 0x12d0, 0x1320, 0x1348, 0x1238, 0x1278, 0x1280,
  0x1338, 0x1268, 0x1298, 0x12b8, 0x12e0, 0x1300, 0x1328, 0x1330,
  0x1340, 0x1350,
];
const geezPunct = ".,?!:;።፣፤";
const geezCoder = (() => {
  const syms = [" "];
  const weights = [220];
  for (const c of geezPunct) {
    syms.push(c);
    weights.push(12);
  }
  const endSym = syms.length;
  syms.push("");
  weights.push(15);
  const rowStart = syms.length;
  const seen = new Set();
  let rank = 0;
  const addRow = (b) => {
    if (seen.has(b)) return;
    seen.add(b);
    syms.push(b);
    weights.push(Math.max(2, Math.floor(1400 / (rank * 10 + 15))));
    rank++;
  };
  for (const b of geezTopRows) addRow(b);
  for (let b = 0x1200; b < 0x1380; b += 8) addRow(b);
  return {
    syms,
    endSym,
    rowStart,
    rowHuff: new Huffman(weights, false),
    orderHuff: new Huffman([280, 70, 95, 160, 45, 310, 45, 20], false),
  };
})();

function readGeezRun(r) {
  let out = "";
  for (;;) {
    const sym = geezCoder.rowHuff.read(r);
    if (sym === geezCoder.endSym) return out;
    if (sym < geezCoder.rowStart) {
      out += geezCoder.syms[sym];
      continue;
    }
    out += chr(geezCoder.syms[sym] + geezCoder.orderHuff.read(r));
  }
}

function readScriptRun(r) {
  const id = r.bits(3);
  if (id === 6) return readClassicalRun(r);
  if (id === 7) return readGeezRun(r);
  if (id === 4 || id === 5) {
    const width = 5 + r.bits(2);
    const isSMP = r.bit();
    const base = r.bits(isSMP ? 21 : 16);
    const space = (1 << width) - 2;
    const term = (1 << width) - 1;
    let out = "";
    if (id === 4) {
      for (;;) {
        const v = r.bits(width);
        if (v === term) return out;
        if (v === space) {
          out += " ";
          continue;
        }
        const cp = base + v;
        if (cp > 0x10ffff || (cp >= 0xd800 && cp < 0xe000)) throw new Error("kc1: invalid unicode block rune");
        out += chr(cp);
      }
    }
    const mtf = [0x20];
    for (;;) {
      let cp;
      if (r.bit() === 1) {
        const idx = mtf.length > 1 ? r.bits(32 - Math.clz32(mtf.length - 1)) : 0;
        if (idx >= mtf.length) throw new Error("kc1: invalid mtf index");
        cp = mtf[idx];
        mtf.splice(idx, 1);
        mtf.unshift(cp);
      } else {
        const v = r.bits(width);
        if (v === term) return out;
        cp = v === space ? 0x20 : base + v;
        if (cp > 0x10ffff || (cp >= 0xd800 && cp < 0xe000)) throw new Error("kc1: invalid unicode block rune");
        mtf.unshift(cp);
        if (mtf.length > 16) mtf.pop();
      }
      out += chr(cp);
    }
  }
  const win = windows[id];
  if (!win) throw new Error("kc1: unknown script id");
  const { width, chars } = win;
  let out = "";
  for (;;) {
    const v = r.bits(width);
    if (v === (1 << width) - 1) return out;
    if (v >= chars.length) throw new Error("kc1: invalid script code");
    out += chars[v];
  }
}

// --- Language models ---

const upperOf = new Map();
const lowerOf = new Map();
{
  const upper = [...tables.upperCase];
  [...tables.lowerCase].forEach((c, i) => {
    upperOf.set(c.codePointAt(0), upper[i].codePointAt(0));
    lowerOf.set(upper[i].codePointAt(0), c.codePointAt(0));
  });
}

const letterBounds = [];
for (const n of tables.letterRuns) letterBounds.push((letterBounds.at(-1) ?? 0) + n);

function isLetter(c) {
  let lo = 0;
  let hi = letterBounds.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (letterBounds[mid] <= c) lo = mid + 1;
    else hi = mid;
  }
  return lo % 2 === 1;
}

const SHIFT = 1; // the next letter is a capital
const NO_SHIFT = 2; // the next letter starts a sentence and is small
const KATAKANA = 3; // from here kana are the other script
const ESCAPE = 4; // a bare character follows
const END = 5;

const KANA_TABLES = 64;
const KANA_FIRST = 0x3041;
const KANA_LAST = 0x3096;
const KATA_SHIFT = 0x60;
const SMALL = 3; // marks: none, dakuten, handakuten, small

const kanaParts = new Map(); // hiragana to [base, mark]
const kanaMarks = new Map(); // base to { mark: hiragana }, for those with marks
{
  const add = (bases, others, mark) => {
    [...others].forEach((c, i) => {
      const base = bases.codePointAt(i);
      kanaParts.set(c.codePointAt(0), [base, mark]);
      if (!kanaMarks.has(base)) kanaMarks.set(base, [[0, base]]);
      kanaMarks.get(base).push([mark, c.codePointAt(0)]);
    });
  };
  add("うかきくけこさしすせそたちつてとはひふへほ", "ゔがぎぐげござじずぜぞだぢづでどばびぶべぼ", 1);
  add("はひふへほ", "ぱぴぷぺぽ", 2);
  add("あいうえおつやゆよわかけ", "ぁぃぅぇぉっゃゅょゎゕゖ", SMALL);
  for (let c = KANA_FIRST; c <= KANA_LAST; c++) if (!kanaParts.has(c)) kanaParts.set(c, [c, 0]);
}
const iRow = new Set([..."いきしちにひみり"].map((c) => c.codePointAt(0)));

/** The table for the mark of base, as markTable in internal/lm. */
function markTable(base, prev, katakana) {
  let variant = 0;
  if (kanaMarks.get(base).at(-1)[0] === SMALL) {
    if (katakana) variant = 1;
    const hiragana = prev >= KANA_FIRST + KATA_SHIFT && prev <= KANA_LAST + KATA_SHIFT ? prev - KATA_SHIFT : prev;
    const before = kanaParts.get(hiragana);
    if (before && iRow.has(before[0]) && before[1] !== SMALL) variant += 2;
  }
  return KANA_TABLES + (base - KANA_FIRST) * 4 + variant;
}

/** Follows where sentences start, which is where a capital is expected. */
function insideSentence(inside, c) {
  switch (c) {
    case 0x2e: // .
    case 0x21: // !
    case 0x3f: // ?
      return false;
    case 0x20: // space
    case 0x22: // "
      return inside;
  }
  return true;
}

class Model {
  constructor(text, phrases) {
    const lines = text.split("\n");
    if (lines.at(-1) === "") lines.pop();
    const header = lines[0].split(" ");
    const magic = header[0];
    let kind, classes, letters, others, batchim, koYangOpen, koYangBatchim, koRieul, rawFirst, rawBits;
    if (magic === "kc1model" && header.length === 7) {
      [, kind, classes, letters, others, rawFirst, rawBits] = header;
      batchim = letters;
      koYangOpen = letters;
      koYangBatchim = batchim;
      koRieul = batchim;
    } else if (magic === "kc1model2" && header.length === 8) {
      [, kind, classes, letters, others, batchim, rawFirst, rawBits] = header;
      koYangOpen = letters;
      koYangBatchim = batchim;
      koRieul = batchim;
    } else if (magic === "kc1model3" && header.length === 11) {
      [, kind, classes, letters, others, batchim, koYangOpen, koYangBatchim, koRieul, rawFirst, rawBits] = header;
    } else {
      throw new Error("kc1: not a model file");
    }
    this.kana = kind === "kana";
    this.letters = Number(letters);
    this.others = Number(others);
    this.batchim = Number(batchim);
    this.koYangOpen = Number(koYangOpen);
    this.koYangBatchim = Number(koYangBatchim);
    this.koRieul = Number(koRieul);
    this.rawFirst = parseInt(rawFirst, 16);
    this.rawBits = Number(rawBits);
    this.classes = new Map();
    this.marks = new Map();
    this.tokens = [];
    this.counts = Array.from({ length: Number(classes) }, () => []);
    this.tables = new Map();

    let total = 0;
    for (const line of lines.slice(1)) {
      if (line.startsWith("class ")) {
        const [cls, ...chars] = line.slice(6).split(" ");
        for (const c of chars) this.classes.set(parseInt(c, 16), Number(cls));
        continue;
      }
      if (line.startsWith("mark ")) {
        const [table, ...counts] = line.slice(5).split(" ").map(Number);
        this.marks.set(table, counts);
        continue;
      }
      const space = line.indexOf(" ");
      const counts = line.slice(0, space).split(",");
      this.tokens.push(line.slice(space + 1));
      this.counts.forEach((column, c) => {
        const v = Number(counts[c] ?? 0);
        column.push(v);
        total += v;
      });
    }
    this.escape = this.tokens.indexOf(chr(ESCAPE));
    this.end = this.tokens.indexOf(chr(END));
    this.katakana = this.tokens.indexOf(chr(KATAKANA));

    const known = new Set(this.tokens);
    const weight = Math.floor(Math.floor(total / this.counts.length) / 2000);
    for (const phrase of phrases) {
      const p = this.prepare(phrase);
      if (p === null || [...p].length < 2 || p.includes("\n") || known.has(p)) continue;
      known.add(p);
      this.tokens.push(p);
      for (const column of this.counts) column.push(weight);
    }
    this.totals = this.tokens.map((_, i) => this.counts.reduce((sum, column) => sum + column[i], 0));
  }

  /** A phrase as the dictionary has it, or null if it cannot be in one. */
  prepare(phrase) {
    let out = "";
    let inside = false;
    for (const s of phrase) {
      let c = s.codePointAt(0);
      if (c >= SHIFT && c <= END) return null;
      if (!this.kana) {
        const lower = lowerOf.get(c);
        if (!inside && upperOf.has(c) && out !== "") out += chr(NO_SHIFT);
        if (inside && lower !== undefined) out += chr(SHIFT);
        c = lower ?? c;
        inside = insideSentence(inside, c);
      }
      out += chr(c);
    }
    return out;
  }

  /** The codes of a table, made when first needed. */
  table(t) {
    let huff = this.tables.get(t);
    if (!huff) {
      if (t < KANA_TABLES) {
        const column = this.counts[t];
        const scale = Math.max(20, 4 * this.counts.length);
        huff = new Huffman(this.totals.map((total, i) => 1 + scale * column[i] + total));
      } else {
        const base = KANA_FIRST + ((t - KANA_TABLES) >> 2);
        const size = kanaMarks.get(base).length;
        let counts = this.marks.get(t);
        if (counts?.length !== size) counts = new Array(size).fill(0);
        huff = new Huffman(counts.map((v) => 1 + v), false);
      }
      this.tables.set(t, huff);
    }
    return huff;
  }

  classOf(prev) {
    const c = this.classes.get(prev);
    if (c !== undefined) return c;
    if (prev >= 0xac00 && prev <= 0xd7a3) {
      const off = prev - 0xac00;
      const jong = off % 28;
      if (jong === 8) return this.koRieul;
      const jung = Math.floor(off / 28) % 21;
      const yang = jung === 0 || jung === 2 || jung === 8 || jung === 9 || jung === 12;
      if (jong !== 0) return yang ? this.koYangBatchim : this.batchim;
      return yang ? this.koYangOpen : this.letters;
    }
    return isLetter(prev) ? this.letters : this.others;
  }

  readRaw(r) {
    if (this.rawBits > 0) {
      if (r.bit() === 1) return this.rawFirst + r.bits(this.rawBits);
      if (r.bit() === 1) return 0x1f300 + r.bits(11);
      return r.rune();
    }
    return r.tableRune();
  }

  read(r, framed) {
    let out = "";
    let prev = 0;
    let katakana = false;
    let shift = 0;
    let inside = false;
    const emit = (c) => {
      prev = c;
      if (!this.kana) {
        if (c === SHIFT || c === NO_SHIFT) {
          shift = c;
          return;
        }
        const up = shift === SHIFT || (shift === 0 && !inside);
        shift = 0;
        inside = insideSentence(inside, c);
        if (up) c = upperOf.get(c) ?? c;
      }
      out += c >= 0xd800 && c < 0xe000 ? "\ufffd" : chr(c);
    };

    while (framed || !r.atPadding()) {
      const sym = this.table(this.classOf(prev)).read(r);
      if (sym === this.end) break;
      if (sym === this.escape) {
        emit(this.readRaw(r));
        continue;
      }
      if (sym === this.katakana) {
        katakana = !katakana;
        continue;
      }
      const token = this.tokens[sym];
      let c = token.codePointAt(0);
      if (this.kana && token.length === 1 && kanaParts.has(c)) {
        const marks = kanaMarks.get(c);
        if (marks) c = marks[this.table(markTable(c, prev, katakana)).read(r)][1];
        emit(katakana ? c + KATA_SHIFT : c);
        continue;
      }
      for (const s of token) emit(s.codePointAt(0));
    }
    return out;
  }
}
