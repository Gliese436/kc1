package kc1

import (
	"errors"
	"math/bits"
	"strings"
	"unicode/utf8"
)

// Compact zero-table script window modes for non-Latin/non-Hangul/non-Hanja scripts:
// fixed windows for Kana, Cyrillic, Devanagari, Thai, plus algebraic universal
// Unicode block windows (Tight min..max 5..8-bit packing and Adaptive-Width MTF-16)
// so ANY Unicode script compresses at 50-70% without language tables.
const (
	scriptKana         = 0 // Hiragana U+3040..U+309F (0..95), Katakana U+30A0..U+30FF (96..191), 8 bits/char, 0xFF=end
	scriptCyrillic     = 1 // Cyrillic U+0410..U+044F (0..63), ё=64, Ё=65, space=66, .=67, ,=68, ?=69, !=70, 7 bits/char, 127=end
	scriptDevanagari   = 2 // Devanagari U+0900..U+097F (0..125), space=126, 7 bits/char, 127=end
	scriptThai         = 3 // Thai U+0E01..U+0E7E (1..126), space=0, 7 bits/char, 127=end
	scriptUnicodeTight = 4 // Algebraic min..max tight window (5..8 bits/char)
	scriptUnicodeMTF   = 5 // Algebraic min..max + Adaptive-Width MTF-16 (1..5 bits/hit)
	scriptClassical    = 6 // Zero-table frequency-ordered Huffman (Greek, Armenian, Hebrew, Georgian, Arabic/Persian/Urdu)
	scriptGeez         = 7 // Ge'ez/Amharic abugida (consonant_row + vowel_order) Huffman decomposition
)

const (
	classicalGreek    = 0
	classicalArmenian = 1
	classicalHebrew   = 2
	classicalGeorgian = 3
	classicalArabic   = 4
)

const classicalPunct = ",.?!;:-"

var classicalAlphabets = [5]string{
	classicalGreek:    " αεοιντσρηυπκμλδγάωέίόύήώςχθφβξζψϋϊ",
	classicalArmenian: " անեիրսոկտմըդհլւվգպյբզէցշքչթխծձղճջռփժօֆև",
	classicalHebrew:   " יוהלמרתאנבשעכדקפצגסחטזךםןףץ",
	classicalGeorgian: " აიესრნომთლდკბგუვზცწხშჩტპყძჭჯღფქჟჰ",
	classicalArabic:   " ایينمرودتبهسكلقشفزجعحخغصضطظثذپچژگکأإآةؤئٹڈڑںہھۓےى،؟",
}

type classicalCoder struct {
	syms     []rune
	symMap   map[rune]int
	shiftSym int
	endSym   int
	huff     *huffTable
}

var classicalCoders [5]*classicalCoder

// Ge'ez/Ethiopic abugida (U+1200..U+137F): rune = 0x1200 + row*8 + order.
var geezTopRows = []rune{
	0x1208, 0x1218, 0x1260, 0x1270, 0x1290, 0x12A0, 0x12A8, 0x12C8,
	0x12E8, 0x12F0, 0x1308, 0x1228, 0x1230, 0x1200, 0x1240, 0x1210,
	0x1220, 0x12D8, 0x12D0, 0x1320, 0x1348, 0x1238, 0x1278, 0x1280,
	0x1338, 0x1268, 0x1298, 0x12B8, 0x12E0, 0x1300, 0x1328, 0x1330,
	0x1340, 0x1350,
}

const geezPunct = ".,?!:;።፣፤"

var geezCoder struct {
	syms      []rune // ' ', punct..., 0 (END), then 48 consonant row bases (0x1200..0x1378 step 8)
	punctMap  map[rune]int
	rowMap    [48]int
	endSym    int
	rowStart  int
	rowHuff   *huffTable
	orderHuff *huffTable
}

func init() {
	for id, alpha := range classicalAlphabets {
		seen := make(map[rune]bool, 64)
		var syms []rune
		var weights []int
		add := func(r rune, w int) {
			if seen[r] {
				return
			}
			seen[r] = true
			syms = append(syms, r)
			weights = append(weights, w)
		}
		rank := 0
		for _, r := range alpha {
			if r == ' ' {
				add(r, 180)
			} else {
				// Exact integer approximation of Zipf decay (mirrors JS identically).
				w := max(2, 1400/(rank*10+15))
				add(r, w)
				rank++
			}
		}
		for _, r := range classicalPunct {
			add(r, 12)
		}
		shiftSym := len(syms)
		syms = append(syms, 0)
		weights = append(weights, 18)
		endSym := len(syms)
		syms = append(syms, 0)
		weights = append(weights, 12)

		sm := make(map[rune]int, len(syms))
		for i, r := range syms {
			if r != 0 {
				sm[r] = i
			}
		}
		classicalCoders[id] = &classicalCoder{
			syms:     syms,
			symMap:   sm,
			shiftSym: shiftSym,
			endSym:   endSym,
			huff:     buildCanonicalHuffman(weights, false),
		}
	}

	// Build Ge'ez abugida (consonant_row + vowel_order) Huffman tables.
	geezCoder.punctMap = make(map[rune]int, 16)
	var gSyms []rune
	var gWeights []int
	gSyms = append(gSyms, ' ')
	gWeights = append(gWeights, 220)
	geezCoder.punctMap[' '] = 0
	for _, r := range geezPunct {
		geezCoder.punctMap[r] = len(gSyms)
		gSyms = append(gSyms, r)
		gWeights = append(gWeights, 12)
	}
	geezCoder.endSym = len(gSyms)
	gSyms = append(gSyms, 0)
	gWeights = append(gWeights, 15)
	geezCoder.rowStart = len(gSyms)

	var seenRow [48]bool
	rank := 0
	addRow := func(base rune) {
		idx := int((base - 0x1200) >> 3)
		if seenRow[idx] {
			return
		}
		seenRow[idx] = true
		geezCoder.rowMap[idx] = len(gSyms)
		gSyms = append(gSyms, base)
		gWeights = append(gWeights, max(2, 1400/(rank*10+15)))
		rank++
	}
	for _, b := range geezTopRows {
		addRow(b)
	}
	for b := rune(0x1200); b < 0x1380; b += 8 {
		addRow(b)
	}
	geezCoder.syms = gSyms
	geezCoder.rowHuff = buildCanonicalHuffman(gWeights, false)
	// Vowel order weights: 0=ä, 1=u, 2=i, 3=a, 4=e, 5=ə, 6=o, 7=wa
	geezCoder.orderHuff = buildCanonicalHuffman([]int{280, 70, 95, 160, 45, 310, 45, 20}, false)
}

func isGeezRune(r rune) bool { return r >= 0x1200 && r <= 0x137F }

func encodeGeezRun(w *bitWriter, text string) int {
	pos := 0
	for pos < len(text) {
		r, sz := utf8.DecodeRuneInString(text[pos:])
		if isGeezRune(r) {
			rowIdx := int((r - 0x1200) >> 3)
			order := int((r - 0x1200) & 7)
			geezCoder.rowHuff.encode(w, geezCoder.rowMap[rowIdx])
			geezCoder.orderHuff.encode(w, order)
			pos += sz
			continue
		}
		if sym, ok := geezCoder.punctMap[r]; ok {
			geezCoder.rowHuff.encode(w, sym)
			pos += sz
			continue
		}
		break
	}
	geezCoder.rowHuff.encode(w, geezCoder.endSym)
	return pos
}

func decodeGeezRun(r *bitReader) (string, error) {
	var out strings.Builder
	for {
		sym, err := geezCoder.rowHuff.decode(r)
		if err != nil {
			return "", err
		}
		if sym == geezCoder.endSym {
			return out.String(), nil
		}
		if sym < geezCoder.rowStart {
			out.WriteRune(geezCoder.syms[sym])
			continue
		}
		order, err := geezCoder.orderHuff.decode(r)
		if err != nil {
			return "", err
		}
		out.WriteRune(geezCoder.syms[sym] + rune(order))
	}
}

func classicalFold(id int, r rune) (base rune, shifted bool) {
	switch id {
	case classicalGreek:
		if r >= 0x0391 && r <= 0x03A9 && r != 0x03A2 {
			return r + 0x20, true
		}
		switch r {
		case 'Ά':
			return 'ά', true
		case 'Έ':
			return 'έ', true
		case 'Ή':
			return 'ή', true
		case 'Ί':
			return 'ί', true
		case 'Ό':
			return 'ό', true
		case 'Ύ':
			return 'ύ', true
		case 'Ώ':
			return 'ώ', true
		}
	case classicalArmenian:
		if r >= 0x0531 && r <= 0x0556 {
			return r + 0x30, true
		}
	}
	return r, false
}

func classicalUnfold(id int, r rune) (rune, bool) {
	switch id {
	case classicalGreek:
		if r >= 0x03B1 && r <= 0x03C9 && r != 0x03C2 {
			return r - 0x20, true
		}
		switch r {
		case 'ά':
			return 'Ά', true
		case 'έ':
			return 'Έ', true
		case 'ή':
			return 'Ή', true
		case 'ί':
			return 'Ί', true
		case 'ό':
			return 'Ό', true
		case 'ύ':
			return 'Ύ', true
		case 'ώ':
			return 'Ώ', true
		}
	case classicalArmenian:
		if r >= 0x0561 && r <= 0x0586 {
			return r - 0x30, true
		}
	}
	return 0, false
}

func detectClassicalScript(r rune) int {
	switch {
	case (r >= 0x0386 && r <= 0x03CE):
		if base, _ := classicalFold(classicalGreek, r); classicalCoders[classicalGreek].symMap[base] > 0 {
			return classicalGreek
		}
	case (r >= 0x0531 && r <= 0x0587):
		if base, _ := classicalFold(classicalArmenian, r); classicalCoders[classicalArmenian].symMap[base] > 0 {
			return classicalArmenian
		}
	case (r >= 0x05D0 && r <= 0x05EA):
		return classicalHebrew
	case (r >= 0x10D0 && r <= 0x10FA):
		return classicalGeorgian
	case (r >= 0x0600 && r <= 0x06FF):
		if classicalCoders[classicalArabic].symMap[r] > 0 {
			return classicalArabic
		}
	}
	return -1
}

func encodeClassicalRun(w *bitWriter, cid int, text string) int {
	cc := classicalCoders[cid]
	w.WriteBits(uint32(cid&7), 3)
	pos := 0
	for pos < len(text) {
		r, sz := utf8.DecodeRuneInString(text[pos:])
		base, shifted := classicalFold(cid, r)
		sym, ok := cc.symMap[base]
		if !ok {
			break
		}
		if shifted {
			cc.huff.encode(w, cc.shiftSym)
		}
		cc.huff.encode(w, sym)
		pos += sz
	}
	cc.huff.encode(w, cc.endSym)
	return pos
}

func decodeClassicalRun(r *bitReader) (string, error) {
	cid, err := r.ReadBits(3)
	if err != nil {
		return "", err
	}
	if int(cid) >= len(classicalCoders) {
		return "", errors.New("unknown classical script id")
	}
	cc := classicalCoders[cid]
	var out strings.Builder
	shifted := false
	for {
		sym, err := cc.huff.decode(r)
		if err != nil {
			return "", err
		}
		if sym == cc.endSym {
			if shifted {
				return "", errors.New("dangling shift in classical run")
			}
			return out.String(), nil
		}
		if sym == cc.shiftSym {
			if shifted {
				return "", errors.New("duplicate shift in classical run")
			}
			shifted = true
			continue
		}
		ru := cc.syms[sym]
		if shifted {
			up, ok := classicalUnfold(int(cid), ru)
			if !ok {
				return "", errors.New("invalid shifted classical symbol")
			}
			ru = up
			shifted = false
		}
		out.WriteRune(ru)
	}
}

func detectCompactScript(r rune) int {
	switch {
	case (r >= 0x3040 && r <= 0x30FF):
		return scriptKana
	case (r >= 0x0410 && r <= 0x044F) || r == 'ё' || r == 'Ё':
		return scriptCyrillic
	case r >= 0x0900 && r <= 0x097D:
		return scriptDevanagari
	case r >= 0x0E01 && r <= 0x0E7E:
		return scriptThai
	default:
		return -1
	}
}

type unicodeRunPlan struct {
	scriptID int   // scriptUnicodeTight or scriptUnicodeMTF
	base     rune  // exact min rune of the run
	width    uint8 // 5, 6, 7, or 8 bits
	byteLen  int
}

func widthForSpan(span rune) uint8 {
	// Need span + 2 values (space + terminator).
	switch {
	case span+2 <= 32:
		return 5
	case span+2 <= 64:
		return 6
	case span+2 <= 128:
		return 7
	default:
		return 8
	}
}

// planUnicodeWindow scans text[0:] for a contiguous run of non-ASCII runes
// within a 254-codepoint span (allowing ASCII spaces between them), computes the
// exact algebraic min..max bit width (5..8 bits), and chooses the shorter of
// Tight packing vs Adaptive-Width MTF-16.
func planUnicodeWindow(text string) (unicodeRunPlan, bool) {
	r0, _ := utf8.DecodeRuneInString(text)
	if r0 < 0x80 || !utf8.ValidRune(r0) {
		return unicodeRunPlan{}, false
	}

	// Greedily collect runes whose [minR..maxR] span stays <= 253 (fits in 8 bits).
	minR, maxR := r0, r0
	pos := 0
	lastGoodPos := 0
	nonSpace := 0
	for pos < len(text) {
		r, sz := utf8.DecodeRuneInString(text[pos:])
		if r == ' ' {
			pos += sz
			continue
		}
		if r < 0x80 || !utf8.ValidRune(r) {
			break
		}
		nMin, nMax := min(minR, r), max(maxR, r)
		if nMax-nMin >= 254 {
			break
		}
		minR, maxR = nMin, nMax
		pos += sz
		nonSpace++
		lastGoodPos = pos
	}
	if nonSpace < 2 {
		return unicodeRunPlan{}, false
	}

	run := text[:lastGoodPos]
	w := widthForSpan(maxR - minR + 1)

	// Compare exact body bit costs of Tight vs Adaptive-Width MTF-16.
	// Header bits are identical for both modes.
	runRunes := 0
	for range run {
		runRunes++
	}
	tightBits := (runRunes + 1) * int(w)

	var mtf [16]rune
	mtf[0] = ' '
	mtfLen := 1
	mtfBits := 1 + int(w) // terminator
	for _, r := range run {
		idx := -1
		for i := 0; i < mtfLen; i++ {
			if mtf[i] == r {
				idx = i
				break
			}
		}
		if idx >= 0 {
			idxBits := 0
			if mtfLen > 1 {
				idxBits = bits.Len(uint(mtfLen - 1))
			}
			mtfBits += 1 + idxBits
			for i := idx; i > 0; i-- {
				mtf[i] = mtf[i-1]
			}
			mtf[0] = r
		} else {
			mtfBits += 1 + int(w)
			if mtfLen < 16 {
				mtfLen++
			}
			for i := mtfLen - 1; i > 0; i-- {
				mtf[i] = mtf[i-1]
			}
			mtf[0] = r
		}
	}

	sid := scriptUnicodeTight
	bestBody := tightBits
	if mtfBits < tightBits {
		sid = scriptUnicodeMTF
		bestBody = mtfBits
	}
	// Only use block window if it beats raw escapes (~27 bits per non-ASCII rune).
	hdrBits := 22
	if minR > 0xFFFF {
		hdrBits = 27
	}
	if hdrBits+bestBody >= nonSpace*27 {
		return unicodeRunPlan{}, false
	}
	return unicodeRunPlan{scriptID: sid, base: minR, width: w, byteLen: lastGoodPos}, true
}

func encodeUnicodeWindow(w *bitWriter, plan unicodeRunPlan, run string) {
	w.WriteBits(uint32(plan.width-5), 2)
	if plan.base <= 0xFFFF {
		w.WriteBits(0, 1)
		w.WriteBits(uint32(plan.base), 16)
	} else {
		w.WriteBits(1, 1)
		w.WriteBits(uint32(plan.base), 21)
	}
	spaceCode := uint32((1 << plan.width) - 2)
	termCode := uint32((1 << plan.width) - 1)

	if plan.scriptID == scriptUnicodeTight {
		for _, r := range run {
			if r == ' ' {
				w.WriteBits(spaceCode, plan.width)
			} else {
				w.WriteBits(uint32(r-plan.base), plan.width)
			}
		}
		w.WriteBits(termCode, plan.width)
		return
	}

	// Adaptive-Width MTF-16
	var mtf [16]rune
	mtf[0] = ' '
	mtfLen := 1
	for _, r := range run {
		idx := -1
		for i := 0; i < mtfLen; i++ {
			if mtf[i] == r {
				idx = i
				break
			}
		}
		if idx >= 0 {
			w.WriteBits(1, 1)
			if mtfLen > 1 {
				w.WriteBits(uint32(idx), uint8(bits.Len(uint(mtfLen-1))))
			}
			for i := idx; i > 0; i-- {
				mtf[i] = mtf[i-1]
			}
			mtf[0] = r
		} else {
			w.WriteBits(0, 1)
			if r == ' ' {
				w.WriteBits(spaceCode, plan.width)
			} else {
				w.WriteBits(uint32(r-plan.base), plan.width)
			}
			if mtfLen < 16 {
				mtfLen++
			}
			for i := mtfLen - 1; i > 0; i-- {
				mtf[i] = mtf[i-1]
			}
			mtf[0] = r
		}
	}
	w.WriteBits(0, 1)
	w.WriteBits(termCode, plan.width)
}

func encodeScriptRune(scriptID int, r rune) (uint32, uint8, bool) {
	switch scriptID {
	case scriptKana:
		switch {
		case r >= 0x3040 && r <= 0x309F:
			return uint32(r - 0x3040), 8, true
		case r >= 0x30A0 && r <= 0x30FF:
			return uint32(96 + (r - 0x30A0)), 8, true
		case r == ' ':
			return 192, 8, true
		case r == '。':
			return 193, 8, true
		case r == '、':
			return 194, 8, true
		case r == '？':
			return 195, 8, true
		case r == '！':
			return 196, 8, true
		case r == 'ー':
			return 197, 8, true
		}
	case scriptCyrillic:
		switch {
		case r >= 0x0410 && r <= 0x044F:
			return uint32(r - 0x0410), 7, true
		case r == 'ё':
			return 64, 7, true
		case r == 'Ё':
			return 65, 7, true
		case r == ' ':
			return 66, 7, true
		case r == '.':
			return 67, 7, true
		case r == ',':
			return 68, 7, true
		case r == '?':
			return 69, 7, true
		case r == '!':
			return 70, 7, true
		case r == '-':
			return 71, 7, true
		case r >= '0' && r <= '9':
			return uint32(72 + (r - '0')), 7, true
		}
	case scriptDevanagari:
		switch {
		case r >= 0x0900 && r <= 0x097D:
			return uint32(r - 0x0900), 7, true
		case r == ' ':
			return 126, 7, true
		}
	case scriptThai:
		switch {
		case r >= 0x0E01 && r <= 0x0E7E:
			return uint32(r - 0x0E00), 7, true
		case r == ' ':
			return 0, 7, true
		}
	}
	return 0, 0, false
}

func scriptTerminator(scriptID int) (uint32, uint8) {
	if scriptID == scriptKana {
		return 0xFF, 8
	}
	return 0x7F, 7
}

func decodeScriptRun(r *bitReader) (string, error) {
	id, err := r.ReadBits(3)
	if err != nil {
		return "", err
	}
	scriptID := int(id)
	if scriptID == scriptUnicodeTight || scriptID == scriptUnicodeMTF {
		wc, err := r.ReadBits(2)
		if err != nil {
			return "", err
		}
		width := uint8(5 + wc)
		isSMP, err := r.ReadBit()
		if err != nil {
			return "", err
		}
		var baseBits uint8 = 16
		if isSMP == 1 {
			baseBits = 21
		}
		b, err := r.ReadBits(baseBits)
		if err != nil {
			return "", err
		}
		base := rune(b)
		spaceCode := uint32((1 << width) - 2)
		termCode := uint32((1 << width) - 1)
		var out strings.Builder

		if scriptID == scriptUnicodeTight {
			for {
				v, err := r.ReadBits(width)
				if err != nil {
					return "", err
				}
				if v == termCode {
					return out.String(), nil
				}
				if v == spaceCode {
					out.WriteByte(' ')
					continue
				}
				ru := base + rune(v)
				if !utf8.ValidRune(ru) {
					return "", errors.New("invalid unicode block rune")
				}
				out.WriteRune(ru)
			}
		}

		// Adaptive-Width MTF-16
		var mtf [16]rune
		mtf[0] = ' '
		mtfLen := 1
		for {
			hit, err := r.ReadBit()
			if err != nil {
				return "", err
			}
			var ru rune
			if hit == 1 {
				idx := 0
				if mtfLen > 1 {
					v, err := r.ReadBits(uint8(bits.Len(uint(mtfLen - 1))))
					if err != nil {
						return "", err
					}
					idx = int(v)
					if idx >= mtfLen {
						return "", errors.New("invalid mtf index")
					}
				}
				ru = mtf[idx]
				for i := idx; i > 0; i-- {
					mtf[i] = mtf[i-1]
				}
				mtf[0] = ru
			} else {
				v, err := r.ReadBits(width)
				if err != nil {
					return "", err
				}
				if v == termCode {
					return out.String(), nil
				}
				if v == spaceCode {
					ru = ' '
				} else {
					ru = base + rune(v)
					if !utf8.ValidRune(ru) {
						return "", errors.New("invalid unicode block rune")
					}
				}
				if mtfLen < 16 {
					mtfLen++
				}
				for i := mtfLen - 1; i > 0; i-- {
					mtf[i] = mtf[i-1]
				}
				mtf[0] = ru
			}
			out.WriteRune(ru)
		}
	}
	if scriptID == scriptClassical {
		return decodeClassicalRun(r)
	}
	if scriptID == scriptGeez {
		return decodeGeezRun(r)
	}
	if scriptID > scriptThai {
		return "", errors.New("unknown script id")
	}

	term, width := scriptTerminator(scriptID)

	var b strings.Builder
	for {
		v, err := r.ReadBits(width)
		if err != nil {
			return "", err
		}
		if v == term {
			return b.String(), nil
		}
		switch scriptID {
		case scriptKana:
			switch {
			case v < 96:
				b.WriteRune(rune(0x3040 + v))
			case v < 192:
				b.WriteRune(rune(0x30A0 + (v - 96)))
			case v == 192:
				b.WriteByte(' ')
			case v == 193:
				b.WriteRune('。')
			case v == 194:
				b.WriteRune('、')
			case v == 195:
				b.WriteRune('？')
			case v == 196:
				b.WriteRune('！')
			case v == 197:
				b.WriteRune('ー')
			default:
				return "", errors.New("invalid kana code")
			}
		case scriptCyrillic:
			switch {
			case v < 64:
				b.WriteRune(rune(0x0410 + v))
			case v == 64:
				b.WriteRune('ё')
			case v == 65:
				b.WriteRune('Ё')
			case v == 66:
				b.WriteByte(' ')
			case v == 67:
				b.WriteByte('.')
			case v == 68:
				b.WriteByte(',')
			case v == 69:
				b.WriteByte('?')
			case v == 70:
				b.WriteByte('!')
			case v == 71:
				b.WriteByte('-')
			case v >= 72 && v <= 81:
				b.WriteByte(byte('0' + (v - 72)))
			default:
				return "", errors.New("invalid cyrillic code")
			}
		case scriptDevanagari:
			if v == 126 {
				b.WriteByte(' ')
			} else if v <= 0x7D {
				b.WriteRune(rune(0x0900 + v))
			} else {
				return "", errors.New("invalid devanagari code")
			}
		case scriptThai:
			if v == 0 {
				b.WriteByte(' ')
			} else if v >= 1 && v <= 0x7E {
				b.WriteRune(rune(0x0E00 + v))
			} else {
				return "", errors.New("invalid thai code")
			}
		}
	}
}
