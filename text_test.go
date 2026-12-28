package kc1

import (
	"os"
	"strings"
	"testing"
)

func roundTrip(t *testing.T, ctx int, text string) int {
	t.Helper()
	enc := codec.EncodeText(ctx, text)
	dec, err := codec.DecodeText(ctx, enc)
	if err != nil {
		t.Fatalf("DecodeText(%q): %v", text, err)
	}
	if dec != text {
		t.Fatalf("roundtrip mismatch:\n got: %q\nwant: %q", dec, text)
	}
	return len(enc)
}

// None of the held-out lines were used to build the tables, unlike the short
// samples in codec_test.go. The Chinese ones were written by an LLM, the others
// are from tatoeba.org, with sentence numbers that are left out of training.
func TestHeldOutCompression(t *testing.T) {
	for _, tc := range []struct {
		file     string
		ctx      int
		minSaved float64
	}{
		{"testdata/heldout_zh.txt", CtxHanja, 0.55},
		{"testdata/heldout_zh_tw.txt", CtxHanja, 0.55},
		{"testdata/heldout_en.txt", CtxEnglish, 0.62},
		{"testdata/heldout_ja.txt", CtxJapanese, 0.70},
	} {
		data, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatal(err)
		}
		raw, packed := 0, 0
		worst := 1.0
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			n := roundTrip(t, tc.ctx, line)
			raw += len(line)
			packed += n
			worst = min(worst, 1-float64(n)/float64(len(line)))
		}
		saved := 1 - float64(packed)/float64(raw)
		t.Logf("%s: UTF-8=%dB -> KC1=%dB (%.1f%% saved, worst line %.1f%%)", tc.file, raw, packed, saved*100, worst*100)
		if saved < tc.minSaved {
			t.Errorf("%s: saved %.1f%%, want at least %.0f%%", tc.file, saved*100, tc.minSaved*100)
		}
	}
}

// Folding must never change the text, whichever way the scripts are mixed.
func TestHanziFoldingIsLossless(t *testing.T) {
	for _, text := range []string{
		"头发发现后面的皇后在里面", // one Simplified character for several Traditional ones
		"頭髮發現後面的皇后在裡面",
		"台湾臺灣台灣 着急著急 乾坤干净乾净",
		"简体和繁體混在一起，幾个几個",
		"国会は駅の広場です。発車します",
		"오늘 国会议事堂 갔다가 景福宮 갔어요 🙂 发票",
		"𠮷野家龘靐齉㗎", // outside the table
	} {
		for ctx := range 5 {
			roundTrip(t, ctx, text)
		}
	}
	// Every character of the table, alone and among characters that force folding.
	for _, e := range strings.Fields(hanziData) {
		for _, r := range e {
			roundTrip(t, CtxHanja, string(r))
			roundTrip(t, CtxHanja, "这个们"+string(r))
		}
	}
}

func FuzzTextRoundTrip(f *testing.F) {
	f.Add("头发发现 後面 20分。", uint8(2))
	f.Add("Hello THERE. it's 5pm! McDonald's? \x01\x04", uint8(3))
	f.Add("キャンプでヴァイオリンをギュッと、ーゕゖヷゐゑ㍿", uint8(4))
	f.Fuzz(func(t *testing.T, text string, ctx uint8) {
		roundTrip(t, int(ctx%5), strings.ToValidUTF8(text, ""))
	})
}

func TestKanaRoundTrip(t *testing.T) {
	for a := rune(0x3041); a <= 0x30FF; a++ {
		roundTrip(t, CtxJapanese, string(a))
		roundTrip(t, CtxJapanese, "き"+string(a)+"ギ"+string(a)+"ん")
	}
}

func TestDecodeGarbage(t *testing.T) {
	data := make([]byte, 40)
	seed := uint32(1)
	for range 20000 {
		for i := range data {
			seed = seed*1664525 + 1013904223
			data[i] = byte(seed >> 24)
		}
		for ctx := range 5 {
			_, _ = codec.DecodeText(ctx, data)
		}
		_, _ = codec.DecodeBatch(append([]byte{'K', 'C', batchVer, 3, 0}, data...))
	}
}

func BenchmarkEncode(b *testing.B) {
	for _, bc := range []struct {
		name string
		ctx  int
		text string
	}{
		{"zh", CtxHanja, "请问这附近有什么好吃的烤肉店吗？我们一共四个人，想找便宜一点的。"},
		{"en", CtxEnglish, "Is there a good barbecue place near here? There are four of us."},
		{"ja", CtxJapanese, "この近くに美味しい焼肉屋さんはありますか？四人です。"},
	} {
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				codec.EncodeText(bc.ctx, bc.text)
			}
		})
	}
}

func BenchmarkNew(b *testing.B) {
	for b.Loop() {
		New(Phrases{})
	}
}
