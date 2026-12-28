// Package lm is the language model behind the English and Japanese tables of kc1:
// a static dictionary of words and word parts, split over text so that the result
// is as short as possible, with a set of codes for each kind of preceding
// character.
//
// The package turns text into steps, each a symbol of one of a number of tables,
// and back. Turning symbols into bits is left to the caller.
package lm

import (
	"bufio"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind selects how text is prepared for the dictionary.
type Kind int

const (
	// English writes capitals as a shift and a small letter, and leaves out the
	// shift at the start of a sentence.
	English Kind = iota
	// Japanese codes kana outside the dictionary as base, mark and script.
	Japanese
)

// Classes is the number of main tables, one for each class of preceding
// character. Tables from there on code the marks of kana.
const Classes = 4

const maxTokenRunes = 12

const notToken = -1

// Control characters of prepared text. Text that has them is not encodable.
const (
	shift    = '\x01' // the next letter is a capital
	noShift  = '\x02' // the next letter starts a sentence and is small
	kataMode = '\x03' // from here kana are the other script; only a token of its own
	escape   = '\x04' // a character that is not in the dictionary follows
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
	Counts [Classes][]int
	Marks  map[int][]int // by table, in the order of kanaMarks

	index  map[string]int // tokens, and at notToken what only begins one
	escSym int
	kata   int
}

// Load reads a model file, and adds phrases to its dictionary.
func Load(kind Kind, data string, phrases []string) (*Model, error) {
	m := &Model{Kind: kind, Marks: map[int][]int{}}
	sc := bufio.NewScanner(strings.NewReader(data))
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "mark "); ok {
			var table int
			counts := make([]int, 3)
			n, _ := fmt.Sscan(rest, &table, &counts[0], &counts[1], &counts[2])
			if n < 3 {
				return nil, fmt.Errorf("bad mark line %q", line)
			}
			m.Marks[table] = counts[:n-1]
			continue
		}
		fields := strings.SplitN(line, " ", Classes+1)
		if len(fields) != Classes+1 {
			return nil, fmt.Errorf("bad token line %q", line)
		}
		m.Tokens = append(m.Tokens, fields[Classes])
		for c := range Classes {
			var v int
			if _, err := fmt.Sscan(fields[c], &v); err != nil {
				return nil, fmt.Errorf("bad token line %q: %w", line, err)
			}
			m.Counts[c] = append(m.Counts[c], v)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	m.reindex()
	if m.escSym < 0 {
		return nil, fmt.Errorf("the model has no escape symbol")
	}
	total := 0
	for c := range Classes {
		for _, v := range m.Counts[c] {
			total += v
		}
	}
	for _, p := range phrases {
		if n := utf8.RuneCountInString(p); n < 2 || n > maxTokenRunes || strings.ContainsFunc(p, isControl) {
			continue
		}
		if _, dup := m.token(p); dup {
			continue
		}
		m.addToken(p, len(m.Tokens))
		m.Tokens = append(m.Tokens, p)
		for c := range Classes {
			m.Counts[c] = append(m.Counts[c], total/Classes/2000)
		}
	}
	// A base that was never seen with a mark still needs codes for all of them.
	if kind == Japanese {
		for base, marks := range kanaMarks {
			for v := range 4 {
				t := Classes + int(base-kanaFirst)*4 + v
				if len(m.Marks[t]) != len(marks) {
					m.Marks[t] = make([]int, len(marks))
				}
			}
		}
	}
	return m, nil
}

func isControl(r rune) bool { return r >= shift && r <= escape || r == '\n' }

func (m *Model) reindex() {
	m.index = make(map[string]int, len(m.Tokens))
	m.escSym, m.kata = -1, -1
	for i, t := range m.Tokens {
		m.addToken(t, i)
	}
	if i, ok := m.index[string(escape)]; ok {
		m.escSym = i
	}
	if i, ok := m.index[string(kataMode)]; ok {
		m.kata = i
	}
}

func (m *Model) addToken(t string, sym int) {
	for i := range t {
		if _, ok := m.index[t[:i]]; !ok && i > 0 {
			m.index[t[:i]] = notToken
		}
	}
	m.index[t] = sym
}

// token is the symbol of t, if it is in the dictionary.
func (m *Model) token(t string) (int, bool) {
	sym, ok := m.index[t]
	return sym, ok && sym != notToken
}

// Weights are the symbol weights of every table, with nothing at zero. A table
// that has seen little leans on what all of them have seen.
func (m *Model) Weights() map[int][]int {
	w := make(map[int][]int, Classes+len(m.Marks))
	for c := range Classes {
		w[c] = make([]int, len(m.Tokens))
		for i := range m.Tokens {
			total := 0
			for d := range Classes {
				total += m.Counts[d][i]
			}
			w[c][i] = 1 + 20*m.Counts[c][i] + total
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

// class is the main table to use after prev, which is 0 at the start of text.
func (m *Model) class(prev rune) int {
	if prev == 0 {
		return 0
	}
	if m.Kind == English {
		switch {
		case prev == ' ':
			return 1
		case prev >= 'a' && prev <= 'z':
			return 2
		}
		return 3
	}
	if _, _, ok := split(prev); ok || prev == 'ー' {
		return 1
	}
	if unicode.Is(unicode.Han, prev) {
		return 2
	}
	return 3
}

func isLower(r rune) bool { return r >= 'a' && r <= 'z' }
func isUpper(r rune) bool { return r >= 'A' && r <= 'Z' }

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

func (m *Model) prepare(text string) ([]rune, bool) {
	out := make([]rune, 0, len(text)+4)
	var s sentence
	for _, r := range text {
		if r >= shift && r <= escape {
			return nil, false
		}
		if m.Kind == English {
			start := !s.inside
			switch {
			case start && isLower(r):
				out = append(out, noShift)
			case !start && isUpper(r):
				out = append(out, shift)
			}
			if isUpper(r) {
				r += 'a' - 'A'
			}
			s.next(r)
		}
		out = append(out, r)
	}
	return out, true
}

// Encode splits text into the steps that cost least. ok is false if text cannot
// be encoded with this model.
func (m *Model) Encode(text string, costs Costs) (steps []Step, ok bool) {
	in, ok := m.prepare(text)
	if !ok {
		return nil, false
	}
	return m.split(in, func(table, sym int) float64 { return float64(costs[table][sym]) }), true
}

// split finds the cheapest path through the text. A state is a position and
// whether kana are currently katakana; the class of the preceding character
// follows from the position, so the path is the true optimum.
func (m *Model) split(in []rune, cost func(table, sym int) float64) []Step {
	type node struct {
		cost  float64
		from  int // the state before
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
				total += 21
			}
		}
		if total < best[to].cost {
			best[to] = node{cost: total, from: from, n: copy(best[to].steps[:], steps)}
			copy(best[to].steps[:], steps)
		}
	}
	var buf [maxTokenRunes * utf8.UTFMax]byte
	for i, r := range in {
		var prev rune
		if i > 0 {
			prev = in[i-1]
		}
		class := m.class(prev)
		k, kata, isKana := kana{}, false, false
		if m.Kind == Japanese {
			k, kata, isKana = split(r)
		}
		for mode := range 2 {
			at := 2*i + mode
			if math.IsInf(best[at].cost, 1) {
				continue
			}
			n := 0
			for l := 0; l < maxTokenRunes && i+l < len(in); l++ {
				n += utf8.EncodeRune(buf[n:], in[i+l])
				sym, ok := m.index[string(buf[:n])]
				if !ok && !(l == 0 && isKana) {
					break // nor does anything longer start like this
				}
				if l == 0 && isKana {
					continue // below
				}
				if sym != notToken {
					relax(at, 2*(i+l+1)+mode, Step{Table: class, Sym: sym})
				}
			}
			if !isKana {
				if math.IsInf(best[2*(i+1)+mode].cost, 1) || m.missing(r) {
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
			steps[c] = Step{Table: class, Sym: m.index[string(k.base)]}
			c++
			if marks := kanaMarks[k.base]; marks != nil {
				for j, mark := range marks {
					if mark == k.mark {
						steps[c] = Step{Table: markTable(k.base, prev, kata), Sym: j}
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

func (m *Model) missing(r rune) bool {
	_, ok := m.token(string(r))
	return !ok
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

// Raw takes the bare character that follows an escape.
func (d *Decoder) Raw(r rune, out *strings.Builder) int {
	d.raw = false
	return d.emit(r, out)
}

// Symbol takes a symbol of the table that Next named, writes what it stands for
// to out, and returns the number of characters written.
func (d *Decoder) Symbol(sym int, out *strings.Builder) int {
	if d.base != 0 {
		r := joinKana[kana{d.base, kanaMarks[d.base][sym]}]
		d.base = 0
		return d.kana(r, out)
	}
	switch sym {
	case d.m.escSym:
		d.raw = true
		return 0
	case d.m.kata:
		d.katakana = !d.katakana
		return 0
	}
	tok := d.m.Tokens[sym]
	if d.m.Kind == Japanese {
		if r, n := utf8.DecodeRuneInString(tok); n == len(tok) {
			if _, _, ok := split(r); ok {
				if kanaMarks[r] != nil {
					d.base, d.table = r, markTable(r, d.prev, d.katakana)
					return 0
				}
				return d.kana(r, out)
			}
		}
	}
	n := 0
	for _, r := range tok {
		n += d.emit(r, out)
	}
	return n
}

func (d *Decoder) kana(r rune, out *strings.Builder) int {
	if d.katakana {
		r += kataShift
	}
	return d.emit(r, out)
}

func (d *Decoder) emit(r rune, out *strings.Builder) int {
	d.prev = r
	if d.m.Kind == English {
		if r == shift || r == noShift {
			d.shift = r
			return 0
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
			r -= 'a' - 'A'
		}
	}
	out.WriteRune(r)
	return 1
}
