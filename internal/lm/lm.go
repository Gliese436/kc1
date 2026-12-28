// Package lm is the language model behind the tables of kc1: a static dictionary
// of words and word parts, split over text so that the result is as short as
// possible, with a set of codes for each class of preceding character.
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
	// bits, and 21 otherwise. A bit says which, if RawBits is not zero.
	RawFirst rune
	RawBits  int

	classes  map[rune]int
	letters  int            // the class of letters that are not in classes
	others   int            // and of everything else
	index    map[string]int // tokens, and at notToken what only begins one
	maxRunes int
	escSym   int
	endSym   int
	kata     int
}

// Load reads a model file, and adds phrases to its dictionary.
func Load(data string, phrases []string) (*Model, error) {
	m := &Model{Marks: map[int][]int{}, classes: map[rune]int{}}
	sc := bufio.NewScanner(strings.NewReader(data))
	var kind string
	var classes int
	if !sc.Scan() {
		return nil, fmt.Errorf("the model is empty")
	}
	if _, err := fmt.Sscanf(sc.Text(), "kc1model %s %d %d %d %x %d", &kind, &classes, &m.letters, &m.others, &m.RawFirst, &m.RawBits); err != nil {
		return nil, fmt.Errorf("bad header %q: %w", sc.Text(), err)
	}
	var err error
	if m.Kind, err = ParseKind(kind); err != nil {
		return nil, err
	}
	if classes < 1 || classes > MarkTables || max(m.letters, m.others) >= classes {
		return nil, fmt.Errorf("bad classes in header %q", sc.Text())
	}
	m.Counts = make([][]int, classes)
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "class "); ok {
			var class int
			for i, f := range strings.Fields(rest) {
				if i == 0 {
					_, err = fmt.Sscan(f, &class)
				} else {
					var r rune
					_, err = fmt.Sscanf(f, "%x", &r)
					m.classes[r] = class
				}
				if err != nil || class < 0 || class >= classes {
					return nil, fmt.Errorf("bad class line %q", line)
				}
			}
			continue
		}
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
		counts, tok, ok := strings.Cut(line, " ")
		fields := strings.Split(counts, ",")
		if !ok || len(fields) > classes {
			return nil, fmt.Errorf("bad token line %q", line)
		}
		m.Tokens = append(m.Tokens, tok)
		for c := range classes {
			v := 0
			if c < len(fields) && fields[c] != "" {
				if _, err := fmt.Sscan(fields[c], &v); err != nil {
					return nil, fmt.Errorf("bad token line %q: %w", line, err)
				}
			}
			m.Counts[c] = append(m.Counts[c], v)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	m.reindex()
	if m.escSym < 0 || m.endSym < 0 {
		return nil, fmt.Errorf("the model has no escape or no end symbol")
	}
	total := 0
	for _, counts := range m.Counts {
		for _, v := range counts {
			total += v
		}
	}
	for _, p := range phrases {
		in, ok := m.prepare(p)
		if len(in) > 0 && in[0] == noShift {
			in = in[1:]
		}
		p = string(in)
		if !ok || len(in) < 2 || strings.ContainsRune(p, '\n') {
			continue
		}
		if _, dup := m.token(p); dup {
			continue
		}
		m.addToken(p, len(m.Tokens))
		m.Tokens = append(m.Tokens, p)
		for c := range m.Counts {
			m.Counts[c] = append(m.Counts[c], total/classes/2000)
		}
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
	m.index = make(map[string]int, 2*len(m.Tokens))
	for i, t := range m.Tokens {
		m.addToken(t, i)
	}
	find := func(r rune) int {
		if i, ok := m.token(string(r)); ok {
			return i
		}
		return -1
	}
	m.escSym, m.endSym, m.kata = find(escape), find(end), find(kataMode)
}

func (m *Model) addToken(t string, sym int) {
	for i := range t {
		if _, ok := m.index[t[:i]]; !ok && i > 0 {
			m.index[t[:i]] = notToken
		}
	}
	m.index[t] = sym
	m.maxRunes = max(m.maxRunes, utf8.RuneCountInString(t))
}

// token is the symbol of t, if it is in the dictionary.
func (m *Model) token(t string) (int, bool) {
	sym, ok := m.index[t]
	return sym, ok && sym != notToken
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
	w := make(map[int][]int, len(m.Counts)+len(m.Marks))
	for c, counts := range m.Counts {
		w[c] = make([]int, len(m.Tokens))
		for i, v := range counts {
			w[c][i] = 1 + 20*v + totals[i]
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

// class is the token table to use after prev, which is 0 at the start of text.
func (m *Model) class(prev rune) int {
	if c, ok := m.classes[prev]; ok {
		return c
	}
	if isLetter(prev) {
		return m.letters
	}
	return m.others
}

func isLetter(r rune) bool { return unicode.IsLetter(r) || unicode.IsMark(r) }

// Letters whose case does not survive a round trip count as neither.
func isLower(r rune) bool { u := unicode.ToUpper(r); return u != r && unicode.ToLower(u) == r }
func isUpper(r rune) bool { l := unicode.ToLower(r); return l != r && unicode.ToUpper(l) == r }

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
		if isControl(r) {
			return nil, false
		}
		if m.Kind != Kana {
			start := !s.inside
			switch {
			case start && isLower(r):
				out = append(out, noShift)
			case !start && isUpper(r):
				out = append(out, shift)
			}
			if isUpper(r) {
				r = unicode.ToLower(r)
			}
			s.next(r)
		}
		out = append(out, r)
	}
	return out, true
}

// Encode splits text into the steps that cost least, with the end symbol after
// them if ended is set. ok is false if text cannot be encoded with this model.
func (m *Model) Encode(text string, costs Costs, ended bool) (steps []Step, ok bool) {
	in, ok := m.prepare(text)
	if !ok {
		return nil, false
	}
	steps = m.split(in, func(table, sym int) float64 { return float64(costs[table][sym]) })
	if ended {
		steps = append(steps, m.endStep(in))
	}
	return steps, true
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
	switch {
	case m.RawBits == 0:
		return 21
	case m.InWindow(r):
		return 1 + m.RawBits
	}
	return 22
}

// InWindow reports whether the short form of a bare character can be used for r.
func (m *Model) InWindow(r rune) bool {
	return m.RawBits > 0 && r >= m.RawFirst && r < m.RawFirst+1<<m.RawBits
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
				total += float64(m.RawCost(s.Raw))
			}
		}
		if total < best[to].cost {
			best[to] = node{cost: total, from: from, n: copy(best[to].steps[:], steps)}
			copy(best[to].steps[:], steps)
		}
	}
	buf := make([]byte, m.maxRunes*utf8.UTFMax)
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
		for mode := range 2 {
			at := 2*i + mode
			if math.IsInf(best[at].cost, 1) {
				continue
			}
			n := 0
			for l := 0; l < m.maxRunes && i+l < len(in); l++ {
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
