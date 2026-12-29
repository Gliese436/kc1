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
v0.10.0 and [rmw-utf8](https://github.com/rmw-link/rmw-utf8) 0.0.6:

| Text | Lines | UTF-8 | kc1 | v0.10.0 | rmw-utf8 |
| :-- | --: | --: | --: | --: | --: |
| Simplified Chinese | 57 | 4,790 B | **1,281 B (73.3%)** | 72.1% | 68.8% |
| Traditional Chinese | 30 | 2,313 B | **698 B (69.8%)** | 69.5% | 57.4% |
| Filipino | 200 | 7,984 B | **2,229 B (72.1%)** | 72.1% | 9.4% |
| Indonesian | 200 | 8,526 B | **2,106 B (75.3%)** | 75.3% | 8.3% |
| Malay | 200 | 8,592 B | **2,225 B (74.1%)** | 74.1% | 6.6% |
| English | 200 | 9,738 B | **2,820 B (71.0%)** | 71.0% | 54.5% |
| Japanese | 200 | 12,706 B | **2,960 B (76.7%)** | 76.7% | 54.4% |
| Russian | 200 | 15,785 B | **2,754 B (82.6%)** | 82.6% | 26.9% |
| French | 200 | 10,142 B | **2,558 B (74.8%)** | 74.8% | 15.5% |
| Hindi | 200 | 18,347 B | **2,324 B (87.3%)** | 87.3% | 4.1% |
| Vietnamese | 200 | 11,326 B | **2,540 B (77.6%)** | 77.6% | -7.0% |
| Thai | 200 | 13,212 B | **1,541 B (88.3%)** | 88.3% | 1.7% |
| Korean | 200 | 8,471 B | **2,015 B (76.2%)** | 75.8% | -0.3% |
| Spanish | 200 | 7,675 B | **2,009 B (73.8%)** | 73.8% | 14.2% |
| German | 200 | 8,510 B | **2,176 B (74.4%)** | 74.4% | 10.4% |
| Italian | 200 | 7,703 B | **2,052 B (73.4%)** | 73.4% | 14.7% |
| Portuguese | 200 | 8,022 B | **2,189 B (72.7%)** | 72.7% | 14.9% |
| Turkish | 200 | 8,032 B | **2,134 B (73.4%)** | 73.4% | -4.3% |
| Arabic | 200 | 8,547 B | **1,746 B (79.6%)** | 79.6% | -30.0% |
| Dutch | 200 | 7,893 B | **2,082 B (73.6%)** | 73.6% | 12.4% |
| Polish | 200 | 8,089 B | **2,265 B (72.0%)** | 72.0% | -7.4% |
| Hungarian | 200 | 8,863 B | **2,510 B (71.7%)** | 71.7% | 0.7% |
| Finnish | 200 | 7,979 B | **2,117 B (73.5%)** | 73.5% | 6.0% |
| Czech | 200 | 7,741 B | **2,296 B (70.3%)** | 70.3% | -4.5% |
| Swedish | 200 | 7,102 B | **1,918 B (73.0%)** | 73.0% | 6.3% |
| Romanian | 200 | 8,055 B | **2,197 B (72.7%)** | 72.7% | 4.9% |
| Ukrainian | 200 | 11,898 B | **2,047 B (82.8%)** | 82.8% | 22.0% |
| Hebrew | 200 | 9,539 B | **1,836 B (80.8%)** | 80.8% | -46.9% |
| Greek | 200 | 11,734 B | **1,925 B (83.6%)** | 83.6% | -36.2% |
| Persian | 200 | 11,984 B | **2,085 B (82.6%)** | 82.6% | -31.1% |

### Batch Compression (`EncodeBatch`)

`EncodeBatch` packs multiple chat messages (with ID, User, Country, Gender, Age, Lang, Verified, AI, Wait, and
timestamps) into one continuous bitstream with a 16-sender LRU table, delta timestamps, 16-byte raw UUIDs, and
**cross-message rune back-references** into a 1,024-rune sliding batch history (only enabled per message when
strictly shorter than standalone encoding):

- 5-message mixed-language batch (`TestEncodeDecodeBatchCoalescingSavings`): JSON 958 B -> **123 B (87.2% smaller)**
- 8-message alternating-sender batch (`TestEncodeDecodeBatchSenderTable`): JSON 1,464 B -> **140 B (90.4% smaller)**
- 8-message multilingual tourist chat (`TestEncodeDecodeBatchCrossMsgBackref`): JSON 1,833 B -> **243 B (86.7% smaller)**

### Universal Unicode & Classical Alphabet Fallback (Unmodeled / Unknown-Language Scripts)

Languages without a dedicated model (or messages encoded in `CtxLatin` when the language is unknown) still compress at **60–75%** for non-Latin scripts with zero model files (`go test -v -run TestUniversalUnicodeFallback`):

- **Classical alphabets** (Greek, Armenian, Hebrew, Georgian, Arabic/Persian/Urdu): routed to a compact
  zero-table frequency-ordered canonical Huffman coder (`id=6`) with bicameral `SHIFT` case folding and inline punctuation.
- **Ge'ez / Ethiopic abugida** (Amharic, Liturgical Ge'ez, Tigrinya): decomposed by its Unicode abugida grid
  (`consonant_row = (r-0x1200)>>3`, `vowel_order = (r-0x1200)&7`, `id=7`) with frequency-ordered Huffman tables.
- **Compact Latin-Extended & Emoji escapes**: Latin-1 / Latin Extended-A + Romanian (`U+00C0..U+017F`, `U+0218..U+021B`)
  take 9 bits instead of 21, and Emoji (`U+1F300..U+1FAFF`) take 13 bits in script-table mode.
- **All other Unicode scripts** (Bengali, Tamil, Myanmar, Khmer, Lao, etc.): compressed via an **algebraic
  Unicode window** computing the exact `min..max` codepoint span (5–8 bits/char) and automatically picking the
  shorter of tight bit-packing (`id=4`) or **Adaptive-Width Move-To-Front (MTF-16, 1–5 bits/hit, `id=5`)**.

| Script / Language (`CtxLatin` fallback) | Mode | UTF-8 | kc1 Fallback | Saved |
| :-- | :-- | --: | --: | --: |
| Georgian | Classical Huffman | 118 B | **29 B** | **75.4%** |
| Bengali | Algebraic MTF-16 | 126 B | **41 B** | **67.5%** |
| Tamil | Algebraic MTF-16 | 117 B | **39 B** | **66.7%** |
| Myanmar | Algebraic MTF-16 | 113 B | **38 B** | **66.4%** |
| Khmer | Algebraic Tight | 109 B | **37 B** | **66.1%** |
| Lao | Algebraic MTF-16 | 106 B | **36 B** | **66.0%** |
| Liturgical Ge'ez | Abugida Decomp | 112 B | **39 B** | **65.2%** |
| Amharic | Abugida Decomp | 114 B | **40 B** | **64.9%** |
| Hebrew | Classical Huffman | 84 B | **31 B** | **63.1%** |
| Persian | Classical Huffman | 81 B | **30 B** | **63.0%** |
| Greek | Classical Huffman | 98 B | **38 B** | **61.2%** |
| Armenian | Classical Huffman | 76 B | **30 B** | **60.5%** |
| Urdu | Classical Huffman | 85 B | **34 B** | **60.0%** |
| Romanian | Latin + Compact Ext | 63 B | **47 B** | **25.4%** |
| Hungarian | Latin + Compact Ext | 65 B | **49 B** | **24.6%** |
| Czech | Latin + Compact Ext | 66 B | **52 B** | **21.2%** |

The Chinese sentences were written by an LLM. The others are from Tatoeba, like the training text,
though without sentences that nearly repeat one in it. Expect less on text of another kind.

## How it works

See [blueprints/architecture.png](blueprints/architecture.png) ([PlantUML source](blueprints/architecture.puml)) for the full system architecture diagram.

Each of the 30 languages has a model: a static dictionary of words and word parts, split over the text by
dynamic programming over a compact CSR trie so that the result is the shortest there is. There are 8–16 sets
of canonical Huffman codes (decoded with a 9-bit lookup table), and the preceding character selects one.
Training clusters preceding characters by follower distribution (capturing phonological features such as vowel
harmony in Turkish/Hungarian/Finnish/Korean, palatalization in Slavic languages, and 5-way Hangul phonology across
all 11,172 syllables: yin/yang vowel harmony, batchim, and rieul-batchim).

What differs between languages was chosen on sentences kept out of training:

- **Dictionary.** 8,192 to 12,288 words (4,096 for Thai; 12,288 for 20 major languages). Words are up to
  7 (Hindi) to 18 (Filipino, Thai) characters.
- **Capitals** are a shift and a small letter, and the one at the start of a sentence is left out.
- **Japanese.** Kana outside the dictionary are split into a base letter, its mark (dakuten, handakuten or small),
  and hiragana or katakana. A mark is only coded after a base that can carry one, with codes that depend on
  the base and on what is before it (a small ょ is likely after き).
- **Characters outside the dictionary** take compact window bits (15 in Chinese/Japanese, 14 in Korean, 7-8 in
  Russian, Hindi, Thai, Vietnamese, Arabic, Ukrainian, Hebrew, Greek, Persian, Turkish, Polish, Hungarian, Czech,
  and Romanian), 9 bits for Latin-Extended (`U+00C0..U+017F`, `U+0218..U+021B`) in Latin-script models, and 11 bits
  for common emoji (`U+1F300..U+1FAFF`), instead of 21.
- Splitting Korean syllables into jamo, and Vietnamese letters from their tones, both made messages longer, so
  neither is done.

One bit says whether the model or the script tables were shorter. Those cover everything else:

- One table for both Chinese scripts, in Traditional form. Simplified text is folded: sent as Traditional
  characters after a symbol that has the decoder turn them back. It has all 4,105 character pairs of
  OpenCC and the whole CJK basic block (U+4E00–U+9FFF).
- Korean syllables and particles, Latin letters, fixed windows for Cyrillic, Devanagari, Thai and kana,
  zero-table classical alphabet Huffman (Greek, Armenian, Hebrew, Georgian), and algebraic universal Unicode
  windows (Tight 5–8-bit or Adaptive-Width MTF-16) for every other Unicode script.

## Building the tables

```sh
models/train.sh DIR [FREQ_DIR]   # with en.txt, ko.txt... and optional OpenSubtitles frequency lists
go run ./cmd/kc1train -n 2048,4096 -classes 8,12 -dev held-out.txt < sentences.txt   # compare settings
(cd tools && go run ./hanzic -freq dict.txt -out ../hanzi.txt)
```

Replacing a table changes the wire format, and needs a new `batchVer`.

Sources of the data:

- `models/`: made from sentences of [Tatoeba](https://tatoeba.org), CC BY 2.0 FR, enriched with conversational
  word frequencies from [FrequencyWords](https://github.com/hermitdave/FrequencyWords) (OpenSubtitles 2018).
  All of `testdata/heldout_*.txt` but the Chinese ones are Tatoeba sentences kept out of training.
- `hanzi.txt`: character pairs of [OpenCC](https://github.com/BYVoid/OpenCC) through
  [longbridgeapp/opencc](https://github.com/longbridgeapp/opencc), Apache-2.0, ordered by the word
  frequencies of [jieba](https://github.com/fxsjy/jieba), MIT.
