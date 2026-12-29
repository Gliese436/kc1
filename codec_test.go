package kc1

import (
	"encoding/json"
	"testing"
)

var codec = New(Phrases{})

func TestEncodeDecodeTextLosslessAndCompression(t *testing.T) {
	cases := []struct {
		name string
		ctx  int
		text string
	}{
		{"korean_lounge", CtxKo, "지금 경복궁 대기 20분이에요. 한복 입고 가면 5분 만에 들어가요!"},
		{"korean_short", CtxKo, "근처에 점심 추천할 곳 있나요? 토속촌 삼계탕 가세요."},
		{"english_lounge", CtxEnglish, "The wait is 20 min right now. Go in through the east gate!"},
		{"hanja", CtxHanja, "光陵內森林 景福宮 待 20分"},
		{"mixed_scripts", CtxKo, "오늘 git으로 光陵內森林 기록 올림! wait 5 min 😊"},
		{"japanese_and_emoji", CtxJapanese, "今、景福宮の待ち時間は20分です。韓服で来たら5分で入れました！"},
		{"zh_cn", CtxChinese, "现在景福宫排队要等20分钟，穿韩服免费入场只要5分钟。"},
		{"zh_tw", CtxChineseTW, "現在景福宮排隊要等20分鐘，穿韓服免費入場只要5分鐘。"},
		{"filipino", CtxFilipino, "Gaano katagal ang pila sa Gyeongbokgung ngayon? 20 min daw."},
		{"indonesian", CtxIndonesian, "Berapa lama antrean di Gyeongbokgung sekarang? Sekitar 20 menit."},
		{"malay", CtxMalay, "Berapa lama barisan di Gyeongbokgung sekarang? Lebih kurang 20 minit."},
		{"russian", CtxRussian, "Сколько сейчас ждать в очереди во дворец Кёнбоккун? Примерно 20 минут."},
		{"french", CtxFrench, "Combien de temps faut-il attendre pour entrer au palais? Environ 20 minutes."},
		{"hindi", CtxHindi, "अभी ग्योंगबोकगुंग में कितनी देर इंतजार करना होगा? लगभग 20 मिनट।"},
		{"vietnamese", CtxVietnamese, "Bây giờ xếp hàng ở cung Cảnh Phúc mất bao lâu? Khoảng 20 phút."},
		{"thai", CtxThai, "ตอนนี้ต้องรอคิวที่พระราชวังเคียงบกนานแค่ไหน ประมาณ 20 นาที"},
		{"empty", CtxKo, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			enc := codec.EncodeText(tc.ctx, tc.text)
			dec, err := codec.DecodeText(tc.ctx, enc)
			if err != nil {
				t.Fatalf("DecodeText(%q): %v", tc.text, err)
			}
			if dec != tc.text {
				t.Fatalf("roundtrip mismatch:\n got: %q\nwant: %q", dec, tc.text)
			}
			if len(tc.text) > 0 {
				savedPct := (1.0 - float64(len(enc))/float64(len(tc.text))) * 100.0
				t.Logf("[%s] UTF-8=%dB -> KC1=%dB (%.1f%% saved)", tc.name, len(tc.text), len(enc), savedPct)
			}
		})
	}
}

func TestEncodeDecodeBatchCoalescingSavings(t *testing.T) {
	nowMs := int64(1798435200000)
	w20 := 20
	msgs := []BatchMessage{
		{ID: "m1", User: "Mika", Country: "JP", Gender: "F", Age: "20", Lang: "ko", Text: "지금 대기 얼마나 걸려요?", CreatedAtMs: nowMs},
		{ID: "m2", User: "Mika", Country: "JP", Gender: "F", Age: "20", Lang: "ko", Text: "한복 줄은 5분인가요?", CreatedAtMs: nowMs + 2000},
		{ID: "m3", User: "Guide", AI: true, Wait: &w20, Lang: "ko", Text: "지금 대기 20분이고 한복 줄은 5분이에요.", CreatedAtMs: nowMs + 3000},
		{ID: "m4", User: "Sofia", Country: "ES", Gender: "F", Age: "20", Lang: "en", Verified: true, Text: "The east gate is much faster right now!", CreatedAtMs: nowMs + 4000},
		{ID: "m5", User: "Wei", Country: "CN", Gender: "M", Age: "40", Lang: "zh", Text: "光陵內森林 景福宮 很好看", CreatedAtMs: nowMs + 5000},
	}

	rawJSON, _ := json.Marshal(msgs)
	packed := codec.EncodeBatch(CtxKo, msgs)

	decoded, err := codec.DecodeBatch(packed)
	if err != nil {
		t.Fatalf("DecodeBatch: %v", err)
	}
	if len(decoded) != len(msgs) {
		t.Fatalf("expected %d messages, got %d", len(msgs), len(decoded))
	}
	for i := range msgs {
		if decoded[i].ID != msgs[i].ID ||
			decoded[i].User != msgs[i].User ||
			decoded[i].Text != msgs[i].Text ||
			decoded[i].AI != msgs[i].AI ||
			decoded[i].Verified != msgs[i].Verified ||
			decoded[i].CreatedAtMs != msgs[i].CreatedAtMs {
			t.Fatalf("msg[%d] mismatch:\n got: %+v\nwant: %+v", i, decoded[i], msgs[i])
		}
		if (decoded[i].Wait == nil) != (msgs[i].Wait == nil) || (decoded[i].Wait != nil && *decoded[i].Wait != *msgs[i].Wait) {
			t.Fatalf("msg[%d] wait mismatch", i)
		}
	}

	savedPct := (1.0 - float64(len(packed))/float64(len(rawJSON))) * 100.0
	t.Logf("BATCH (5 msgs): JSON=%dB -> KC1 Binary=%dB (%.1f%% smaller)", len(rawJSON), len(packed), savedPct)
	if len(packed) >= len(rawJSON) {
		t.Fatalf("expected KC1 batch (%dB) to be smaller than JSON (%dB)", len(packed), len(rawJSON))
	}
}

func TestEncodeDecodeBatchSenderTable(t *testing.T) {
	nowMs := int64(1798435200000)
	// Alternating senders (A, B, C, A, B, C, A, B) exercise the batch-local sender table.
	msgs := []BatchMessage{
		{ID: "1", User: "Mika", Country: "JP", Gender: "F", Age: "20", Lang: "ko", Text: "지금 대기 얼마나 걸려요?", CreatedAtMs: nowMs},
		{ID: "2", User: "Sofia", Country: "ES", Gender: "F", Age: "20", Lang: "en", Verified: true, Text: "About 20 minutes right now!", CreatedAtMs: nowMs + 1000},
		{ID: "3", User: "Wei", Country: "CN", Gender: "M", Age: "30", Lang: "zh", Text: "穿韩服可以免费入场吗？😊", CreatedAtMs: nowMs + 2000},
		{ID: "4", User: "Mika", Country: "JP", Gender: "F", Age: "20", Lang: "ko", Text: "네 무료예요! 한복 줄은 5분이에요 😊", CreatedAtMs: nowMs + 3000},
		{ID: "5", User: "Sofia", Country: "ES", Gender: "F", Age: "20", Lang: "en", Verified: true, Text: "East gate is super fast!", CreatedAtMs: nowMs + 5000},
		{ID: "6", User: "Wei", Country: "CN", Gender: "M", Age: "30", Lang: "zh", Text: "谢谢！我马上过去。", CreatedAtMs: nowMs + 6000},
		{ID: "7", User: "Mika", Country: "JP", Gender: "F", Age: "20", Lang: "ko", Text: "조심히 오세요!", CreatedAtMs: nowMs + 7000},
		{ID: "8", User: "Sofia", Country: "ES", Gender: "F", Age: "20", Lang: "en", Verified: true, Text: "See you there!", CreatedAtMs: nowMs + 8000},
	}
	rawJSON, _ := json.Marshal(msgs)
	packed := codec.EncodeBatch(CtxKo, msgs)
	decoded, err := codec.DecodeBatch(packed)
	if err != nil {
		t.Fatalf("DecodeBatch: %v", err)
	}
	if len(decoded) != len(msgs) {
		t.Fatalf("got %d messages, want %d", len(decoded), len(msgs))
	}
	for i := range msgs {
		if decoded[i] != msgs[i] {
			t.Fatalf("msg[%d] mismatch:\n got: %+v\nwant: %+v", i, decoded[i], msgs[i])
		}
	}
	savedPct := (1.0 - float64(len(packed))/float64(len(rawJSON))) * 100.0
	t.Logf("BATCH alternating senders (8 msgs): JSON=%dB -> KC1=%dB (%.1f%% smaller)", len(rawJSON), len(packed), savedPct)
}

func TestEncodeDecodeBatchCrossMsgBackref(t *testing.T) {
	nowMs := int64(1798435200000)
	// Realistic multilingual tourist chat discussing Gyeongbokgung wait times and food.
	msgs := []BatchMessage{
		{ID: "1", User: "Mika", Country: "JP", Gender: "F", Age: "20", Lang: "ko", Text: "지금 경복궁 동문 대기 20분이에요! 한복 줄은 5분이에요.", CreatedAtMs: nowMs},
		{ID: "2", User: "Minjun", Country: "KR", Gender: "M", Age: "30", Lang: "ko", Text: "오 경복궁 동문 대기 20분이면 괜찮네요. 한복 줄은 5분이에요? 진짜 빠르다!", CreatedAtMs: nowMs + 2000},
		{ID: "3", User: "Sofia", Country: "ES", Gender: "F", Age: "20", Lang: "en", Verified: true, Text: "Gyeongbokgung east gate wait is 20 minutes right now!", CreatedAtMs: nowMs + 4000},
		{ID: "4", User: "Alex", Country: "US", Gender: "M", Age: "20", Lang: "en", Text: "Thanks! Heading to Gyeongbokgung east gate right now!", CreatedAtMs: nowMs + 6000},
		{ID: "5", User: "Wei", Country: "CN", Gender: "M", Age: "30", Lang: "zh", Text: "景福宫东门排队20分钟，穿韩服免费入场只要5分钟。", CreatedAtMs: nowMs + 8000},
		{ID: "6", User: "Lin", Country: "CN", Gender: "F", Age: "20", Lang: "zh", Text: "太好了！景福宫东门排队20分钟，我们马上穿韩服免费入场。", CreatedAtMs: nowMs + 9000},
		{ID: "7", User: "Mika", Country: "JP", Gender: "F", Age: "20", Lang: "ko", Text: "근처에 토속촌 삼계탕 추천해요! 경복궁 동문에서 가까워요.", CreatedAtMs: nowMs + 12000},
		{ID: "8", User: "Minjun", Country: "KR", Gender: "M", Age: "30", Lang: "ko", Text: "저도 토속촌 삼계탕 추천해요! 경복궁 동문에서 걸어서 5분이에요.", CreatedAtMs: nowMs + 15000},
	}
	rawJSON, _ := json.Marshal(msgs)
	packed := codec.EncodeBatch(CtxKo, msgs)
	decoded, err := codec.DecodeBatch(packed)
	if err != nil {
		t.Fatalf("DecodeBatch: %v", err)
	}
	if len(decoded) != len(msgs) {
		t.Fatalf("got %d messages, want %d", len(decoded), len(msgs))
	}
	for i := range msgs {
		if decoded[i] != msgs[i] {
			t.Fatalf("msg[%d] mismatch:\n got: %+v\nwant: %+v", i, decoded[i], msgs[i])
		}
	}
	// Compare packed batch size vs sum of individual EncodeText calls.
	indivText := 0
	for _, m := range msgs {
		indivText += len(codec.EncodeText(CtxFor(m.Lang), m.Text))
	}
	savedPct := (1.0 - float64(len(packed))/float64(len(rawJSON))) * 100.0
	t.Logf("BATCH cross-msg (8 msgs): JSON=%dB -> KC1=%dB (%.1f%% smaller; indiv texts alone=%dB)", len(rawJSON), len(packed), savedPct, indivText)
}

func BenchmarkDecode(b *testing.B) {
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
		data := codec.EncodeText(bc.ctx, bc.text)
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := codec.DecodeText(bc.ctx, data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
