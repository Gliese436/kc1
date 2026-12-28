# kc1

Compresses short chat messages (tens of characters), where gzip or zstd make them larger.
Pure Go, no dependencies, no state between messages, always lossless for valid UTF-8.

```go
codec := kc1.New(kc1.Phrases{Latin: []string{"gyeongbokgung"}}) // make one and keep it
codec.Warm() // optional: load all languages now (~0.2 s), and not when each is first used

ctx := kc1.CtxFor("en")
data := codec.EncodeText(ctx, "Is there a pharmacy near here?")
text, err := codec.DecodeText(ctx, data)

packet := codec.EncodeBatch(kc1.CtxKo, messages) // many messages with their metadata
messages, err := codec.DecodeBatch(packet)
```

Both sides need the same version of the package and the same `Phrases`: the tables are the wire format.

### Language identifiers

The package uses ISO codes (`tl`, `zh-TW`). Browsers and phones send the identifiers of Unicode (`fil-PH`, `zh-Hant-HK`,
`ko-KR`). `kc1.NewFacade` gives a codec that takes either, and has only ISO codes inside and on the wire:

```go
codec := kc1.NewFacade(kc1.Phrases{})
data := codec.EncodeText("fil-PH", "Gaano katagal ang pila?") // the same as for "tl"
kc1.ISO("zh-Hant-HK")                                         // "zh-TW"
```

## JavaScript

`js/kc1.js` is a decoder for browsers and Node.js, without dependencies. It fetches the model of a language
(30–120 KB compressed) when a message first needs it.

```js
import { Decoder, ctxFor } from "https://cdn.jsdelivr.net/gh/Gliese436/kc1@VERSION/js/kc1.js";

const decoder = new Decoder({ phrases: { latin: ["gyeongbokgung"] } }); // the same as in Go
await decoder.preload(["ko", "en"]); // optional
const messages = await decoder.decodeBatch(new Uint8Array(packet));
const text = await decoder.decodeText(ctxFor("en"), data);
```

Use a CDN that sends a JavaScript content type: browsers refuse modules from raw.githubusercontent.com.
`go test -run JS -update` regenerates its tables, and `node --test js/kc1.test.js` tests it.

## Results

Bytes saved on held-out sentences, encoded one at a time (`go test -v -run HeldOut`), against
v0.1.0 and [rmw-utf8](https://github.com/rmw-link/rmw-utf8) 0.0.6:

| Text | Lines | UTF-8 | kc1 | v0.1.0 | rmw-utf8 |
| :-- | --: | --: | --: | --: | --: |
| Simplified Chinese | 57 | 4,790 B | **1,356 B (71.7%)** | 58.5% | 68.8% |
| Traditional Chinese | 30 | 2,313 B | **702 B (69.6%)** | 60.6% | 57.4% |
| Filipino | 200 | 7,984 B | **2,292 B (71.3%)** | 33.6% | 9.4% |
| Indonesian | 200 | 8,526 B | **2,155 B (74.7%)** | 30.7% | 8.3% |
| Malay | 200 | 8,592 B | **2,226 B (74.1%)** | 26.6% | 6.6% |
| English | 200 | 9,738 B | **2,993 B (69.3%)** | 67.3% | 54.5% |
| Japanese | 200 | 12,706 B | **3,104 B (75.6%)** | 73.3% | 54.4% |
| Russian | 200 | 15,785 B | **2,959 B (81.3%)** | 48.0% | 26.9% |
| French | 200 | 10,142 B | **2,728 B (73.1%)** | 32.6% | 15.5% |
| Hindi | 200 | 18,347 B | **2,345 B (87.2%)** | 63.5% | 4.1% |
| Vietnamese | 200 | 11,326 B | **2,581 B (77.2%)** | 35.7% | -7.0% |
| Thai | 200 | 13,212 B | **1,524 B (88.5%)** | 66.7% | 1.7% |
| Korean | 200 | 8,471 B | **2,094 B (75.3%)** | 54.6% | -0.3% |

The Chinese sentences were written by an LLM. The others are from Tatoeba, like the training text,
though without sentences that nearly repeat one in it. Expect less on text of another kind.

## How it works

Each of the 13 languages has a model: a static dictionary of words and word parts, split over the text by
dynamic programming so that the result is the shortest there is. There are eight sets of Huffman codes, and
the preceding character selects one. Training decides which characters go together: in Korean, for example,
those that end in a consonant tend to be apart from those that do not.

What differs between languages was chosen on sentences kept out of training:

- **Dictionary.** 8,192 words, but 4,096 for Thai, which has too little training text for more. Words are up to
  7 (Hindi) to 18 (Filipino, Thai) characters.
- **Capitals** are a shift and a small letter, and the one at the start of a sentence is left out.
- **Japanese.** Kana outside the dictionary are split into a base letter, its mark (dakuten, handakuten or small),
  and hiragana or katakana. A mark is only coded after a base that can carry one, with codes that depend on
  the base and on what is before it (a small ょ is likely after き).
- **Characters outside the dictionary** take 15 more bits in Chinese and 14 in Korean, instead of 21.
- Splitting Korean syllables into jamo, and Vietnamese letters from their tones, both made messages longer, so
  neither is done.

One bit says whether the model or the script tables were shorter. Those cover everything else:

- One table for both Chinese scripts, in Traditional form. Simplified text is folded: sent as Traditional
  characters after a symbol that has the decoder turn them back. It has all 4,105 character pairs of
  OpenCC and the whole CJK basic block (U+4E00–U+9FFF).
- Korean syllables and particles, Latin letters, and windows for Cyrillic, Devanagari, Thai and kana.

## Building the tables

```sh
models/train.sh DIR   # with en.txt, ko.txt... of one sentence per line
go run ./cmd/kc1train -n 2048,4096 -classes 4,8 -dev held-out.txt < sentences.txt   # compare settings
(cd tools && go run ./hanzic -freq dict.txt -out ../hanzi.txt)
```

Replacing a table changes the wire format, and needs a new `batchVer`.

Sources of the data:

- `models/`: made from sentences of [Tatoeba](https://tatoeba.org), CC BY 2.0 FR. All of `testdata/heldout_*.txt`
  but the Chinese ones are such sentences too.
- `hanzi.txt`: character pairs of [OpenCC](https://github.com/BYVoid/OpenCC) through
  [longbridgeapp/opencc](https://github.com/longbridgeapp/opencc), Apache-2.0, ordered by the word
  frequencies of [jieba](https://github.com/fxsjy/jieba), MIT.
