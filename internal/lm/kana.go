package lm

// Kana are split into a base letter, a mark, and hiragana or katakana: が is か
// with a dakuten, ぱ is は with a handakuten, ゃ is a small や, and ガ is が in
// katakana. A mark is only ever coded after a base that can carry one.
const (
	markNone = iota
	markDakuten
	markHandakuten
	markSmall
)

const (
	kanaFirst = 0x3041 // ぁ
	kanaLast  = 0x3096 // ゖ
	kataShift = 0x60   // ァ - ぁ
)

type kana struct {
	base rune
	mark int
}

var (
	splitKana = map[rune]kana{}  // hiragana -> base and mark
	joinKana  = map[kana]rune{}  // and back
	kanaMarks = map[rune][]int{} // base -> the marks it can carry, none first
	iRow      = map[rune]bool{}  // bases that a small や, ゆ or よ may follow
)

func init() {
	marked := map[rune]kana{'ゔ': {'う', markDakuten}, 'ゎ': {'わ', markSmall}, 'ゕ': {'か', markSmall}, 'ゖ': {'け', markSmall}}
	pair := func(bases, others string, mark int) {
		o := []rune(others)
		for i, b := range []rune(bases) {
			marked[o[i]] = kana{b, mark}
		}
	}
	pair("かきくけこさしすせそたちつてとはひふへほ", "がぎぐげござじずぜぞだぢづでどばびぶべぼ", markDakuten)
	pair("はひふへほ", "ぱぴぷぺぽ", markHandakuten)
	pair("あいうえおつやゆよ", "ぁぃぅぇぉっゃゅょ", markSmall)

	for r := rune(kanaFirst); r <= kanaLast; r++ {
		k, ok := marked[r]
		if !ok {
			k = kana{r, markNone}
		}
		splitKana[r], joinKana[k] = k, r
	}
	for r := rune(kanaFirst); r <= kanaLast; r++ {
		if splitKana[r].mark != markNone {
			continue
		}
		var marks []int
		for m := markNone; m <= markSmall; m++ {
			if _, ok := joinKana[kana{r, m}]; ok {
				marks = append(marks, m)
			}
		}
		if len(marks) > 1 {
			kanaMarks[r] = marks
		}
	}
	for _, r := range "いきしちにひみり" {
		iRow[r] = true
	}
}

// split takes a kana apart. ok is false for anything else.
func split(r rune) (k kana, katakana, ok bool) {
	if r >= kanaFirst+kataShift && r <= kanaLast+kataShift {
		r, katakana = r-kataShift, true
	}
	k, ok = splitKana[r]
	return k, katakana, ok
}

// markTable is the table that codes the mark of base. For a base with a small
// form it depends on what the small form does: after き a small ょ is likely, and
// small vowels are for foreign words, in katakana.
func markTable(base, prev rune, katakana bool) int {
	variant := 0
	if marks := kanaMarks[base]; marks[len(marks)-1] == markSmall {
		if katakana {
			variant = 1
		}
		if k, _, ok := split(prev); ok && iRow[k.base] && k.mark != markSmall {
			variant += 2
		}
	}
	return MarkTables + int(base-kanaFirst)*4 + variant
}
