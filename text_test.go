package kc1

import (
	"os"
	"strings"
	"sync"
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
// samples in codec_test.go. The Chinese ones were written by an LLM. The others
// are from tatoeba.org, with sentence numbers that are left out of training, and
// without those that nearly repeat a sentence of the training text.
func TestHeldOutCompression(t *testing.T) {
	for _, tc := range []struct {
		file     string
		ctx      int
		minSaved float64
	}{
		{"testdata/heldout_zh.txt", CtxChinese, 0.70},
		{"testdata/heldout_zh_tw.txt", CtxChineseTW, 0.68},
		{"testdata/heldout_tl.txt", CtxFilipino, 0.69},
		{"testdata/heldout_id.txt", CtxIndonesian, 0.73},
		{"testdata/heldout_ms.txt", CtxMalay, 0.72},
		{"testdata/heldout_en.txt", CtxEnglish, 0.67},
		{"testdata/heldout_ja.txt", CtxJapanese, 0.74},
		{"testdata/heldout_ru.txt", CtxRussian, 0.80},
		{"testdata/heldout_fr.txt", CtxFrench, 0.71},
		{"testdata/heldout_hi.txt", CtxHindi, 0.86},
		{"testdata/heldout_vi.txt", CtxVietnamese, 0.75},
		{"testdata/heldout_th.txt", CtxThai, 0.87},
		{"testdata/heldout_ko.txt", CtxKo, 0.73},
		{"testdata/heldout_es.txt", CtxSpanish, 0.72},
		{"testdata/heldout_de.txt", CtxGerman, 0.72},
		{"testdata/heldout_it.txt", CtxItalian, 0.72},
		{"testdata/heldout_pt.txt", CtxPortuguese, 0.72},
		{"testdata/heldout_tr.txt", CtxTurkish, 0.72},
		{"testdata/heldout_ar.txt", CtxArabic, 0.78},
		{"testdata/heldout_nl.txt", CtxDutch, 0.72},
		{"testdata/heldout_pl.txt", CtxPolish, 0.71},
		{"testdata/heldout_hu.txt", CtxHungarian, 0.71},
		{"testdata/heldout_fi.txt", CtxFinnish, 0.71},
		{"testdata/heldout_cs.txt", CtxCzech, 0.70},
		{"testdata/heldout_sv.txt", CtxSwedish, 0.70},
		{"testdata/heldout_ro.txt", CtxRomanian, 0.70},
		{"testdata/heldout_uk.txt", CtxUkrainian, 0.79},
		{"testdata/heldout_he.txt", CtxHebrew, 0.76},
		{"testdata/heldout_el.txt", CtxGreek, 0.76},
		{"testdata/heldout_fa.txt", CtxPersian, 0.76}} {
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

// Unsupported Unicode scripts must still compress cleanly via the universal
// Unicode block window fallback, losslessly.
func TestUniversalUnicodeFallback(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		minSaved float64
	}{
		{"greek", "Καλημέρα σας, πού είναι το παλάτι Γκιόνγκμποκγκουνγκ;", 0.58},
		{"hebrew", "שלום, כמה זמן ההמתנה לארמון גיונגבוקונג עכשיו?", 0.60},
		{"bengali", "এই কাছাকাছি ভালো কোনো রেস্তোরাঁ আছে কি না বলবেন?", 0.60},
		{"tamil", "இங்கே அருகில் நல்ல உணவகம் எங்கே இருக்கிறது?", 0.60},
		{"khmer", "តើនៅជិតនេះមានភោជនីយដ្ឋានឆ្ងាញ់ដែរឬទេ?", 0.60},
		{"myanmar", "ဒီနားမှာ စားကောင်းတဲ့ ဆိုင်ရှိလားခင်ဗျာ", 0.60},
		{"georgian", "გამარჯობა, სად არის უახლოესი მეტროს სადგური?", 0.72},
		{"armenian", "Բարև ձեզ, որտեղ է մոտակա մետրոյի կայարանը:", 0.55},
		{"lao", "ສະບາຍດີ ຢູ່ໃກ້ໆນີ້ມີຮ້ານອາຫານແຊບໆບໍ່", 0.60},
		{"amharic", "ወደ ጊዮንግቦክጉንግ ቤተ መንግሥት ለመግባት ምን ያህል ጊዜ ይጠብቃሉ?", 0.60},
		{"geez", "አቡነ ዘበሰማያት ይትቀደስ ስምከ ትምጻእ መንግሥትከ ወይኩን ፈቃድከ", 0.60},
		{"persian", "سلام، نزدیک اینجا رستوران خوب و ارزان کجاست؟", 0.55},
		{"urdu", "السلام علیکم، یہاں قریب کوئی اچھا ریسٹورنٹ ہے؟", 0.55},
		{"czech", "Dobrý den, jak dlouho se čeká na vstup do paláce Kjongbokkung?", 0.20},
		{"hungarian", "Jó napot, mennyi a várakozási idő a Kjongbokkung palotánál?", 0.20},
		{"romanian", "Bună ziua, cât durează așteptarea la palatul Gyeongbokgung?", 0.20},
	}
	for _, tc := range cases {
		n := roundTrip(t, CtxLatin, tc.text)
		saved := 1 - float64(n)/float64(len(tc.text))
		t.Logf("[%s] UTF-8=%dB -> KC1=%dB (%.1f%% saved)", tc.name, len(tc.text), n, saved*100)
		if saved < tc.minSaved {
			t.Errorf("%s: saved %.1f%%, want at least %.0f%%", tc.name, saved*100, tc.minSaved*100)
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
		for ctx := range numCtx {
			roundTrip(t, ctx, text)
		}
	}
	// Every character of the table, alone and among characters that force folding.
	for _, e := range strings.Fields(hanziData) {
		for _, r := range e {
			roundTrip(t, CtxHanja, string(r))
			roundTrip(t, CtxHanja, "这个们"+string(r))
			roundTrip(t, CtxChinese, string(r))
		}
	}
}

func FuzzTextRoundTrip(f *testing.F) {
	f.Add("头发发现 後面 20分。", uint8(2))
	f.Add("Hello THERE. it's 5pm! McDonald's? \x01\x04", uint8(3))
	f.Add("キャンプでヴァイオリンをギュッと、ーゕゖヷゐゑ㍿", uint8(4))
	f.Add("ÉCOLE. école İstanbul ǅ ß ẞ Привет, МИР. ça", uint8(11))
	f.Add("각힣ㅋㅋ ㅠ 뷁 \u1100\u1161\u11a8 \x05", uint8(1))
	f.Add("สวัสดี नमस्ते Tiếng Việt e\u0301", uint8(13))
	f.Fuzz(func(t *testing.T, text string, ctx uint8) {
		roundTrip(t, int(ctx%numCtx), strings.ToValidUTF8(text, ""))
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
		for ctx := range numCtx {
			_, _ = codec.DecodeText(ctx, data)
		}
		_, _ = codec.DecodeBatch(append([]byte{'K', 'C', batchVer, byte(data[0] % numCtx), 0}, data...))
	}
}

func BenchmarkEncode(b *testing.B) {
	for _, bc := range []struct {
		name string
		ctx  int
		text string
	}{
		{"zh", CtxChinese, "请问这附近有什么好吃的烤肉店吗？我们一共四个人，想找便宜一点的。"},
		{"en", CtxEnglish, "Is there a good barbecue place near here? There are four of us."},
		{"ja", CtxJapanese, "この近くに美味しい焼肉屋さんはありますか？四人です。"},
		{"ko", CtxKo, "이 근처에 맛있는 고깃집 있나요? 저희 네 명이에요."},
		{"ru", CtxRussian, "Здесь рядом есть хороший ресторан? Нас четверо."},
		{"th", CtxThai, "แถวนี้มีร้านหมูย่างอร่อยๆ ไหมคะ เรามากันสี่คน"},
	} {
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				codec.EncodeText(bc.ctx, bc.text)
			}
		})
	}
}

func TestCtxFor(t *testing.T) {
	for ctx, l := range languages {
		if l.code != "" && (CtxFor(l.code) != ctx || codec.model(ctx) == nil) {
			t.Errorf("no model for %q", l.code)
		}
	}
	if CtxFor("") != CtxLatin || CtxFor("xx") != CtxLatin {
		t.Error("an unknown language must have the Latin context")
	}
}

// Many goroutines may need a model at once.
func TestConcurrentFirstUse(t *testing.T) {
	c := New(Phrases{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if got, err := c.DecodeText(CtxThai, c.EncodeText(CtxThai, "สวัสดี")); err != nil || got != "สวัสดี" {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
	wg.Wait()
}

func BenchmarkNew(b *testing.B) {
	for b.Loop() {
		New(Phrases{})
	}
}

func BenchmarkWarm(b *testing.B) {
	for b.Loop() {
		New(Phrases{}).Warm()
	}
}
