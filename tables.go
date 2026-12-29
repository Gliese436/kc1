package kc1

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// --- 1. Latin table (T_LATIN) ---
// Lowercase a-z, SHIFT (next char upper), digits, common punctuation, space,
// high-frequency English bigrams / words+space, and context switches.
var latinTokens = []string{
	" ", "e", "t", "a", "o", "i", "n", "s", "r", "h", "l", "d", "c", "u", "m",
	"f", "p", "g", "w", "y", "b", "v", "k", "x", "j", "q", "z",
	"0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
	".", ",", "!", "?", ":", "-", "'", "/", "(", ")",
	// English high-frequency words/suffixes + space & bigrams.
	"the ", "to ", "is ", "in ", "it ", "for ", "of ", "and ", "at ", "on ",
	"min ", "wait ", "line ", "now ", "here ", "go ", "ing ", "er ",
	"th", "he", "in", "er", "an", "re", "on", "at", "en", "nd", "ti", "es", "or",
	// Filipino (tl), Indonesian (id), Malay (ms), French (fr), Vietnamese (vi) high-frequency tokens.
	"ang ", "mga ", "sa ", "ng ", "po ", "na ",
	"yang ", "dan ", "di ", "ke ", "ini ", "ada ", "tidak ", "menit ",
	"le ", "la ", "les ", "de ", "des ", "est ", "et ", "pour ",
	"và ", "của ", "là ", "có ", "không ", "ở ", "phút ",
	// Common Latin diacritics (fr / vi).
	"é", "è", "ê", "à", "ç", "ô", "ù",
	"đ", "ă", "â", "ơ", "ư",
	"á", "ả", "ã", "ạ", "ế", "ề", "ệ", "ố", "ồ", "ộ", "ớ", "ờ", "ợ", "ứ", "ừ", "ự", "í", "ì", "ị", "ú", "ù", "ụ", "ó", "ò", "ọ",
}

var latinWeights = []int{
	180, 120, 95, 85, 80, 75, 72, 68, 65, 60, 45, 42, 35, 32, 30,
	26, 24, 22, 22, 20, 18, 14, 12, 5, 5, 4, 4,
	20, 22, 22, 18, 16, 20, 14, 14, 14, 14,
	40, 32, 28, 30, 14, 12, 14, 10, 8, 8,
	55, 40, 42, 38, 32, 28, 28, 30, 24, 24,
	30, 32, 26, 24, 20, 20, 26, 22,
	40, 35, 34, 30, 28, 26, 25, 24, 22, 22, 20, 20, 20,
	// tl, id, ms, fr, vi words
	24, 20, 26, 24, 18, 24,
	26, 24, 28, 22, 22, 20, 18, 20,
	24, 24, 20, 26, 20, 22, 22, 18,
	22, 20, 22, 22, 22, 20, 20,
	// diacritics
	24, 18, 16, 18, 14, 14, 10,
	20, 16, 16, 16, 16,
	14, 12, 10, 12, 14, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 10, 12, 12, 12, 12,
}

const (
	latinSymShift     = 0 // offset after len(latinTokens)
	latinSymEscKo     = 1
	latinSymEscHanja  = 2
	latinSymEscScript = 3
	latinSymEscRaw    = 4
)

// --- 2. Korean table (T_KO) + Positional Jamo sub-tables (Choseong / Jungseong / Jongseong) ---
// High-frequency particle+space pairs (공백 흡수) & top open syllables (받침 없는 음절).
var koParticleSpace = []string{
	"은 ", "는 ", "이 ", "가 ", "을 ", "를 ", "도 ", "에 ", "고 ", "요 ",
	"서 ", "로 ", "의 ", "만 ", "다 ", "면 ", "지 ", "게 ", "어 ", "아 ",
	"해 ", "있 ", "분 ", "줄 ", "지금 ", "여기 ", "근처 ", "대기 ",
}

var koTopSyllables = []rune{
	'이', '가', '다', '고', '지', '에', '는', '하', '어', '아', '요', '서', '도', '로', '기', '사',
	'나', '라', '마', '바', '자', '차', '카', '타', '파', '보', '소', '오', '조', '호', '구', '누',
	'두', '루', '무', '부', '수', '우', '주', '후', '거', '너', '더', '러', '머', '버', '저', '허',
	'니', '디', '리', '미', '비', '시', '치', '피', '히', '그', '느', '드', '르', '스', '으', '의',
	'네', '게', '데', '세', '해', '돼', '와', '워', '야', '여', '유', '예', '내', '대', '배', '새',
}

// Hangul Jamo positional frequency weights (19 choseong, 21 jungseong, 28 jongseong).
var choWeights = []int{
	120, 25, 95, 75, 18, 70, 65, 55, 14, 110, 22, 160, 85, 14, 42, 28, 36, 32, 90,
}
var jungWeights = []int{
	160, 35, 18, 6, 95, 22, 42, 12, 85, 20, 6, 10, 24, 75, 12, 14, 10, 22, 70, 28, 140,
}
var jongWeights = []int{
	// index 0 = 받침 없음 (dominant!)
	320, 45, 6, 2, 90, 4, 5, 8, 75, 4, 4, 2, 2, 2, 2, 2, 40, 24, 2, 36, 18, 85, 12, 6, 4, 6, 6, 8,
}

var koPunct = []string{" ", ".", ",", "!", "?", "~", "ㅋ", "ㅎ"}

// --- 3. Hanja table (T_HANJA) + Cangjie fallback (5-bit radicals, 5-key terminator omission, singleton index omission) ---
// High-frequency CJK characters mapped directly to compact IDs.
var hanjaTop = []rune{
	'的', '一', '是', '不', '了', '在', '人', '有', '我', '他', '这', '个', '们', '中', '来', '上',
	'大', '为', '和', '国', '地', '到', '以', '说', '时', '要', '就', '出', '会', '可', '也', '你',
	'对', '生', '能', '而', '子', '那', '得', '于', '着', '下', '自', '之', '年', '过', '发', '后',
	'作', '里', '用', '道', '行', '所', '然', '家', '种', '事', '成', '方', '多', '经', '么', '去',
	'法', '学', '如', '都', '同', '现', '当', '没', '动', '面', '起', '看', '定', '天', '分', '还',
	'进', '好', '小', '部', '其', '些', '主', '样', '理', '心', '她', '本', '前', '开', '但', '因',
	'只', '从', '想', '实', '日', '军', '者', '意', '无', '力', '它', '与', '长', '把', '机', '十',
	'民', '第', '公', '此', '已', '工', '使', '情', '明', '性', '知', '全', '三', '又', '关', '点',
	// Tourism & Korean/Japanese/Chinese (Simplified + Traditional TW) common spot Kanji/Hanja.
	'景', '福', '宮', '宫', '広', '蔵', '广', '市', '場', '场', '弘', '韓', '韩', '服', '待', '等',
	'鐘', '钟', '入', '門', '门', '正', '東', '东', '北', '南', '西', '食', '茶', '店', '駅',
	'站', '番', '口', '無', '无', '料', '免', '費', '费', '予', '約', '约', '夜', '今', '何', '見',
	'吃', '排', '隊', '队', '近', '附', '推', '薦', '荐', '美', '味', '現', '金', '銀',
	// Traditional Chinese (zh-TW) high-frequency characters.
	'這', '個', '們', '來', '為', '國', '說', '時', '會', '對', '過', '發', '後', '裡', '種', '經',
	'麼', '學', '當', '沒', '動', '還', '進', '點', '關', '請', '問', '幾', '穿', '體', '驗', '預',
	'廣', '機', '車', '號', '邊', '較', '少', '久', '需', '嗎', '呢', '吧', '很', '快', '人', '多',
}

type codecTables struct {
	// Latin
	latinHuff    *huffTable
	latinTokens  []string
	latinTokMap  map[string]int
	latinMaxLen  int
	latinBaseEsc int

	// Korean
	koHuff         *huffTable
	koChoHuff      *huffTable
	koJungHuff     *huffTable
	koJongHuff     *huffTable
	koPhrases      []string
	koPhraseMap    map[string]int
	koPhraseMaxL   int
	koSylMap       map[rune]int
	koPunctMap     map[string]int
	koSymJamo      int
	koSymEscLat    int
	koSymEscHanj   int
	koSymEscScript int
	koSymEscRaw    int

	// Hanja
	hanjaHuff         *huffTable
	hanjaPhrases      []string
	hanjaPhraseMap    map[string]int
	hanjaPhraseMaxL   int
	hanzi             *hanziTable
	hanjaSymSpace     int
	hanjaSymEscLat    int
	hanjaSymEscKo     int
	hanjaSymEscScript int
	hanjaSymEscRaw    int
	hanjaSymFold      int // the rest of the message is folded Simplified Chinese

}

func newCodecTables(p Phrases) *codecTables {
	koDom, latDom, hanDom := p.Korean, p.Latin, p.Han

	t := &codecTables{
		latinTokMap:    make(map[string]int, len(latinTokens)+len(latDom)),
		koPhraseMap:    make(map[string]int, len(koParticleSpace)+len(koDom)),
		koSylMap:       make(map[rune]int, len(koTopSyllables)),
		koPunctMap:     make(map[string]int, len(koPunct)),
		hanjaPhraseMap: make(map[string]int, len(hanDom)),
	}

	// 1. Build Latin table (base tokens + phrases).
	t.latinTokens = append([]string(nil), latinTokens...)
	latW := append([]int(nil), latinWeights...)
	for i, tok := range t.latinTokens {
		t.latinTokMap[tok] = i
		if len(tok) > t.latinMaxLen {
			t.latinMaxLen = len(tok)
		}
	}
	for _, dp := range latDom {
		if _, exists := t.latinTokMap[dp]; exists {
			continue
		}
		idx := len(t.latinTokens)
		t.latinTokens = append(t.latinTokens, dp)
		t.latinTokMap[dp] = idx
		if len(dp) > t.latinMaxLen {
			t.latinMaxLen = len(dp)
		}
		latW = append(latW, 24)
	}
	t.latinBaseEsc = len(t.latinTokens)
	latW = append(latW, 35, 18, 12, 16, 10) // SHIFT, ESC_KO, ESC_HANJA, ESC_SCRIPT, ESC_RAW
	t.latinHuff = buildCanonicalHuffman(latW, true)

	// 2. Build Korean main table (particle+space + phrases + top open syllables + Jamo).
	var koW []int
	addKoPhrase := func(p string, w int) {
		if _, exists := t.koPhraseMap[p]; exists {
			return
		}
		idx := len(t.koPhrases)
		t.koPhrases = append(t.koPhrases, p)
		t.koPhraseMap[p] = idx
		if len(p) > t.koPhraseMaxL {
			t.koPhraseMaxL = len(p)
		}
		koW = append(koW, w)
	}
	for i, ps := range koParticleSpace {
		addKoPhrase(ps, 55-i/2)
	}
	for _, dp := range koDom {
		addKoPhrase(dp, 36)
	}
	sylOffset := len(koW)
	for i, r := range koTopSyllables {
		t.koSylMap[r] = sylOffset + i
		koW = append(koW, 48-i/3)
	}
	punctOffset := len(koW)
	for i, p := range koPunct {
		t.koPunctMap[p] = punctOffset + i
		w := 30
		if p == " " {
			w = 130
		}
		koW = append(koW, w)
	}
	t.koSymJamo = len(koW)
	koW = append(koW, 240) // decomposed Hangul syllable prefix (followed by cho/jung/jong sub-tables)
	t.koSymEscLat = len(koW)
	koW = append(koW, 20)
	t.koSymEscHanj = len(koW)
	koW = append(koW, 12)
	t.koSymEscScript = len(koW)
	koW = append(koW, 14)
	t.koSymEscRaw = len(koW)
	koW = append(koW, 12)

	t.koHuff = buildCanonicalHuffman(koW, true)
	t.koChoHuff = buildCanonicalHuffman(choWeights, true)
	t.koJungHuff = buildCanonicalHuffman(jungWeights, true)
	t.koJongHuff = buildCanonicalHuffman(jongWeights, true)

	// 3. Build Hanja table (domain phrases in both Chinese scripts, punctuation and
	// digits, then the characters by frequency).
	t.hanzi = newHanziTable()
	var hanjaW []int
	addHanja := func(s string, w int) {
		if _, dup := t.hanjaPhraseMap[s]; dup {
			return
		}
		t.hanjaPhraseMap[s] = len(t.hanjaPhrases)
		t.hanjaPhrases = append(t.hanjaPhrases, s)
		t.hanjaPhraseMaxL = max(t.hanjaPhraseMaxL, len(s))
		hanjaW = append(hanjaW, w)
	}
	for _, hp := range hanDom {
		addHanja(hp, 1000)
		addHanja(strings.Map(func(r rune) rune {
			if trad, ok := t.hanzi.foldTo[r]; ok {
				return trad
			}
			return r
		}, hp), 1000)
	}
	for _, l := range hanjaLiterals {
		addHanja(l.s, l.weight)
	}
	for rank := range t.hanzi.chars {
		hanjaW = append(hanjaW, t.hanzi.weight(rank))
	}
	control := func(w int) int {
		hanjaW = append(hanjaW, w)
		return len(hanjaW) - 1
	}
	t.hanjaSymSpace = control(20000)
	t.hanjaSymEscLat = control(15000)
	t.hanjaSymEscKo = control(15000)
	t.hanjaSymEscScript = control(40000)
	t.hanjaSymEscRaw = control(5000)
	t.hanjaSymFold = control(30000)
	t.hanjaHuff = buildCanonicalHuffman(hanjaW, true)

	return t
}

func isHangulSyllable(r rune) bool {
	return r >= 0xAC00 && r <= 0xD7A3
}

func isCJKUnified(r rune) bool {
	return (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x20000 && r <= 0x3FFFF)
}

func isLatinLike(r rune) bool {
	if r < 128 {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
	}
	return false
}

func (t *codecTables) switchContext(w *bitWriter, curCtx, targetCtx int) int {
	if curCtx == targetCtx {
		return curCtx
	}
	switch curCtx {
	case CtxLatin:
		if targetCtx == CtxKo {
			t.latinHuff.encode(w, t.latinBaseEsc+latinSymEscKo)
		} else {
			t.latinHuff.encode(w, t.latinBaseEsc+latinSymEscHanja)
		}
	case CtxKo:
		if targetCtx == CtxLatin {
			t.koHuff.encode(w, t.koSymEscLat)
		} else {
			t.koHuff.encode(w, t.koSymEscHanj)
		}
	case CtxHanja:
		if targetCtx == CtxLatin {
			t.hanjaHuff.encode(w, t.hanjaSymEscLat)
		} else {
			t.hanjaHuff.encode(w, t.hanjaSymEscKo)
		}
	}
	return targetCtx
}

func (t *codecTables) encodeEscScript(w *bitWriter, curCtx int, scriptID int) {
	switch curCtx {
	case CtxLatin:
		t.latinHuff.encode(w, t.latinBaseEsc+latinSymEscScript)
	case CtxKo:
		t.koHuff.encode(w, t.koSymEscScript)
	case CtxHanja:
		t.hanjaHuff.encode(w, t.hanjaSymEscScript)
	}
	w.WriteBits(uint32(scriptID&7), 3)
}

func (t *codecTables) encodeRaw(w *bitWriter, curCtx int, r rune) {
	switch curCtx {
	case CtxLatin:
		t.latinHuff.encode(w, t.latinBaseEsc+latinSymEscRaw)
	case CtxKo:
		t.koHuff.encode(w, t.koSymEscRaw)
	case CtxHanja:
		t.hanjaHuff.encode(w, t.hanjaSymEscRaw)
	}
	// Compact Latin-1 / Latin Extended-A + Romanian (U+00C0..U+017F, U+0218..U+021B) in 9 bits,
	// Emoji (U+1F300..U+1FAFF) in 13 bits, full Unicode in 23 bits.
	if r >= 0x00C0 && r <= 0x017F {
		w.WriteBits(1, 1)
		w.WriteBits(uint32(r-0x00C0), 8)
		return
	}
	if r >= 0x0218 && r <= 0x021B {
		w.WriteBits(1, 1)
		w.WriteBits(uint32(192+(r-0x0218)), 8)
		return
	}
	if r >= 0x1F300 && r < 0x1F300+1<<11 {
		w.WriteBits(0b01, 2)
		w.WriteBits(uint32(r-0x1F300), 11)
		return
	}
	w.WriteBits(0b00, 2)
	writeRawRune(w, r)
}

func readTableRawRune(r *bitReader) (rune, error) {
	lat, err := r.ReadBit()
	if err != nil {
		return 0, err
	}
	if lat == 1 {
		v, err := r.ReadBits(8)
		if err != nil {
			return 0, err
		}
		if v < 192 {
			return rune(0x00C0 + v), nil
		}
		if v < 196 {
			return rune(0x0218 + (v - 192)), nil
		}
		return 0, errors.New("invalid compact latin-ext code")
	}
	em, err := r.ReadBit()
	if err != nil {
		return 0, err
	}
	if em == 1 {
		v, err := r.ReadBits(11)
		if err != nil {
			return 0, err
		}
		return rune(0x1F300 + v), nil
	}
	return readRawRune(r)
}

func (t *codecTables) encodeTextInto(w *bitWriter, startCtx int, text string) {
	ctx := startCtx
	fold := t.shouldFold(text)
	foldSent := false
	i := 0
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])

		// 1. Korean path: domain phrase / particle+space absorption, top open syllables, or positional Jamo.
		if isHangulSyllable(r) {
			ctx = t.switchContext(w, ctx, CtxKo)
			matched := false
			maxL := min(t.koPhraseMaxL, len(text)-i)
			for l := maxL; l >= size+1; l-- {
				if sym, ok := t.koPhraseMap[text[i:i+l]]; ok {
					t.koHuff.encode(w, sym)
					i += l
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			if sym, ok := t.koSylMap[r]; ok {
				t.koHuff.encode(w, sym)
				i += size
				continue
			}
			// Decompose Hangul syllable into positional (Choseong, Jungseong, Jongseong).
			code := int(r - 0xAC00)
			cho := code / (21 * 28)
			jung := (code % (21 * 28)) / 28
			jong := code % 28
			t.koHuff.encode(w, t.koSymJamo)
			t.koChoHuff.encode(w, cho)
			t.koJungHuff.encode(w, jung)
			t.koJongHuff.encode(w, jong)
			i += size
			continue
		}

		// 2. Hanja path: domain CJK phrase, or character by frequency.
		if isCJKUnified(r) {
			matched := false
			maxL := min(t.hanjaPhraseMaxL, len(text)-i)
			for l := maxL; l >= size+1; l-- {
				if sym, ok := t.hanjaPhraseMap[text[i:i+l]]; ok {
					ctx = t.switchContext(w, ctx, CtxHanja)
					t.hanjaHuff.encode(w, sym)
					i += l
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			if idx, ok := t.hanzi.code(r, fold); ok {
				ctx = t.switchContext(w, ctx, CtxHanja)
				if fold && !foldSent {
					t.hanjaHuff.encode(w, t.hanjaSymFold)
					foldSent = true
				}
				t.hanjaHuff.encode(w, len(t.hanjaPhrases)+idx)
				i += size
				continue
			}
			t.encodeRaw(w, ctx, r)
			i += size
			continue
		}

		// 2.5. Compact script window runs (Japanese Kana, Russian Cyrillic, Hindi Devanagari, Thai).
		if sid := detectCompactScript(r); sid >= 0 {
			t.encodeEscScript(w, ctx, sid)
			for i < len(text) {
				nr, nsize := utf8.DecodeRuneInString(text[i:])
				code, width, ok := encodeScriptRune(sid, nr)
				if !ok {
					break
				}
				w.WriteBits(code, width)
				i += nsize
			}
			term, width := scriptTerminator(sid)
			w.WriteBits(term, width)
			continue
		}

		// 3. Space / shared punctuation: stay in current context when supported.
		if r == ' ' {
			switch ctx {
			case CtxLatin:
				t.latinHuff.encode(w, t.latinTokMap[" "])
			case CtxKo:
				t.koHuff.encode(w, t.koPunctMap[" "])
			case CtxHanja:
				t.hanjaHuff.encode(w, t.hanjaSymSpace)
			}
			i += size
			continue
		}
		if ctx == CtxKo {
			if sym, ok := t.koPunctMap[string(r)]; ok {
				t.koHuff.encode(w, sym)
				i += size
				continue
			}
		}

		if ctx == CtxHanja {
			if sym, ok := t.hanjaPhraseMap[text[i:i+size]]; ok {
				t.hanjaHuff.encode(w, sym)
				i += size
				continue
			}
		}

		// 4. Latin / ASCII path: greedy word+space, domain phrase & bigram match, SHIFT for uppercase/TitleCase.
		if isLatinLike(r) {
			ctx = t.switchContext(w, ctx, CtxLatin)
			if unicode.IsUpper(r) {
				// Try TitleCase match against domain phrases/words (e.g. "Gwangjang")
				// by emitting SHIFT + lowercase token (decoder uppercases only the first byte).
				t.latinHuff.encode(w, t.latinBaseEsc+latinSymShift)
				firstLower := byte(unicode.ToLower(r))
				maxL := min(t.latinMaxLen, len(text)-i)
				matched := false
				for l := maxL; l >= 2; l-- {
					cand := string(firstLower) + text[i+1:i+l]
					if sym, ok := t.latinTokMap[cand]; ok {
						t.latinHuff.encode(w, sym)
						i += l
						matched = true
						break
					}
				}
				if matched {
					continue
				}
				t.latinHuff.encode(w, t.latinTokMap[string(firstLower)])
				i += size
				continue
			}
			matched := false
			maxL := min(t.latinMaxLen, len(text)-i)
			for l := maxL; l >= 2; l-- {
				if sym, ok := t.latinTokMap[text[i:i+l]]; ok {
					t.latinHuff.encode(w, sym)
					i += l
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			if sym, ok := t.latinTokMap[text[i:i+1]]; ok {
				t.latinHuff.encode(w, sym)
				i++
				continue
			}
		}

		// Check extended Latin (French/Vietnamese diacritics or ASCII punctuation) in Latin table.
		if unicode.IsLetter(r) || r < 128 {
			// Try multi-byte Latin token (e.g., Vietnamese "và ", "ở ", "đang ") first.
			maxL := min(t.latinMaxLen, len(text)-i)
			matched := false
			for l := maxL; l >= size; l-- {
				if sym, ok := t.latinTokMap[text[i:i+l]]; ok {
					ctx = t.switchContext(w, ctx, CtxLatin)
					t.latinHuff.encode(w, sym)
					i += l
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}

		// 5. Ge'ez/Amharic abugida decomposition & classical alphabet zero-table Huffman.
		if isGeezRune(r) {
			t.encodeEscScript(w, ctx, scriptGeez)
			i += encodeGeezRun(w, text[i:])
			continue
		}
		if cid := detectClassicalScript(r); cid >= 0 {
			t.encodeEscScript(w, ctx, scriptClassical)
			i += encodeClassicalRun(w, cid, text[i:])
			continue
		}

		// 5.5. Algebraic universal Unicode window fallback (Tight 5..8-bit or Adaptive-MTF-16)
		// for any other unsupported script (Bengali, Tamil, Khmer, Myanmar, Lao, etc.).
		if r >= 0x80 {
			if plan, ok := planUnicodeWindow(text[i:]); ok {
				t.encodeEscScript(w, ctx, plan.scriptID)
				encodeUnicodeWindow(w, plan, text[i:i+plan.byteLen])
				i += plan.byteLen
				continue
			}
		}

		// 6. Fallback raw rune (isolated emoji, rare symbols) — 100% lossless.
		t.encodeRaw(w, ctx, r)
		i += size
	}
}

// decodeNextToken decodes one symbol. fold is the message's folding state, which
// starts false and which a fold symbol sets.
func (t *codecTables) decodeNextToken(br *bitReader, ctx int, fold *bool) (string, int, error) {
	switch ctx {
	case CtxLatin:
		sym, err := t.latinHuff.decode(br)
		if err != nil {
			return "", ctx, err
		}
		if sym < len(t.latinTokens) {
			return t.latinTokens[sym], ctx, nil
		}
		switch sym - t.latinBaseEsc {
		case latinSymShift:
			nextSym, err := t.latinHuff.decode(br)
			if err != nil {
				return "", ctx, err
			}
			if nextSym >= len(t.latinTokens) {
				return "", ctx, errors.New("invalid shifted latin symbol")
			}
			tok := t.latinTokens[nextSym]
			if len(tok) == 0 {
				return "", ctx, nil
			}
			// Uppercase only the leading ASCII letter so SHIFT works for both single chars and TitleCase domain phrases.
			b := []byte(tok)
			if b[0] >= 'a' && b[0] <= 'z' {
				b[0] -= 'a' - 'A'
			}
			return string(b), ctx, nil
		case latinSymEscKo:
			return "", CtxKo, nil
		case latinSymEscHanja:
			return "", CtxHanja, nil
		case latinSymEscScript:
			s, err := decodeScriptRun(br)
			return s, ctx, err
		case latinSymEscRaw:
			ru, err := readTableRawRune(br)
			if err != nil {
				return "", ctx, err
			}
			return string(ru), ctx, nil
		}
		return "", ctx, errors.New("unknown latin escape")

	case CtxKo:
		sym, err := t.koHuff.decode(br)
		if err != nil {
			return "", ctx, err
		}
		if sym < len(t.koPhrases) {
			return t.koPhrases[sym], ctx, nil
		}
		sylStart := len(t.koPhrases)
		if sym < sylStart+len(koTopSyllables) {
			return string(koTopSyllables[sym-sylStart]), ctx, nil
		}
		punctStart := sylStart + len(koTopSyllables)
		if sym < punctStart+len(koPunct) {
			return koPunct[sym-punctStart], ctx, nil
		}
		switch sym {
		case t.koSymJamo:
			cho, err := t.koChoHuff.decode(br)
			if err != nil {
				return "", ctx, err
			}
			jung, err := t.koJungHuff.decode(br)
			if err != nil {
				return "", ctx, err
			}
			jong, err := t.koJongHuff.decode(br)
			if err != nil {
				return "", ctx, err
			}
			ru := rune(0xAC00 + (cho*21+jung)*28 + jong)
			return string(ru), ctx, nil
		case t.koSymEscLat:
			return "", CtxLatin, nil
		case t.koSymEscHanj:
			return "", CtxHanja, nil
		case t.koSymEscScript:
			s, err := decodeScriptRun(br)
			return s, ctx, err
		case t.koSymEscRaw:
			ru, err := readTableRawRune(br)
			if err != nil {
				return "", ctx, err
			}
			return string(ru), ctx, nil
		}
		return "", ctx, errors.New("unknown korean symbol")

	case CtxHanja:
		sym, err := t.hanjaHuff.decode(br)
		if err != nil {
			return "", ctx, err
		}
		if sym < len(t.hanjaPhrases) {
			return t.hanjaPhrases[sym], ctx, nil
		}
		singleStart := len(t.hanjaPhrases)
		if sym < singleStart+len(t.hanzi.chars) {
			r := t.hanzi.chars[sym-singleStart]
			if *fold {
				r = t.hanzi.unfold(r)
			}
			return string(r), ctx, nil
		}
		switch sym {
		case t.hanjaSymFold:
			*fold = true
			return "", ctx, nil
		case t.hanjaSymSpace:
			return " ", ctx, nil
		case t.hanjaSymEscLat:
			return "", CtxLatin, nil
		case t.hanjaSymEscKo:
			return "", CtxKo, nil
		case t.hanjaSymEscScript:
			s, err := decodeScriptRun(br)
			return s, ctx, err
		case t.hanjaSymEscRaw:
			ru, err := readTableRawRune(br)
			if err != nil {
				return "", ctx, err
			}
			return string(ru), ctx, nil
		}
		return "", ctx, errors.New("unknown hanja symbol")
	}
	return "", ctx, errors.New("invalid codec context")
}
