# kc1

Compresses short chat messages (tens of characters), where gzip or zstd make them larger.
Pure Go, no dependencies, no state between messages, always lossless for valid UTF-8.

```go
codec := kc1.New(kc1.Phrases{Latin: []string{"gyeongbokgung"}}) // ~100 ms: make one and keep it

data := codec.EncodeText(kc1.CtxEnglish, "Is there a pharmacy near here?")
text, err := codec.DecodeText(kc1.CtxEnglish, data)

packet := codec.EncodeBatch(kc1.CtxKo, messages) // many messages with their metadata
messages, err := codec.DecodeBatch(packet)
```

Both sides need the same version of the package and the same `Phrases`: the tables are the wire format.

## Results

Held-out sentences that were not used to build the tables, one message at a time
(`go test -v -run HeldOut`), against [rmw-utf8](https://github.com/rmw-link/rmw-utf8) 0.0.6:

| Text | UTF-8 | kc1 | rmw-utf8 |
| :-- | --: | --: | --: |
| Simplified Chinese (57 lines) | 4,790 B | 1,990 B (58.5% saved) | **1,493 B (68.8%)** |
| Traditional Chinese (30 lines) | 2,313 B | **911 B (60.6%)** | 985 B (57.4%) |
| English (300 lines) | 13,020 B | **4,161 B (68.0%)** | 5,890 B (54.8%) |
| Japanese (300 lines) | 17,461 B | **4,426 B (74.7%)** | 7,967 B (54.4%) |

## How it works

- **Chinese.** Both scripts share one table, ordered by frequency in Traditional form. Simplified text is
  folded: sent as Traditional characters after one symbol that has the decoder turn them back. The encoder
  folds only when that is shorter. The table has all 4,105 character pairs of OpenCC and the whole CJK basic
  block (U+4E00–U+9FFF); anything else is sent as a bare code point.
- **English.** A static dictionary of 4,096 words and word parts, split over the text by dynamic programming
  so that the result is the shortest there is. Codes depend on the preceding character, and the capital
  at the start of a sentence is left out.
- **Japanese.** The same with 2,048 words. Other kana are split into a base letter, its mark (dakuten,
  handakuten or small), and hiragana or katakana. A mark is only coded after a base that can carry one,
  with codes that depend on the base and on what is before it (a small ょ is likely after き).
- **Korean.** Common syllables and particles, and other syllables as initial, vowel and final.
- **Russian, Hindi, Thai.** Fixed-width windows. Other Latin-script languages share one table.
- English and Japanese messages carry one bit that says whether the model or the script tables were
  shorter.

## Building the tables

```sh
go run ./cmd/kc1train -lang en -n 4096 < sentences.txt > models/en.txt
(cd tools && go run ./hanzic -freq dict.txt -out ../hanzi.txt)
```

Replacing a table changes the wire format, and needs a new `batchVer`.

Sources of the data:

- `models/`: sentences of [Tatoeba](https://tatoeba.org), CC BY 2.0 FR. `testdata/heldout_en.txt` and
  `heldout_ja.txt` are such sentences too.
- `hanzi.txt`: character pairs of [OpenCC](https://github.com/BYVoid/OpenCC) through
  [longbridgeapp/opencc](https://github.com/longbridgeapp/opencc), Apache-2.0, ordered by the word
  frequencies of [jieba](https://github.com/fxsjy/jieba), MIT.
