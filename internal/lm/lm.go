// Package lm is the language model behind the tables of kc1: a static dictionary
// of words and word parts, split over text so that the result is as short as
// possible, with a set of codes for each class of preceding character.
//
// The package turns text into steps, each a symbol of one of a number of tables,
// and back. Turning symbols into bits is left to the caller.
package lm

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Kind selects how text is prepared for the dictionary.
type Kind int

const (
	// Letters writes capitals as a shift and a small letter, and leaves out the
	// shift at the start of a sentence. It suits scripts without capitals too.
	Letters Kind = iota
	// Kana codes kana outside the dictionary as base, mark and script.
	Kana
)

var kindNames = []string{"letters", "kana"}

// ParseKind is the kind of a name in a model file.
func ParseKind(name string) (Kind, error) {
	for i, n := range kindNames {
		if n == name {
			return Kind(i), nil
		}
	}
	return 0, fmt.Errorf("unknown kind of model %q", name)
}

// MarkTables is the first of the tables that code the marks of kana. The tables
// before it are for tokens, one for each class of preceding character.
const MarkTables = 64

// Emoji window for compact raw escapes (U+1F300..U+1FAFF, 11 bits).
const (
	EmojiFirst rune = 0x1F300
	EmojiBits       = 11
)

// InEmoji reports whether r fits in the compact 11-bit emoji escape window.
func InEmoji(r rune) bool {
	return r >= EmojiFirst && r < EmojiFirst+1<<EmojiBits
}

const notToken = -1

// Control characters of prepared text. Text that has them is not encodable.
const (
	shift    = '\x01' // the next letter is a capital
	noShift  = '\x02' // the next letter starts a sentence and is small
	kataMode = '\x03' // from here kana are the other script; only a token of its own
	escape   = '\x04' // a character that is not in the dictionary follows
	end      = '\x05' // the message is over
)

// Step is one coded symbol. After the escape symbol comes the character Raw.
type Step struct {
	Table, Sym int
	Escaped    bool
	Raw        rune
}

// Costs is the length in bits of the symbols of each table.
type Costs [][]uint8

// Model is a dictionary with the number of times each token was seen.
type Model struct {
	Kind   Kind
	Tokens []string
	Counts [][]int       // by class of preceding character, then token
	Marks  map[int][]int // by table, in the order of kanaMarks

	// A character outside the dictionary that is in the window takes RawBits
	// bits, and 21 otherwise.
	RawFirst rune
	RawBits  int

	classes       map[rune]int
	classASCII    [128]uint8
	letters       int // letters not in classes (and Hangul yin-vowel open syllables)
	others        int // everything else
	batchim       int // Hangul yin-vowel closed syllables (with jongseong)
	koYangOpen    int // Hangul yang-vowel (ㅏ,ㅑ,ㅗ,ㅘ,ㅛ) open syllables
	koYangBatchim int // Hangul yang-vowel closed syllables
	koRieul       int // Hangul rieul-batchim (jong==8) syllables
	tr            *trie
	maxRunes   int
	escSym     int
	endSym     int
	kata       int
}

func parseIntASCII(s string) (int, bool) {
	if len(s) == 0 {
		return 0, false
	}
	v := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return v, true
}

func parseHexASCII(s string) (rune, bool) {
	if len(s) == 0 {
		return 0, false
	}
	var v rune
	for i := 0; i < len(s); i++ {
		c := s[i]
		var d rune
		switch {
		case c >= '0' && c <= '9':
			d = rune(c - '0')
		case c >= 'a' && c <= 'f':
			d = rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = rune(c-'A') + 10
		default:
			return 0, false
		}
		v = (v << 4) | d
	}
	return v, true
}

// nextLine yields the next line from s and the remainder.
func nextLine(s string) (line, rest string, ok bool) {
	if len(s) == 0 {
		return "", "", false
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		line = s[:i]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		return line, s[i+1:], true
	}
	return s, "", true
}

// Load reads a model file, and adds phrases to its dictionary.
func Load(data string, phrases []string) (*Model, error) {
	m := &Model{Marks: map[int][]int{}, classes: map[rune]int{}}
	header, rest, ok := nextLine(data)
	if !ok {
		return nil, fmt.Errorf("the model is empty")
	}
	hfields := strings.Fields(header)
	var kind string
	var classes int
	switch {
	case len(hfields) == 7 && hfields[0] == "kc1model":
		kind = hfields[1]
		var ok1, ok2, ok3, ok4, ok5 bool
		classes, ok1 = parseIntASCII(hfields[2])
		m.letters, ok2 = parseIntASCII(hfields[3])
		m.others, ok3 = parseIntASCII(hfields[4])
		m.RawFirst, ok4 = parseHexASCII(hfields[5])
		m.RawBits, ok5 = parseIntASCII(hfields[6])
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			return nil, fmt.Errorf("bad header %q", header)
		}
		m.batchim = m.letters
		m.koYangOpen = m.letters
		m.koYangBatchim = m.batchim
		m.koRieul = m.batchim
	case len(hfields) == 8 && hfields[0] == "kc1model2":
		kind = hfields[1]
		var ok1, ok2, ok3, ok4, ok5, ok6 bool
		classes, ok1 = parseIntASCII(hfields[2])
		m.letters, ok2 = parseIntASCII(hfields[3])
		m.others, ok3 = parseIntASCII(hfields[4])
		m.batchim, ok4 = parseIntASCII(hfields[5])
		m.RawFirst, ok5 = parseHexASCII(hfields[6])
		m.RawBits, ok6 = parseIntASCII(hfields[7])
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
			return nil, fmt.Errorf("bad header %q", header)
		}
		m.koYangOpen = m.letters
		m.koYangBatchim = m.batchim
		m.koRieul = m.batchim
	case len(hfields) == 11 && hfields[0] == "kc1model3":
		kind = hfields[1]
		var ok1, ok2, ok3, ok4, ok5, ok6, ok7, ok8, ok9 bool
		classes, ok1 = parseIntASCII(hfields[2])
		m.letters, ok2 = parseIntASCII(hfields[3])
		m.others, ok3 = parseIntASCII(hfields[4])
		m.batchim, ok4 = parseIntASCII(hfields[5])
		m.koYangOpen, ok5 = parseIntASCII(hfields[6])
		m.koYangBatchim, ok6 = parseIntASCII(hfields[7])
		m.koRieul, ok7 = parseIntASCII(hfields[8])
		m.RawFirst, ok8 = parseHexASCII(hfields[9])
		m.RawBits, ok9 = parseIntASCII(hfields[10])
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !ok8 || !ok9 {
			return nil, fmt.Errorf("bad header %q", header)
		}
	default:
		return nil, fmt.Errorf("bad header %q", header)
	}
	var err error
	if m.Kind, err = ParseKind(kind); err != nil {
		return nil, err
	}
	if classes < 1 || classes > MarkTables || max(m.letters, m.others, m.batchim, m.koYangOpen, m.koYangBatchim, m.koRieul) >= classes {
		return nil, fmt.Errorf("bad classes in header %q", header)
	}
	estTokens := max(64, len(data)/24)
	m.Tokens = make([]string, 0, estTokens)
	m.Counts = make([][]int, classes)
	for c := range classes {
		m.Counts[c] = make([]int, 0, estTokens)
	}

	total := 0
	for len(rest) > 0 {
		var line string
		line, rest, _ = nextLine(rest)
		if len(line) == 0 {
			continue
		}
		if strings.HasPrefix(line, "class ") {
			s := line[6:]
			sp := strings.IndexByte(s, ' ')
			var clsStr string
			if sp < 0 {
				clsStr, s = s, ""
			} else {
				clsStr, s = s[:sp], s[sp+1:]
			}
			class, ok := parseIntASCII(clsStr)
			if !ok || class < 0 || class >= classes {
				return nil, fmt.Errorf("bad class line %q", line)
			}
			for len(s) > 0 {
				for len(s) > 0 && s[0] == ' ' {
					s = s[1:]
				}
				if len(s) == 0 {
					break
				}
				endIdx := strings.IndexByte(s, ' ')
				var hexStr string
				if endIdx < 0 {
					hexStr, s = s, ""
				} else {
					hexStr, s = s[:endIdx], s[endIdx+1:]
				}
				r, ok := parseHexASCII(hexStr)
				if !ok {
					return nil, fmt.Errorf("bad class line %q", line)
				}
				m.classes[r] = class
			}
			continue
		}
		if strings.HasPrefix(line, "mark ") {
			fields := strings.Fields(line[5:])
			if len(fields) < 3 || len(fields) > 4 {
				return nil, fmt.Errorf("bad mark line %q", line)
			}
			table, ok := parseIntASCII(fields[0])
			if !ok {
				return nil, fmt.Errorf("bad mark line %q", line)
			}
			counts := make([]int, len(fields)-1)
			for i := 1; i < len(fields); i++ {
				v, ok := parseIntASCII(fields[i])
				if !ok {
					return nil, fmt.Errorf("bad mark line %q", line)
				}
				counts[i-1] = v
			}
			m.Marks[table] = counts
			continue
		}
		sp := strings.IndexByte(line, ' ')
		if sp < 0 {
			return nil, fmt.Errorf("bad token line %q", line)
		}
		countsStr := line[:sp]
		tok := line[sp+1:]
		m.Tokens = append(m.Tokens, tok)
		c := 0
		p := 0
		for p <= len(countsStr) {
			if c >= classes {
				return nil, fmt.Errorf("bad token line %q", line)
			}
			comma := strings.IndexByte(countsStr[p:], ',')
			var numStr string
			if comma < 0 {
				numStr = countsStr[p:]
				p = len(countsStr) + 1
			} else {
				numStr = countsStr[p : p+comma]
				p += comma + 1
			}
			v := 0
			if len(numStr) > 0 {
				var ok bool
				v, ok = parseIntASCII(numStr)
				if !ok {
					return nil, fmt.Errorf("bad token line %q", line)
				}
			}
			m.Counts[c] = append(m.Counts[c], v)
			total += v
			c++
		}
		for ; c < classes; c++ {
			m.Counts[c] = append(m.Counts[c], 0)
		}
	}
	// Add phrases before building the trie so buildTrie runs once.
	seen := make(map[string]struct{}, len(m.Tokens))
	for _, t := range m.Tokens {
		seen[t] = struct{}{}
	}
	phraseWeight := total / classes / 2000
	for _, p := range phrases {
		in, ok := m.prepare(p, nil)
		if len(in) > 0 && in[0] == noShift {
			in = in[1:]
		}
		p = string(in)
		if !ok || len(in) < 2 || strings.ContainsRune(p, '\n') {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		m.Tokens = append(m.Tokens, p)
		for c := range m.Counts {
			m.Counts[c] = append(m.Counts[c], phraseWeight)
		}
	}
	m.reindex()
	if m.escSym < 0 || m.endSym < 0 {
		return nil, fmt.Errorf("the model has no escape or no end symbol")
	}
	m.fillMarks()
	return m, nil
}

// fillMarks adds the mark tables that were never seen.
func (m *Model) fillMarks() {
	if m.Kind != Kana {
		return
	}
	for base, marks := range kanaMarks {
		for v := range 4 {
			t := MarkTables + int(base-kanaFirst)*4 + v
			if len(m.Marks[t]) != len(marks) {
				m.Marks[t] = make([]int, len(marks))
			}
		}
	}
}

func isControl(r rune) bool { return r >= shift && r <= end }

func (m *Model) reindex() {
	m.tr, m.maxRunes = buildTrie(m.Tokens)
	find := func(r rune) int {
		if i, ok := m.token(string(r)); ok {
			return i
		}
		return -1
	}
	m.escSym, m.endSym, m.kata = find(escape), find(end), find(kataMode)
	m.rebuildClassCache()
}

func (m *Model) rebuildClassCache() {
	for r := rune(0); r < 128; r++ {
		if c, ok := m.classes[r]; ok {
			m.classASCII[r] = uint8(c)
		} else if isLetter(r) {
			m.classASCII[r] = uint8(m.letters)
		} else {
			m.classASCII[r] = uint8(m.others)
		}
	}
}

// token is the symbol of t, if it is in the dictionary.
func (m *Model) token(t string) (int, bool) {
	return m.tr.lookup(t)
}

// Weights are the symbol weights of every table, with nothing at zero. A table
// that has seen little leans on what all of them have seen.
func (m *Model) Weights() map[int][]int {
	totals := make([]int, len(m.Tokens))
	for _, counts := range m.Counts {
		for i, v := range counts {
			totals[i] += v
		}
	}
	// Dirichlet smoothing scaled with number of classes so sharper classes
	// are not drowned out by the global distribution.
	scale := max(20, 4*len(m.Counts))
	w := make(map[int][]int, len(m.Counts)+len(m.Marks))
	for c, counts := range m.Counts {
		w[c] = make([]int, len(m.Tokens))
		for i, v := range counts {
			w[c][i] = 1 + scale*v + totals[i]
		}
	}
	for t, counts := range m.Marks {
		w[t] = make([]int, len(counts))
		for i, v := range counts {
			w[t][i] = 1 + v
		}
	}
	return w
}

func isHangulYang(jung rune) bool {
	return jung == 0 || jung == 2 || jung == 8 || jung == 9 || jung == 12 // ㅏ, ㅑ, ㅗ, ㅘ, ㅛ
}

// class is the token table to use after prev, which is 0 at the start of text.
func (m *Model) class(prev rune) int {
	if uint32(prev) < 128 {
		return int(m.classASCII[prev])
	}
	if c, ok := m.classes[prev]; ok {
		return c
	}
	if prev >= 0xAC00 && prev <= 0xD7A3 {
		off := prev - 0xAC00
		jong := off % 28
		if jong == 8 {
			return m.koRieul
		}
		yang := isHangulYang((off / 28) % 21)
		if jong != 0 {
			if yang {
				return m.koYangBatchim
			}
			return m.batchim
		}
		if yang {
			return m.koYangOpen
		}
		return m.letters
	}
	if isLetter(prev) {
		return m.letters
	}
	return m.others
}

func isLetter(r rune) bool { return unicode.IsLetter(r) || unicode.IsMark(r) }

// Letters whose case does not survive a round trip count as neither.
func isLower(r rune) bool {
	if r >= 'a' && r <= 'z' {
		return true
	}
	if r < 128 {
		return false
	}
	u := unicode.ToUpper(r)
	return u != r && unicode.ToLower(u) == r
}

func isUpper(r rune) bool {
	if r >= 'A' && r <= 'Z' {
		return true
	}
	if r < 128 {
		return false
	}
	l := unicode.ToLower(r)
	return l != r && unicode.ToUpper(l) == r
}

// sentence tracks whether the next letter would start a sentence.
type sentence struct{ inside bool }

func (s *sentence) next(r rune) {
	switch r {
	case '.', '!', '?':
		s.inside = false
	case ' ', '"':
	default:
		s.inside = true
	}
}

func (m *Model) prepare(text string, buf []rune) ([]rune, bool) {
	out := buf[:0]
	if cap(out) < len(text)+4 {
		out = make([]rune, 0, len(text)+4)
	}
	var s sentence
	if m.Kind == Kana {
		for _, r := range text {
			if isControl(r) {
				return nil, false
			}
			out = append(out, r)
		}
		return out, true
	}
	for _, r := range text {
		if isControl(r) {
			return nil, false
		}
		start := !s.inside
		if r < 128 {
			if start && r >= 'a' && r <= 'z' {
				out = append(out, noShift)
			} else if !start && r >= 'A' && r <= 'Z' {
				out = append(out, shift)
			}
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
		} else {
			switch {
			case start && isLower(r):
				out = append(out, noShift)
			case !start && isUpper(r):
				out = append(out, shift)
			}
			if isUpper(r) {
				r = unicode.ToLower(r)
			}
		}
		s.next(r)
		out = append(out, r)
	}
	return out, true
}

// Scratch buffers pooled across EncodeInto calls to eliminate per-message heap allocations.
type encodeScratch struct {
	in    []rune
	dp1   []fastNode
	dp2   []kanaNode
	steps []Step
}

type fastNode struct {
	cost    int32
	from    int32
	sym     int32
	table   uint16
	escaped bool
	raw     rune
}

type kanaNode struct {
	cost  int32
	from  int32
	steps [3]Step
	n     int8
}

var scratchPool = sync.Pool{
	New: func() any {
		return &encodeScratch{
			in:    make([]rune, 0, 128),
			dp1:   make([]fastNode, 0, 130),
			dp2:   make([]kanaNode, 0, 260),
			steps: make([]Step, 0, 64),
		}
	},
}

const infCost int32 = 1 << 29

// Encode splits text into the steps that cost least, with the end symbol after
// them if ended is set. ok is false if text cannot be encoded with this model.
func (m *Model) Encode(text string, costs Costs, ended bool) (steps []Step, ok bool) {
	s, _, _, ok := m.EncodeInto(text, costs, ended, nil)
	return s, ok
}

// EncodeInto is like Encode, appending steps into dst and also returning the
// exact bit cost and number of escaped runes.
func (m *Model) EncodeInto(text string, costs Costs, ended bool, dst []Step) (steps []Step, totalBits int, escapes int, ok bool) {
	sc := scratchPool.Get().(*encodeScratch)
	in, ok := m.prepare(text, sc.in)
	if !ok {
		scratchPool.Put(sc)
		return nil, 0, 0, false
	}
	sc.in = in
	if m.Kind != Kana {
		steps, totalBits, escapes = m.splitFast(in, costs, sc, dst)
	} else {
		steps, totalBits, escapes = m.splitKanaFast(in, costs, sc, dst)
	}
	if ended {
		es := m.endStep(in)
		steps = append(steps, es)
		totalBits += int(costs[es.Table][es.Sym])
	}
	scratchPool.Put(sc)
	return steps, totalBits, escapes, true
}

func (m *Model) endStep(in []rune) Step {
	var prev rune
	if len(in) > 0 {
		prev = in[len(in)-1]
	}
	return Step{Table: m.class(prev), Sym: m.endSym}
}

// RawCost is the number of bits of a bare character.
func (m *Model) RawCost(r rune) int {
	if m.RawBits > 0 {
		if m.InWindow(r) {
			return 1 + m.RawBits
		}
		if InEmoji(r) {
			return 2 + EmojiBits
		}
		return 2 + 21
	}
	if (r >= 0x00C0 && r <= 0x017F) || (r >= 0x0218 && r <= 0x021B) {
		return 1 + 8
	}
	if InEmoji(r) {
		return 2 + EmojiBits
	}
	return 2 + 21
}

// InWindow reports whether the short form of a bare character can be used for r.
func (m *Model) InWindow(r rune) bool {
	return m.RawBits > 0 && r >= m.RawFirst && r < m.RawFirst+1<<m.RawBits
}

// splitFast is the zero-allocation integer DP for non-Kana models (12 of 13 languages).
func (m *Model) splitFast(in []rune, costs Costs, sc *encodeScratch, dst []Step) ([]Step, int, int) {
	n := len(in)
	if cap(sc.dp1) < n+1 {
		sc.dp1 = make([]fastNode, n+1)
	}
	best := sc.dp1[:n+1]
	for i := range best {
		best[i].cost = infCost
	}
	best[0].cost = 0

	tr := m.tr
	maxRunes := m.maxRunes
	escSym := int32(m.escSym)

	for i := 0; i < n; i++ {
		baseCost := best[i].cost
		if baseCost >= infCost {
			continue
		}
		var prev rune
		if i > 0 {
			prev = in[i-1]
		}
		class := m.class(prev)
		cRow := costs[class]
		node := int32(0)
		limit := min(maxRunes, n-i)
		hasSingle := false
		for l := 0; l < limit; l++ {
			node = tr.step(node, in[i+l])
			if node == 0 {
				break
			}
			sym := tr.symAt(node)
			if sym != notToken {
				if l == 0 {
					hasSingle = true
				}
				nc := baseCost + int32(cRow[sym])
				to := i + l + 1
				if nc < best[to].cost {
					best[to] = fastNode{cost: nc, from: int32(i), sym: sym, table: uint16(class)}
				}
			}
		}
		if !hasSingle {
			r := in[i]
			nc := baseCost + int32(cRow[escSym]) + int32(m.RawCost(r))
			to := i + 1
			if nc < best[to].cost {
				best[to] = fastNode{cost: nc, from: int32(i), sym: escSym, table: uint16(class), escaped: true, raw: r}
			}
		}
	}

	steps := dst[:0]
	escapes := 0
	for at := n; at > 0; {
		nd := best[at]
		if nd.escaped {
			escapes++
		}
		steps = append(steps, Step{Table: int(nd.table), Sym: int(nd.sym), Escaped: nd.escaped, Raw: nd.raw})
		at = int(nd.from)
	}
	for i, j := 0, len(steps)-1; i < j; i, j = i+1, j-1 {
		steps[i], steps[j] = steps[j], steps[i]
	}
	return steps, int(best[n].cost), escapes
}

// splitKanaFast is the zero-allocation integer DP for Kana models.
func (m *Model) splitKanaFast(in []rune, costs Costs, sc *encodeScratch, dst []Step) ([]Step, int, int) {
	n := len(in)
	states := 2 * (n + 1)
	if cap(sc.dp2) < states {
		sc.dp2 = make([]kanaNode, states)
	}
	best := sc.dp2[:states]
	for i := range best {
		best[i].cost = infCost
	}
	best[0].cost = 0

	tr := m.tr
	maxRunes := m.maxRunes
	escSym := m.escSym
	kataSym := m.kata

	for i, r := range in {
		var prev rune
		if i > 0 {
			prev = in[i-1]
		}
		class := m.class(prev)
		cRow := costs[class]
		k, kata, isKana := split(r)
		limit := min(maxRunes, n-i)

		for mode := range 2 {
			at := 2*i + mode
			baseCost := best[at].cost
			if baseCost >= infCost {
				continue
			}
			node := int32(0)
			hasSingle := false
			for l := 0; l < limit; l++ {
				node = tr.step(node, in[i+l])
				if node == 0 {
					if l == 0 && isKana {
						// Still cannot extend longer tokens if root has no transition for r.
						break
					}
					break
				}
				if l == 0 && isKana {
					continue // single kana coded via base+mark below
				}
				sym := tr.symAt(node)
				if sym != notToken {
					if l == 0 {
						hasSingle = true
					}
					nc := baseCost + int32(cRow[sym])
					to := 2*(i+l+1) + mode
					if nc < best[to].cost {
						best[to].cost = nc
						best[to].from = int32(at)
						best[to].n = 1
						best[to].steps[0] = Step{Table: class, Sym: int(sym)}
					}
				}
			}
			if !isKana {
				if !hasSingle {
					nc := baseCost + int32(cRow[escSym]) + int32(m.RawCost(r))
					to := 2*(i+1) + mode
					if nc < best[to].cost {
						best[to].cost = nc
						best[to].from = int32(at)
						best[to].n = 1
						best[to].steps[0] = Step{Table: class, Sym: escSym, Escaped: true, Raw: r}
					}
				}
				continue
			}
			var tmp [3]Step
			c, toMode := 0, 0
			if kata {
				toMode = 1
			}
			nc := baseCost
			if toMode != mode {
				tmp[c] = Step{Table: class, Sym: kataSym}
				nc += int32(cRow[kataSym])
				c++
			}
			baseSym := int(tr.symAt(tr.step(0, k.base)))
			tmp[c] = Step{Table: class, Sym: baseSym}
			nc += int32(cRow[baseSym])
			c++
			if marks := kanaMarks[k.base]; marks != nil {
				mt := markTable(k.base, prev, kata)
				for j, mark := range marks {
					if mark == k.mark {
						tmp[c] = Step{Table: mt, Sym: j}
						nc += int32(costs[mt][j])
						break
					}
				}
				c++
			}
			to := 2*(i+1) + toMode
			if nc < best[to].cost {
				best[to].cost = nc
				best[to].from = int32(at)
				best[to].n = int8(c)
				best[to].steps = tmp
			}
		}
	}

	at := 2 * n
	if best[at+1].cost < best[at].cost {
		at++
	}
	totalBits := int(best[at].cost)
	steps := dst[:0]
	escapes := 0
	for at > 0 && !(at == 1 && best[1].n == 0) {
		nd := best[at]
		for j := int(nd.n) - 1; j >= 0; j-- {
			if nd.steps[j].Escaped {
				escapes++
			}
			steps = append(steps, nd.steps[j])
		}
		at = int(nd.from)
	}
	for i, j := 0, len(steps)-1; i < j; i, j = i+1, j-1 {
		steps[i], steps[j] = steps[j], steps[i]
	}
	return steps, totalBits, escapes
}

// split finds the cheapest path through the text using float64 costs (used by Trainer).
func (m *Model) split(in []rune, cost func(table, sym int) float64) []Step {
	type node struct {
		cost  float64
		from  int
		steps [3]Step
		n     int
	}
	best := make([]node, 2*(len(in)+1))
	for i := range best {
		best[i].cost = math.Inf(1)
	}
	best[0].cost = 0
	relax := func(from, to int, steps ...Step) {
		total := best[from].cost
		for _, s := range steps {
			total += cost(s.Table, s.Sym)
			if s.Escaped {
				total += float64(m.RawCost(s.Raw))
			}
		}
		if total < best[to].cost {
			var arr [3]Step
			n := copy(arr[:], steps)
			best[to] = node{cost: total, from: from, steps: arr, n: n}
		}
	}
	tr := m.tr
	for i, r := range in {
		var prev rune
		if i > 0 {
			prev = in[i-1]
		}
		class := m.class(prev)
		k, kata, isKana := kana{}, false, false
		if m.Kind == Kana {
			k, kata, isKana = split(r)
		}
		limit := min(m.maxRunes, len(in)-i)
		for mode := range 2 {
			at := 2*i + mode
			if math.IsInf(best[at].cost, 1) {
				continue
			}
			tn := int32(0)
			hasSingle := false
			for l := 0; l < limit; l++ {
				tn = tr.step(tn, in[i+l])
				if tn == 0 {
					break
				}
				if l == 0 && isKana {
					continue
				}
				if sym := tr.symAt(tn); sym != notToken {
					if l == 0 {
						hasSingle = true
					}
					relax(at, 2*(i+l+1)+mode, Step{Table: class, Sym: int(sym)})
				}
			}
			if !isKana {
				if !hasSingle {
					relax(at, 2*(i+1)+mode, Step{Table: class, Sym: m.escSym, Escaped: true, Raw: r})
				}
				continue
			}
			var steps [3]Step
			c, to := 0, 0
			if kata {
				to = 1
			}
			if to != mode {
				steps[c] = Step{Table: class, Sym: m.kata}
				c++
			}
			steps[c] = Step{Table: class, Sym: int(tr.symAt(tr.step(0, k.base)))}
			c++
			if marks := kanaMarks[k.base]; marks != nil {
				for j, mark := range marks {
					if mark == k.mark {
						steps[c] = Step{Table: markTable(k.base, prev, kata), Sym: j}
						break
					}
				}
				c++
			}
			relax(at, 2*(i+1)+to, steps[:c]...)
		}
	}
	at := 2 * len(in)
	if best[at+1].cost < best[at].cost {
		at++
	}
	var steps []Step
	for at > 0 && !(at == 1 && best[1].n == 0) {
		nd := best[at]
		for j := nd.n - 1; j >= 0; j-- {
			steps = append(steps, nd.steps[j])
		}
		at = nd.from
	}
	for i, j := 0, len(steps)-1; i < j; i, j = i+1, j-1 {
		steps[i], steps[j] = steps[j], steps[i]
	}
	return steps
}

// Decoder turns symbols back into text.
type Decoder struct {
	m        *Model
	prev     rune
	katakana bool
	raw      bool
	base     rune // a kana whose mark is still to come
	table    int
	shift    rune
	s        sentence
	done     bool
}

func (m *Model) NewDecoder() *Decoder { return &Decoder{m: m} }

// Next is the table of the next symbol, or raw if a bare character comes next.
func (d *Decoder) Next() (table int, raw bool) {
	if d.raw {
		return 0, true
	}
	if d.base != 0 {
		return d.table, false
	}
	return d.m.class(d.prev), false
}

// Done reports whether the end symbol has come.
func (d *Decoder) Done() bool { return d.done }

// Raw takes the bare character that follows an escape.
func (d *Decoder) Raw(r rune, out *strings.Builder) {
	d.raw = false
	d.emit(r, out)
}

// Symbol takes a symbol of the table that Next named, and writes what it stands
// for to out.
func (d *Decoder) Symbol(sym int, out *strings.Builder) {
	if d.base != 0 {
		r := joinKana[kana{d.base, kanaMarks[d.base][sym]}]
		d.base = 0
		d.kana(r, out)
		return
	}
	switch sym {
	case d.m.escSym:
		d.raw = true
		return
	case d.m.endSym:
		d.done = true
		return
	case d.m.kata:
		d.katakana = !d.katakana
		return
	}
	tok := d.m.Tokens[sym]
	if d.m.Kind == Kana {
		if r, n := utf8.DecodeRuneInString(tok); n == len(tok) {
			if _, _, ok := split(r); ok {
				if kanaMarks[r] != nil {
					d.base, d.table = r, markTable(r, d.prev, d.katakana)
				} else {
					d.kana(r, out)
				}
				return
			}
		}
	}
	for _, r := range tok {
		d.emit(r, out)
	}
}

func (d *Decoder) kana(r rune, out *strings.Builder) {
	if d.katakana {
		r += kataShift
	}
	d.emit(r, out)
}

func (d *Decoder) emit(r rune, out *strings.Builder) {
	d.prev = r
	if d.m.Kind != Kana {
		if r == shift || r == noShift {
			d.shift = r
			return
		}
		up := !d.s.inside
		switch d.shift {
		case shift:
			up = true
		case noShift:
			up = false
		}
		d.shift = 0
		d.s.next(r)
		if up && isLower(r) {
			r = unicode.ToUpper(r)
		}
	}
	out.WriteRune(r)
}
