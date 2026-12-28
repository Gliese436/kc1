// Package kc1 compresses short chat messages, one at a time or in batches, where
// general compressors make them larger.
//
// It has static tables for each script and no state between messages. Both sides
// must use the same version of the package and the same [Phrases].
package kc1

import (
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Gliese436/kc1/internal/lm"
)

// The context a message starts in: what most of it is expected to be. Any text
// can be encoded in any context.
const (
	CtxLatin    = 0 // Latin script other than English, and the scripts without a table
	CtxKo       = 1 // Korean
	CtxHanja    = 2 // Chinese, Simplified or Traditional
	CtxEnglish  = 3
	CtxJapanese = 4
)

// Phrases are words that an application expects often, such as names. They are
// part of the wire format.
type Phrases struct {
	Korean   []string
	Latin    []string // lowercase; used for English too
	Han      []string // Chinese, in either script
	Japanese []string
}

// Codec encodes and decodes messages. It is safe for concurrent use.
type Codec struct {
	t        *codecTables
	english  *modelCoder
	japanese *modelCoder
}

// Models are built by cmd/kc1train from sentences of tatoeba.org (CC BY 2.0 FR).
var (
	//go:embed models/en.txt
	englishModel string
	//go:embed models/ja.txt
	japaneseModel string
)

// New builds the tables of a codec, which takes some milliseconds: make one and
// keep it.
func New(p Phrases) *Codec {
	return &Codec{
		t:        newCodecTables(p),
		english:  newModelCoder(lm.English, englishModel, p.Latin),
		japanese: newModelCoder(lm.Japanese, japaneseModel, append(p.Japanese[:len(p.Japanese):len(p.Japanese)], p.Han...)),
	}
}

// EncodeText compresses one message.
func (c *Codec) EncodeText(ctx int, text string) []byte {
	if text == "" {
		return nil
	}
	w := &bitWriter{}
	c.encodeMessage(w, ctx, text)
	return w.FinishAllOnes()
}

// DecodeText restores what EncodeText made with the same context. Text that is
// not valid UTF-8 comes back with U+FFFD for the invalid bytes.
func (c *Codec) DecodeText(ctx int, data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	return c.decodeMessage(newBitReader(data), ctx, toPadding)
}

// toPadding is the character count of a message that ends where the data does.
const toPadding = -1

func (c *Codec) model(ctx int) *modelCoder {
	switch ctx {
	case CtxEnglish:
		return c.english
	case CtxJapanese:
		return c.japanese
	}
	return nil
}

// scriptCtx is the table to start in where a language's model is not used.
func scriptCtx(ctx int) int {
	switch ctx {
	case CtxKo, CtxHanja:
		return ctx
	case CtxJapanese:
		return CtxHanja
	}
	return CtxLatin
}

// encodeMessage writes text with the model of its language or with the script
// tables, whichever is shorter. A bit says which, if there is a model.
func (c *Codec) encodeMessage(w *bitWriter, ctx int, text string) {
	m := c.model(ctx)
	if m == nil {
		c.t.encodeTextInto(w, scriptCtx(ctx), text)
		return
	}
	scripts := &bitWriter{}
	c.t.encodeTextInto(scripts, scriptCtx(ctx), text)
	if steps, ok := m.lm.Encode(text, m.costs); ok && m.bits(steps) <= scripts.BitLen() {
		w.WriteBits(0, 1)
		m.write(w, steps)
		return
	}
	w.WriteBits(1, 1)
	w.append(scripts)
}

func (c *Codec) decodeMessage(r *bitReader, ctx, count int) (string, error) {
	if m := c.model(ctx); m != nil {
		scripts, err := r.ReadBit()
		if err != nil {
			return "", err
		}
		if scripts == 0 {
			return m.read(r, count)
		}
	}
	return c.t.decodeText(r, scriptCtx(ctx), count)
}

func (w *bitWriter) append(o *bitWriter) {
	for _, b := range o.buf {
		w.writeByte(b)
	}
	w.WriteBits(uint32(o.cur), o.nbits)
}

// modelCoder is a language model with a code for every symbol.
type modelCoder struct {
	lm     *lm.Model
	tables []*huffTable
	costs  lm.Costs
}

func newModelCoder(kind lm.Kind, data string, phrases []string) *modelCoder {
	model, err := lm.Load(kind, data, phrases)
	if err != nil {
		panic("kc1: embedded model: " + err.Error())
	}
	m := &modelCoder{lm: model}
	for table, weights := range model.Weights() {
		for len(m.tables) <= table {
			m.tables = append(m.tables, nil)
			m.costs = append(m.costs, nil)
		}
		// The code of a kana's mark never starts a token.
		h := buildCanonicalHuffman(weights, table < lm.Classes)
		if h.maxLen > 32 {
			panic(fmt.Sprintf("kc1: a code of table %d has %d bits", table, h.maxLen))
		}
		costs := make([]uint8, len(h.codes))
		for i, c := range h.codes {
			costs[i] = c.len
		}
		m.tables[table], m.costs[table] = h, costs
	}
	return m
}

func (m *modelCoder) bits(steps []lm.Step) int {
	n := 0
	for _, s := range steps {
		n += int(m.costs[s.Table][s.Sym])
		if s.Escaped {
			n += 21
		}
	}
	return n
}

func (m *modelCoder) write(w *bitWriter, steps []lm.Step) {
	for _, s := range steps {
		m.tables[s.Table].encode(w, s.Sym)
		if s.Escaped {
			writeRawRune(w, s.Raw)
		}
	}
}

func (m *modelCoder) read(r *bitReader, count int) (string, error) {
	var out strings.Builder
	d := m.lm.NewDecoder()
	for n := 0; n != count; {
		table, raw := d.Next()
		if count == toPadding && !raw && table < lm.Classes && r.IsAllOnesPadding() {
			break
		}
		if raw {
			ru, err := readRawRune(r)
			if err != nil {
				return "", err
			}
			n += d.Raw(ru, &out)
		} else {
			sym, err := m.tables[table].decode(r)
			if err != nil {
				return "", err
			}
			n += d.Symbol(sym, &out)
		}
		if count >= 0 && n > count {
			return "", errors.New("message is longer than its length")
		}
		if count == toPadding {
			n = 0
		}
	}
	return out.String(), nil
}

// decodeText decodes count characters written by encodeTextInto, or all there are.
func (t *codecTables) decodeText(r *bitReader, ctx, count int) (string, error) {
	var out strings.Builder
	fold := false
	for n := 0; n != count; {
		if count == toPadding && r.IsAllOnesPadding() {
			break
		}
		s, next, err := t.decodeNextToken(r, ctx, &fold)
		if err != nil {
			return "", err
		}
		ctx = next
		out.WriteString(s)
		if count >= 0 {
			if n += utf8.RuneCountInString(s); n > count {
				return "", errors.New("message is longer than its length")
			}
		}
	}
	return out.String(), nil
}
