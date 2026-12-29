// Package kc1 compresses short chat messages, one at a time or in batches, where
// general compressors make them larger.
//
// It has static tables for each script and no state between messages. Both sides
// must use the same version of the package and the same [Phrases].
package kc1

import (
	"embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Gliese436/kc1/internal/lm"
)

// The context of a message: the language it is expected to be in. Any text can be
// encoded in any context. [CtxFor] gives the one of a language code.
const (
	CtxLatin = 0 // an unknown language, mostly in Latin script
	CtxKo    = 1
	CtxHanja = 2 // Chinese, if it is not known in which script

	CtxEnglish    = 3
	CtxJapanese   = 4
	CtxChinese    = 5 // Simplified
	CtxChineseTW  = 6 // Traditional
	CtxFilipino   = 7
	CtxIndonesian = 8
	CtxMalay      = 9
	CtxRussian    = 10
	CtxFrench     = 11
	CtxHindi      = 12
	CtxVietnamese = 13
	CtxThai       = 14
	CtxSpanish    = 15
	CtxGerman     = 16
	CtxItalian    = 17
	CtxPortuguese = 18
	CtxTurkish    = 19
	CtxArabic     = 20
	CtxDutch      = 21
	CtxPolish     = 22
	CtxHungarian  = 23
	CtxFinnish    = 24
	CtxCzech      = 25
	CtxSwedish    = 26
	CtxRomanian   = 27
	CtxUkrainian  = 28
	CtxHebrew     = 29
	CtxGreek      = 30
	CtxPersian    = 31

	numCtx = 32
)

// languages has the model file of each context, and the script table for
// messages, or the whole context, that the model does not suit.
var languages = [numCtx]struct {
	code   string
	script int
}{
	CtxLatin:      {"", CtxLatin},
	CtxKo:         {"ko", CtxKo},
	CtxHanja:      {"", CtxHanja},
	CtxEnglish:    {"en", CtxLatin},
	CtxJapanese:   {"ja", CtxHanja},
	CtxChinese:    {"zh", CtxHanja},
	CtxChineseTW:  {"zh-TW", CtxHanja},
	CtxFilipino:   {"tl", CtxLatin},
	CtxIndonesian: {"id", CtxLatin},
	CtxMalay:      {"ms", CtxLatin},
	CtxRussian:    {"ru", CtxLatin},
	CtxFrench:     {"fr", CtxLatin},
	CtxHindi:      {"hi", CtxLatin},
	CtxVietnamese: {"vi", CtxLatin},
	CtxThai:       {"th", CtxLatin},
	CtxSpanish:    {"es", CtxLatin},
	CtxGerman:     {"de", CtxLatin},
	CtxItalian:    {"it", CtxLatin},
	CtxPortuguese: {"pt", CtxLatin},
	CtxTurkish:    {"tr", CtxLatin},
	CtxArabic:     {"ar", CtxLatin},
	CtxDutch:      {"nl", CtxLatin},
	CtxPolish:     {"pl", CtxLatin},
	CtxHungarian:  {"hu", CtxLatin},
	CtxFinnish:    {"fi", CtxLatin},
	CtxCzech:      {"cs", CtxLatin},
	CtxSwedish:    {"sv", CtxLatin},
	CtxRomanian:   {"ro", CtxLatin},
	CtxUkrainian:  {"uk", CtxLatin},
	CtxHebrew:     {"he", CtxLatin},
	CtxGreek:      {"el", CtxLatin},
	CtxPersian:    {"fa", CtxLatin},
}

// CtxFor returns the context for a language code such as "en" or "zh-TW", and
// CtxLatin for a language without a model.
func CtxFor(lang string) int {
	for ctx, l := range languages {
		if l.code == lang && lang != "" {
			return ctx
		}
	}
	return CtxLatin
}

// Phrases are words that an application expects often, such as names. They are
// part of the wire format.
type Phrases struct {
	Korean   []string
	Latin    []string // lowercase; used in every language but Chinese and Japanese
	Han      []string // Chinese, in either script; used for Japanese too
	Japanese []string
}

// Codec encodes and decodes messages. It is safe for concurrent use.
type Codec struct {
	t       *codecTables
	phrases Phrases
	models  [numCtx]struct {
		once  sync.Once
		coder *modelCoder
	}
}

// Models are built by models/train.sh from sentences of tatoeba.org (CC BY 2.0 FR)
// and OpenSubtitles word frequencies.
//
//go:embed models/*.txt
var modelFiles embed.FS

// New builds a codec. The model of a language takes a few milliseconds and
// a few megabytes when it is first used, so make one codec and keep it.
func New(p Phrases) *Codec {
	return &Codec{t: newCodecTables(p), phrases: Phrases{
		Korean: slices.Clone(p.Korean), Latin: slices.Clone(p.Latin), Han: slices.Clone(p.Han), Japanese: slices.Clone(p.Japanese),
	}}
}

// Warm loads the models of all languages, so that no message has to wait for one.
func (c *Codec) Warm() {
	var wg sync.WaitGroup
	for ctx := range numCtx {
		wg.Go(func() { c.model(ctx) })
	}
	wg.Wait()
}

func (c *Codec) model(ctx int) *modelCoder {
	if ctx < 0 || ctx >= numCtx || languages[ctx].code == "" {
		return nil
	}
	slot := &c.models[ctx]
	slot.once.Do(func() {
		var phrases []string
		switch ctx {
		case CtxKo:
			phrases = slices.Concat(c.phrases.Korean, c.phrases.Latin)
		case CtxChinese, CtxChineseTW:
			phrases = c.phrases.Han
		case CtxJapanese:
			phrases = slices.Concat(c.phrases.Japanese, c.phrases.Han)
		default:
			phrases = c.phrases.Latin
		}
		data, err := modelFiles.ReadFile("models/" + languages[ctx].code + ".txt")
		if err != nil {
			panic("kc1: " + err.Error())
		}
		slot.coder = newModelCoder(string(data), phrases)
	})
	return slot.coder
}

var (
	stepPool = sync.Pool{
		New: func() any {
			s := make([]lm.Step, 0, 64)
			return &s
		},
	}
	bwPool = sync.Pool{
		New: func() any {
			return &bitWriter{buf: make([]byte, 0, 128)}
		},
	}
)

// EncodeText compresses one message.
func (c *Codec) EncodeText(ctx int, text string) []byte {
	if text == "" {
		return nil
	}
	w := bitWriter{buf: make([]byte, 0, max(16, len(text)/2))}
	c.encodeMessage(&w, ctx, text, false)
	return w.FinishAllOnes()
}

// DecodeText restores what EncodeText made with the same context. Text that is
// not valid UTF-8 comes back with U+FFFD for the invalid bytes.
func (c *Codec) DecodeText(ctx int, data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	return c.decodeMessage(newBitReader(data), ctx, false)
}

// toPadding is the character count of a message that ends where the data does.
const toPadding = -1

func scriptOf(ctx int) int {
	if ctx < 0 || ctx >= numCtx {
		return CtxLatin
	}
	return languages[ctx].script
}

// encodeMessage writes text with the model of its language or with the script
// tables, whichever is shorter. A bit says which, if there is a model. A framed
// message says where it ends, so that more can follow.
func (c *Codec) encodeMessage(w *bitWriter, ctx int, text string, framed bool) {
	if m := c.model(ctx); m != nil {
		sp := stepPool.Get().(*[]lm.Step)
		steps, mBits, escapes, ok := m.lm.EncodeInto(text, m.costs, framed, *sp)
		if ok && ((escapes == 0 && mBits <= len(text)*5) || mBits <= len(text)*3) {
			// Fast path: when the language model has zero escapes and achieves
			// <= 5 bits/UTF-8-byte, the script fallback cannot beat it.
			w.WriteBits(0, 1)
			m.write(w, steps)
			*sp = steps[:0]
			stepPool.Put(sp)
			return
		}
		scripts := bwPool.Get().(*bitWriter)
		scripts.reset()
		if framed {
			writeVarBits(scripts, uint32(utf8.RuneCountInString(text)))
		}
		c.t.encodeTextInto(scripts, scriptOf(ctx), text)
		if ok && mBits <= scripts.BitLen() {
			w.WriteBits(0, 1)
			m.write(w, steps)
		} else {
			w.WriteBits(1, 1)
			w.append(scripts)
		}
		*sp = steps[:0]
		stepPool.Put(sp)
		bwPool.Put(scripts)
		return
	}
	if framed {
		writeVarBits(w, uint32(utf8.RuneCountInString(text)))
	}
	c.t.encodeTextInto(w, scriptOf(ctx), text)
}

func (c *Codec) decodeMessage(r *bitReader, ctx int, framed bool) (string, error) {
	if m := c.model(ctx); m != nil {
		scripts, err := r.ReadBit()
		if err != nil {
			return "", err
		}
		if scripts == 0 {
			return m.read(r, framed)
		}
	}
	count := toPadding
	if framed {
		n, err := readVarBits(r)
		if err != nil {
			return "", err
		}
		count = int(n)
	}
	return c.t.decodeText(r, scriptOf(ctx), count)
}

func (w *bitWriter) append(o *bitWriter) {
	for _, b := range o.buf {
		w.writeByte(b)
	}
	if o.nbits > 0 {
		w.WriteBits(uint32(o.acc&((1<<o.nbits)-1)), o.nbits)
	}
}

// modelCoder is a language model with a code for every symbol.
type modelCoder struct {
	lm     *lm.Model
	tables []*huffTable
	costs  lm.Costs
}

func newModelCoder(data string, phrases []string) *modelCoder {
	model, err := lm.Load(data, phrases)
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
		h := buildCanonicalHuffman(weights, table < lm.MarkTables)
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

func (m *modelCoder) write(w *bitWriter, steps []lm.Step) {
	rawBits := m.lm.RawBits
	for _, s := range steps {
		m.tables[s.Table].encode(w, s.Sym)
		if !s.Escaped {
			continue
		}
		if rawBits > 0 {
			if m.lm.InWindow(s.Raw) {
				w.WriteBits(1, 1)
				w.WriteBits(uint32(s.Raw-m.lm.RawFirst), uint8(rawBits))
			} else if lm.InEmoji(s.Raw) {
				w.WriteBits(0b01, 2)
				w.WriteBits(uint32(s.Raw-lm.EmojiFirst), lm.EmojiBits)
			} else {
				w.WriteBits(0b00, 2)
				writeRawRune(w, s.Raw)
			}
			continue
		}
		if s.Raw >= 0x00C0 && s.Raw <= 0x017F {
			w.WriteBits(1, 1)
			w.WriteBits(uint32(s.Raw-0x00C0), 8)
		} else if s.Raw >= 0x0218 && s.Raw <= 0x021B {
			w.WriteBits(1, 1)
			w.WriteBits(uint32(192+(s.Raw-0x0218)), 8)
		} else if lm.InEmoji(s.Raw) {
			w.WriteBits(0b01, 2)
			w.WriteBits(uint32(s.Raw-lm.EmojiFirst), lm.EmojiBits)
		} else {
			w.WriteBits(0b00, 2)
			writeRawRune(w, s.Raw)
		}
	}
}

func (m *modelCoder) readRaw(r *bitReader) (rune, error) {
	if m.lm.RawBits > 0 {
		short, err := r.ReadBit()
		if err != nil {
			return 0, err
		}
		if short == 1 {
			v, err := r.ReadBits(uint8(m.lm.RawBits))
			return m.lm.RawFirst + rune(v), err
		}
		emoji, err := r.ReadBit()
		if err != nil {
			return 0, err
		}
		if emoji == 1 {
			v, err := r.ReadBits(lm.EmojiBits)
			return lm.EmojiFirst + rune(v), err
		}
		return readRawRune(r)
	}
	return readTableRawRune(r)
}

func (m *modelCoder) read(r *bitReader, framed bool) (string, error) {
	var out strings.Builder
	d := m.lm.NewDecoder()
	for !d.Done() {
		table, raw := d.Next()
		if raw {
			ru, err := m.readRaw(r)
			if err != nil {
				return "", err
			}
			d.Raw(ru, &out)
			continue
		}
		if !framed && table < lm.MarkTables && r.IsAllOnesPadding() {
			break
		}
		sym, err := m.tables[table].decode(r)
		if err != nil {
			return "", err
		}
		d.Symbol(sym, &out)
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
