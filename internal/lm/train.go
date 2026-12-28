package lm

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// Train builds a model file with a dictionary of size words from lines of text.
//
// It starts from the most frequent character sequences, and repeatedly splits the
// text with the current dictionary and keeps the entries that save the most.
func Train(kind Kind, lines []string, size int) string {
	m := &Model{Kind: kind, Marks: map[int][]int{}}
	var texts [][]rune
	count := map[string]float64{}
	for _, line := range lines {
		in, ok := m.prepare(line)
		if !ok {
			continue
		}
		texts = append(texts, in)
		s := string(in)
		for i := range s { // every run of up to maxTokenRunes characters
			n, end := 0, i
			for n < maxTokenRunes && end < len(s) {
				_, w := utf8.DecodeRuneInString(s[end:])
				end += w
				n++
				count[s[i:end]]++
			}
		}
	}

	keep := map[string]float64{}
	var words []string
	for tok, n := range count {
		if utf8.RuneCountInString(tok) == 1 {
			if n >= 3 && !isControl(rune(tok[0])) || tok[0] < 0x80 {
				keep[tok] = n
			}
		} else if n >= 20 {
			words = append(words, tok)
		}
	}
	gain := func(tok string) float64 { return count[tok] * float64(utf8.RuneCountInString(tok)-1) }
	best := func(toks []string, value func(string) float64, n int) []string {
		slices.SortFunc(toks, func(a, b string) int {
			if va, vb := value(a), value(b); va != vb {
				if va > vb {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		return toks[:min(n, len(toks))]
	}
	words = best(words, gain, size*8)

	// What must be codable: everything typed on a keyboard, and kana by parts.
	single := func(r rune) { keep[string(r)] += 1 }
	for r := rune(' '); r <= '~'; r++ {
		single(r)
	}
	single(escape)
	if kind == English {
		single(shift)
		single(noShift)
	} else {
		single(kataMode)
		for r := range splitKana {
			delete(keep, string(r))
			delete(keep, string(r+kataShift))
		}
		for _, k := range splitKana {
			keep[string(k.base)] = 1
		}
	}
	singles := make([]string, 0, len(keep))
	for tok := range keep {
		singles = append(singles, tok)
	}
	slices.Sort(singles)

	// Until there is something better, a token costs what its frequency says.
	setup := func(words []string) {
		m.Tokens = append(slices.Clone(singles), words...)
		for c := range Classes {
			m.Counts[c] = make([]int, len(m.Tokens))
		}
		m.Marks = map[int][]int{}
		for base, marks := range kanaMarks {
			for v := range 4 {
				m.Marks[Classes+int(base-kanaFirst)*4+v] = make([]int, len(marks))
			}
		}
		m.reindex()
	}
	setup(words)
	for i, tok := range m.Tokens {
		for c := range Classes {
			m.Counts[c][i] = int(count[tok])/Classes + 1
		}
		if kind == Japanese && kanaMarks[[]rune(tok)[0]] != nil && utf8.RuneCountInString(tok) == 1 {
			for _, mark := range kanaMarks[[]rune(tok)[0]] {
				r := joinKana[kana{[]rune(tok)[0], mark}]
				m.Counts[1][i] += int(count[string(r)])
			}
		}
	}

	for _, n := range []int{size * 4, size * 2, size * 3 / 2, size * 5 / 4, size, size, size} {
		// Costs from the counts so far.
		weights := m.Weights()
		bits := map[int][]float64{}
		for t, w := range weights {
			total := 0
			for _, v := range w {
				total += v
			}
			b := make([]float64, len(w))
			for i, v := range w {
				b[i] = -math.Log2(float64(v) / float64(total))
			}
			bits[t] = b
		}
		used, marks := make([][Classes]int, len(m.Tokens)), map[int][]int{}
		for _, in := range texts {
			for _, s := range m.split(in, func(t, sym int) float64 { return bits[t][sym] }) {
				if s.Table < Classes {
					used[s.Sym][s.Table]++
				} else {
					if marks[s.Table] == nil {
						marks[s.Table] = make([]int, len(m.Marks[s.Table]))
					}
					marks[s.Table][s.Sym]++
				}
			}
		}
		// What a word saves over spelling it out.
		saves, seen := map[string]float64{}, map[string][Classes]int{}
		words = words[:0]
		for i, tok := range m.Tokens {
			seen[tok] = used[i]
			if i < len(singles) {
				continue
			}
			spelled := 0.0
			for _, s := range m.split([]rune(tok), func(t, sym int) float64 {
				if sym == i && t < Classes {
					return 1e6 // not with itself
				}
				return bits[t][sym]
			}) {
				spelled += bits[s.Table][s.Sym]
			}
			for c, v := range used[i] {
				saves[tok] += float64(v) * (spelled - bits[c][i])
			}
			words = append(words, tok)
		}
		words = best(words, func(tok string) float64 { return saves[tok] }, n)
		setup(words)
		for i, tok := range m.Tokens {
			for c := range Classes {
				m.Counts[c][i] = seen[tok][c]
			}
		}
		for t, v := range marks {
			m.Marks[t] = v
		}
	}

	var b strings.Builder
	for i, tok := range m.Tokens {
		for c := range Classes {
			fmt.Fprintf(&b, "%d ", m.Counts[c][i])
		}
		b.WriteString(tok)
		b.WriteByte('\n')
	}
	tables := make([]int, 0, len(m.Marks))
	for t := range m.Marks {
		tables = append(tables, t)
	}
	slices.Sort(tables)
	for _, t := range tables {
		if slices.Max(m.Marks[t]) == 0 {
			continue
		}
		fmt.Fprintf(&b, "mark %d", t)
		for _, v := range m.Marks[t] {
			fmt.Fprintf(&b, " %d", v)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
