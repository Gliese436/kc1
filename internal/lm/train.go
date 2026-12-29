package lm

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// Options are what differs between languages.
type Options struct {
	Kind       Kind
	Size       int // words in the dictionary, besides single characters
	MaxRunes   int // of a word
	MinCount   int // of a word in the text
	RawFirst   rune
	RawBits    int
	Freq       map[string]int // optional external word-frequency dictionary (e.g. OpenSubtitles)
	FreqWeight float64        // relative weight of Freq prior (0 = auto)
}

// Trainer builds a model from text. It starts from the most frequent character
// sequences, and repeatedly splits the text with the current dictionary and keeps
// the words that save the most.
type Trainer struct {
	m         *Model
	texts     [][]rune
	singles   int            // the tokens before this are single characters
	freqPrior map[string]int // gentle conversational prior for pruning
}

// NewTrainer trains the dictionary. Finish chooses the classes.
func NewTrainer(opt Options, lines []string) *Trainer {
	m := &Model{Kind: opt.Kind, RawFirst: opt.RawFirst, RawBits: opt.RawBits}
	t := &Trainer{m: m, freqPrior: map[string]int{}}
	for _, line := range lines {
		if in, ok := m.prepare(line, nil); ok && len(in) > 0 {
			t.texts = append(t.texts, in)
		}
	}

	// A sequence is only counted if the one without its last character was
	// frequent enough, which keeps the count small.
	count := map[string]int{}
	for n := 1; n <= opt.MaxRunes; n++ {
		longer := map[string]int{}
		for _, in := range t.texts {
			for i := 0; i+n <= len(in); i++ {
				if n > 1 && (count[string(in[i:i+n-1])] < opt.MinCount || count[string(in[i+1:i+n])] < opt.MinCount) {
					continue
				}
				longer[string(in[i:i+n])]++
			}
		}
		for tok, c := range longer {
			if n == 1 || c >= opt.MinCount {
				count[tok] = c
			}
		}
	}

	// Blend external conversational word frequency data (e.g. OpenSubtitles)
	// so common chat vocabulary is represented even for smaller sentence corpora.
	if len(opt.Freq) > 0 {
		maxFreq := 1
		for _, f := range opt.Freq {
			if f > maxFreq {
				maxFreq = f
			}
		}
		weight := opt.FreqWeight
		if weight <= 0 {
			// Stronger prior when sentence corpus is small (e.g. th, ms, ko, hi).
			weight = math.Max(15.0, math.Min(120.0, float64(len(t.texts))/400.0))
		}
		// Check whether this language uses ASCII spaces frequently.
		hasSpaces := count[" "] > len(t.texts)/2
		for rawWord, f := range opt.Freq {
			if f <= 0 {
				continue
			}
			in, ok := m.prepare(rawWord, nil)
			if !ok {
				continue
			}
			if len(in) > 0 && in[0] == noShift {
				in = in[1:]
			}
			if len(in) < 2 || len(in) > opt.MaxRunes {
				continue
			}
			w := string(in)
			if strings.ContainsRune(w, '\n') {
				continue
			}
			// Power-law compressed prior so top words boost smoothly without dominating.
			prior := int(math.Round(math.Pow(float64(f)/float64(maxFreq), 0.45) * weight))
			if prior < 1 {
				continue
			}
			count[w] += prior
			t.freqPrior[w] += max(1, prior/3)
			if hasSpaces && len(in)+1 <= opt.MaxRunes {
				sw := " " + w
				count[sw] += max(1, prior/2)
				t.freqPrior[sw] += max(1, prior/5)
			}
		}
	}

	keep := map[string]bool{}
	var words []string
	for tok, n := range count {
		if utf8.RuneCountInString(tok) > 1 {
			words = append(words, tok)
		} else if n >= 3 {
			keep[tok] = true
		}
	}
	words = best(words, func(tok string) float64 {
		return float64(count[tok] * (utf8.RuneCountInString(tok) - 1))
	}, opt.Size*8)

	// What must be codable: everything typed on a keyboard.
	for r := rune(' '); r <= '~'; r++ {
		if opt.Kind == Kana || !isUpper(r) {
			keep[string(r)] = true
		}
	}
	keep[string(rune(escape))], keep[string(rune(end))] = true, true
	switch opt.Kind {
	case Kana:
		keep[string(rune(kataMode))] = true
		for r := range splitKana {
			delete(keep, string(r))
			delete(keep, string(r+kataShift))
		}
		for _, k := range splitKana {
			keep[string(k.base)] = true
		}
	default:
		keep[string(rune(shift))], keep[string(rune(noShift))] = true, true
	}
	singles := slices.Sorted(maps.Keys(keep))
	t.singles = len(singles)
	t.setup(append(singles, words...))
	for i, tok := range m.Tokens {
		m.Counts[0][i] = count[tok]
		if r := []rune(tok); opt.Kind == Kana && len(r) == 1 {
			for _, mark := range kanaMarks[r[0]] {
				m.Counts[0][i] += count[string(joinKana[kana{r[0], mark}])]
			}
		}
	}

	for _, n := range []int{opt.Size * 4, opt.Size * 2, opt.Size * 3 / 2, opt.Size * 5 / 4, opt.Size, opt.Size} {
		seen := t.parse()
		words := t.valuable(seen, n)
		counts := map[string]int{}
		for i, tok := range m.Tokens {
			for _, row := range seen.rows {
				counts[tok] += row[i]
			}
			if p := t.freqPrior[tok]; p > 0 {
				counts[tok] += p
			}
		}
		t.setup(append(slices.Clone(m.Tokens[:t.singles]), words...))
		for i, tok := range m.Tokens {
			m.Counts[0][i] = counts[tok]
		}
		m.Marks = seen.marks
		m.fillMarks()
	}
	return t
}

// setup starts a dictionary with a single class.
func (t *Trainer) setup(tokens []string) {
	m := t.m
	m.Tokens = tokens
	m.classes, m.letters, m.others, m.batchim, m.koYangOpen, m.koYangBatchim, m.koRieul = nil, 0, 0, 0, 0, 0, 0
	m.Counts = [][]int{make([]int, len(tokens))}
	m.Marks = map[int][]int{}
	m.fillMarks()
	m.maxRunes = 0
	m.reindex()
}

func best(toks []string, value func(string) float64, n int) []string {
	slices.SortFunc(toks, func(a, b string) int {
		return cmp.Or(cmp.Compare(value(b), value(a)), strings.Compare(a, b))
	})
	return toks[:min(n, len(toks))]
}

// usage is how often each token came after each character.
type usage struct {
	rows  map[rune]map[int]int
	marks map[int][]int
}

func (t *Trainer) parse() usage {
	bits := t.m.idealBits()
	cost := func(table, sym int) float64 { return bits[table][sym] }
	workers := min(8, runtime.GOMAXPROCS(0))
	parts := make([]usage, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			u := usage{rows: map[rune]map[int]int{}, marks: map[int][]int{}}
			for i := w; i < len(t.texts); i += workers {
				in := t.texts[i]
				at := 0
				var prev rune
				for _, s := range append(t.m.split(in, cost), t.m.endStep(in)) {
					if s.Table >= MarkTables {
						if u.marks[s.Table] == nil {
							u.marks[s.Table] = make([]int, len(t.m.Marks[s.Table]))
						}
						u.marks[s.Table][s.Sym]++
						continue
					}
					if u.rows[prev] == nil {
						u.rows[prev] = map[int]int{}
					}
					u.rows[prev][s.Sym]++
					switch s.Sym {
					case t.m.kata, t.m.endSym:
					case t.m.escSym:
						at++
					default:
						at += utf8.RuneCountInString(t.m.Tokens[s.Sym])
					}
					if at > 0 {
						prev = in[at-1]
					}
				}
			}
			parts[w] = u
		})
	}
	wg.Wait()
	all := parts[0]
	for _, u := range parts[1:] {
		for prev, row := range u.rows {
			if all.rows[prev] == nil {
				all.rows[prev] = map[int]int{}
			}
			for sym, n := range row {
				all.rows[prev][sym] += n
			}
		}
		for table, counts := range u.marks {
			if all.marks[table] == nil {
				all.marks[table] = make([]int, len(counts))
			}
			for i, n := range counts {
				all.marks[table][i] += n
			}
		}
	}
	return all
}

func (m *Model) idealBits() map[int][]float64 {
	bits := map[int][]float64{}
	for table, weights := range m.Weights() {
		total := 0
		for _, w := range weights {
			total += w
		}
		b := make([]float64, len(weights))
		for i, w := range weights {
			b[i] = -math.Log2(float64(w) / float64(total))
		}
		bits[table] = b
	}
	return bits
}

// valuable returns the n words that save the most over spelling them out.
func (t *Trainer) valuable(seen usage, n int) []string {
	m, bits := t.m, t.m.idealBits()
	used := make([]int, len(m.Tokens))
	for _, row := range seen.rows {
		for sym, c := range row {
			used[sym] += c
		}
	}
	saves := map[string]float64{}
	words := slices.Clone(m.Tokens[t.singles:])
	for i, tok := range words {
		sym := i + t.singles
		effUsed := used[sym] + t.freqPrior[tok]
		if effUsed == 0 {
			continue
		}
		spelled := 0.0
		for _, s := range m.split([]rune(tok), func(table, other int) float64 {
			if other == sym && table < MarkTables {
				return 1e6 // not with itself
			}
			return bits[table][other]
		}) {
			spelled += bits[s.Table][s.Sym]
		}
		saves[tok] = float64(effUsed) * (spelled - bits[0][sym])
	}
	return best(words, func(tok string) float64 { return saves[tok] }, n)
}

// Finish sorts the preceding characters into classes by what tends to follow
// them, and returns the model. It can be called again with another number.
func (t *Trainer) Finish(classes int) *Model {
	m := *t.m
	f := &Trainer{m: &m, texts: t.texts, singles: t.singles, freqPrior: t.freqPrior}
	for range 3 {
		seen := f.parse()
		m.classify(seen.rows, classes)
		m.Counts = make([][]int, classes)
		for c := range m.Counts {
			m.Counts[c] = make([]int, len(m.Tokens))
		}
		for _, prev := range slices.Sorted(maps.Keys(seen.rows)) {
			for sym, n := range seen.rows[prev] {
				m.Counts[m.class(prev)][sym] += n
			}
		}
		// Add gentle conversational prior ONLY for tokens with low/zero sentence counts
		// so we enrich chat vocabulary without flattening sharp sentence-level transitions.
		if len(t.freqPrior) > 0 {
			for i, tok := range m.Tokens {
				if p := t.freqPrior[tok]; p > 0 {
					obs := 0
					for c := range m.Counts {
						obs += m.Counts[c][i]
					}
					if obs < p {
						perClass := max(1, (p-obs)/classes)
						for c := range m.Counts {
							m.Counts[c][i] += perClass
						}
					}
				}
			}
		}
		m.Marks = seen.marks
		m.fillMarks()
	}
	return &m
}

// maxOwnRows is how many characters are considered on their own. The rest go by
// whether they are letters (and for Hangul, whether they have a final consonant).
const maxOwnRows = 256

// classify merges the characters whose followers are most alike until there are
// n classes.
func (m *Model) classify(rows map[rune]map[int]int, n int) {
	type cluster struct {
		chars         []rune
		letters       bool // has the letters that are not on their own (and Hangul yin open)
		others        bool
		batchim       bool // Hangul yin-vowel closed syllables
		koYangOpen    bool // Hangul yang-vowel open syllables
		koYangBatchim bool // Hangul yang-vowel closed syllables
		koRieul       bool // Hangul rieul-batchim (jong==8) syllables
		row           map[int]int
		total         int
		cost          float64
	}
	xlog := func(v int) float64 {
		if v == 0 {
			return 0
		}
		return float64(v) * math.Log2(float64(v))
	}
	costOf := func(row map[int]int, total int) float64 {
		// In a fixed order: adding floats in another one may break a tie
		// another way.
		c := 0.0
		for _, sym := range slices.Sorted(maps.Keys(row)) {
			c -= xlog(row[sym])
		}
		return c + xlog(total)
	}
	size := func(r rune) int {
		n := 0
		for _, c := range rows[r] {
			n += c
		}
		return n
	}
	sizes := map[rune]int{}
	hasHangulBatchim := false
	for r := range rows {
		sizes[r] = size(r)
		if r >= 0xAC00 && r <= 0xD7A3 && (r-0xAC00)%28 != 0 {
			hasHangulBatchim = true
		}
	}
	chars := slices.SortedFunc(maps.Keys(rows), func(a, b rune) int {
		return cmp.Or(cmp.Compare(sizes[b], sizes[a]), cmp.Compare(a, b))
	})
	letters := &cluster{letters: true, row: map[int]int{}}
	others := &cluster{others: true, row: map[int]int{}}
	clusters := []*cluster{letters, others}
	var batchim, koYangOpen, koYangBatchim, koRieul *cluster
	if hasHangulBatchim {
		batchim = &cluster{batchim: true, row: map[int]int{}}
		koYangOpen = &cluster{koYangOpen: true, row: map[int]int{}}
		koYangBatchim = &cluster{koYangBatchim: true, row: map[int]int{}}
		koRieul = &cluster{koRieul: true, row: map[int]int{}}
		clusters = append(clusters, batchim, koYangOpen, koYangBatchim, koRieul)
	}
	own := 0
	for _, r := range chars {
		if own < maxOwnRows && sizes[r] >= 30 {
			own++
			clusters = append(clusters, &cluster{chars: []rune{r}, row: rows[r], total: sizes[r]})
			continue
		}
		pool := others
		if batchim != nil && r >= 0xAC00 && r <= 0xD7A3 {
			off := r - 0xAC00
			jong := off % 28
			yang := isHangulYang((off / 28) % 21)
			switch {
			case jong == 8:
				pool = koRieul
			case jong != 0 && yang:
				pool = koYangBatchim
			case jong != 0:
				pool = batchim
			case yang:
				pool = koYangOpen
			default:
				pool = letters
			}
		} else if isLetter(r) {
			pool = letters
		}
		for sym, c := range rows[r] {
			pool.row[sym] += c
			pool.total += c
		}
	}
	for _, c := range clusters {
		c.cost = costOf(c.row, c.total)
	}
	merge := func(a, b *cluster) *cluster {
		row := maps.Clone(a.row)
		for sym, c := range b.row {
			row[sym] += c
		}
		return &cluster{
			chars:         append(slices.Clone(a.chars), b.chars...),
			letters:       a.letters || b.letters,
			others:        a.others || b.others,
			batchim:       a.batchim || b.batchim,
			koYangOpen:    a.koYangOpen || b.koYangOpen,
			koYangBatchim: a.koYangBatchim || b.koYangBatchim,
			koRieul:       a.koRieul || b.koRieul,
			row:           row,
			total:         a.total + b.total,
		}
	}
	loss := func(a, b *cluster) float64 {
		if len(a.row) < len(b.row) {
			a, b = b, a
		}
		// cost(a+b) - cost(a) - cost(b), over the symbols of the smaller row
		d := xlog(a.total+b.total) - xlog(a.total) - xlog(b.total)
		for _, sym := range slices.Sorted(maps.Keys(b.row)) {
			d -= xlog(a.row[sym]+b.row[sym]) - xlog(a.row[sym]) - xlog(b.row[sym])
		}
		return d
	}
	losses := map[[2]*cluster]float64{}
	for i, a := range clusters {
		for _, b := range clusters[:i] {
			losses[[2]*cluster{b, a}] = loss(b, a)
		}
	}
	for len(clusters) > n {
		bi, bj, least := 0, 0, math.Inf(1)
		for j, b := range clusters {
			for i, a := range clusters[:j] {
				if l := losses[[2]*cluster{a, b}]; l < least {
					bi, bj, least = i, j, l
				}
			}
		}
		merged := merge(clusters[bi], clusters[bj])
		clusters = slices.Delete(clusters, bj, bj+1)
		clusters = slices.Delete(clusters, bi, bi+1)
		for _, c := range clusters {
			losses[[2]*cluster{c, merged}] = loss(c, merged)
		}
		clusters = append(clusters, merged)
	}
	m.classes = map[rune]int{}
	m.batchim, m.koYangOpen, m.koYangBatchim, m.koRieul = -1, -1, -1, -1
	for i, c := range clusters {
		for _, r := range c.chars {
			m.classes[r] = i
		}
		if c.letters {
			m.letters = i
		}
		if c.others {
			m.others = i
		}
		if c.batchim {
			m.batchim = i
		}
		if c.koYangOpen {
			m.koYangOpen = i
		}
		if c.koYangBatchim {
			m.koYangBatchim = i
		}
		if c.koRieul {
			m.koRieul = i
		}
	}
	if m.batchim < 0 {
		m.batchim = m.letters
	}
	if m.koYangOpen < 0 {
		m.koYangOpen = m.letters
	}
	if m.koYangBatchim < 0 {
		m.koYangBatchim = m.batchim
	}
	if m.koRieul < 0 {
		m.koRieul = m.batchim
	}
	m.rebuildClassCache()
}

// Bytes is the size of lines encoded one by one, if codes had no rounding.
func (m *Model) Bytes(lines []string) int {
	bits := m.idealBits()
	total := 0
	for _, line := range lines {
		in, ok := m.prepare(line, nil)
		if !ok {
			total += len(line)
			continue
		}
		n := 0.0
		for _, s := range m.split(in, func(table, sym int) float64 { return bits[table][sym] }) {
			n += bits[s.Table][s.Sym]
			if s.Escaped {
				n += float64(m.RawCost(s.Raw))
			}
		}
		total += int(math.Ceil(n / 8))
	}
	return total
}

// String is the model file.
func (m *Model) String() string {
	var b strings.Builder
	if m.koYangOpen != m.letters || m.koYangBatchim != m.batchim || m.koRieul != m.batchim {
		fmt.Fprintf(&b, "kc1model3 %s %d %d %d %d %d %d %d %x %d\n",
			kindNames[m.Kind], len(m.Counts), m.letters, m.others, m.batchim, m.koYangOpen, m.koYangBatchim, m.koRieul, m.RawFirst, m.RawBits)
	} else {
		fmt.Fprintf(&b, "kc1model2 %s %d %d %d %d %x %d\n", kindNames[m.Kind], len(m.Counts), m.letters, m.others, m.batchim, m.RawFirst, m.RawBits)
	}
	for c := range m.Counts {
		fmt.Fprintf(&b, "class %d", c)
		for _, r := range slices.Sorted(maps.Keys(m.classes)) {
			if m.classes[r] == c {
				fmt.Fprintf(&b, " %x", r)
			}
		}
		b.WriteByte('\n')
	}
	for i, tok := range m.Tokens {
		var line []string
		for _, counts := range m.Counts {
			s := ""
			if counts[i] > 0 {
				s = fmt.Sprint(counts[i])
			}
			line = append(line, s)
		}
		b.WriteString(strings.TrimRight(strings.Join(line, ","), ","))
		b.WriteByte(' ')
		b.WriteString(tok)
		b.WriteByte('\n')
	}
	for _, table := range slices.Sorted(maps.Keys(m.Marks)) {
		if slices.Max(m.Marks[table]) == 0 {
			continue
		}
		fmt.Fprintf(&b, "mark %d", table)
		for _, v := range m.Marks[table] {
			fmt.Fprintf(&b, " %d", v)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
