package kc1

import (
	"container/heap"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"unicode/utf8"
)

// bitWriter packs variable-length codes MSB-first and terminates with all-1s padding
// so no explicit EOF symbol is needed.
type bitWriter struct {
	buf   []byte
	cur   byte
	nbits uint8
}

func (w *bitWriter) WriteBits(code uint32, length uint8) {
	for i := int(length) - 1; i >= 0; i-- {
		w.cur = (w.cur << 1) | byte((code>>uint(i))&1)
		w.nbits++
		if w.nbits == 8 {
			w.buf = append(w.buf, w.cur)
			w.cur = 0
			w.nbits = 0
		}
	}
}

func (w *bitWriter) writeByte(b byte) {
	w.WriteBits(uint32(b), 8)
}

// FinishAllOnes pads the remaining 0..7 bits with 1s and returns the byte slice.
func (w *bitWriter) FinishAllOnes() []byte {
	if w.nbits > 0 {
		rem := 8 - w.nbits
		w.cur = (w.cur << rem) | ((1 << rem) - 1)
		w.buf = append(w.buf, w.cur)
		w.cur = 0
		w.nbits = 0
	}
	return w.buf
}

func (w *bitWriter) BitLen() int {
	return len(w.buf)*8 + int(w.nbits)
}

// bitReader reads MSB-first bit streams and recognizes all-1s tail padding.
type bitReader struct {
	buf    []byte
	bitPos int
	total  int
}

func newBitReader(data []byte) *bitReader {
	return &bitReader{
		buf:   data,
		total: len(data) * 8,
	}
}

func (r *bitReader) Remaining() int {
	return r.total - r.bitPos
}

func (r *bitReader) ReadBit() (uint8, error) {
	if r.bitPos >= r.total {
		return 0, errors.New("unexpected EOF in bit stream")
	}
	b := (r.buf[r.bitPos>>3] >> uint(7-(r.bitPos&7))) & 1
	r.bitPos++
	return b, nil
}

func (r *bitReader) ReadBits(n uint8) (uint32, error) {
	if r.Remaining() < int(n) {
		return 0, errors.New("unexpected EOF reading bits")
	}
	var v uint32
	for range n {
		b, _ := r.ReadBit()
		v = (v << 1) | uint32(b)
	}
	return v, nil
}

// IsAllOnesPadding returns true when <= 7 bits remain and every remaining bit is 1.
func (r *bitReader) IsAllOnesPadding() bool {
	rem := r.Remaining()
	if rem == 0 {
		return true
	}
	if rem > 7 {
		return false
	}
	for i := r.bitPos; i < r.total; i++ {
		if ((r.buf[i>>3] >> uint(7-(i&7))) & 1) == 0 {
			return false
		}
	}
	return true
}

// Canonical static Huffman table with a reserved all-1s sentinel so no valid
// symbol code is composed solely of 1-bits.
type huffCode struct {
	code uint32
	len  uint8
}

type huffTable struct {
	codes  []huffCode
	maxLen uint8
	// Decode tree arrays: left[node] for bit 0, right[node] for bit 1.
	// Negative values encode leaf symbol -(sym+1); 0 means invalid/sentinel.
	left  []int32
	right []int32
}

type huffNode struct {
	sym    int
	weight int
	left   *huffNode
	right  *huffNode
}

type nodeHeap []*huffNode

func (h nodeHeap) Len() int { return len(h) }
func (h nodeHeap) Less(i, j int) bool {
	if h[i].weight != h[j].weight {
		return h[i].weight < h[j].weight
	}
	return h[i].sym < h[j].sym
}
func (h nodeHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *nodeHeap) Push(x any)   { *h = append(*h, x.(*huffNode)) }
func (h *nodeHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

// buildCanonicalHuffman makes the codes for symbols of the given weights. With a
// sentinel no code is all ones, which a table that can start a token needs, to be
// told from padding.
func buildCanonicalHuffman(weights []int, sentinel bool) *huffTable {
	// Add 1 extra virtual sentinel symbol with weight 1 so that the canonical
	// all-1s codeword is consumed by the sentinel and never assigned to a real symbol.
	nReal := len(weights)
	sentinelSym := nReal
	h := make(nodeHeap, 0, nReal+1)
	for sym, w := range weights {
		if w <= 0 {
			w = 1
		}
		h = append(h, &huffNode{sym: sym, weight: w})
	}
	if sentinel {
		h = append(h, &huffNode{sym: sentinelSym, weight: 1})
	}
	heap.Init(&h)

	for len(h) > 1 {
		a := heap.Pop(&h).(*huffNode)
		b := heap.Pop(&h).(*huffNode)
		heap.Push(&h, &huffNode{
			sym:    min(a.sym, b.sym),
			weight: a.weight + b.weight,
			left:   a,
			right:  b,
		})
	}

	lengths := make([]uint8, nReal+1)
	var walk func(n *huffNode, depth uint8)
	walk = func(n *huffNode, depth uint8) {
		if n.left == nil && n.right == nil {
			if depth == 0 {
				depth = 1
			}
			lengths[n.sym] = depth
			return
		}
		walk(n.left, depth+1)
		walk(n.right, depth+1)
	}
	walk(h[0], 0)

	// Assign canonical codes sorted by (length asc, sym asc), putting sentinel last
	// at the longest length so it absorbs the all-1s codeword.
	type pair struct {
		sym int
		len uint8
	}
	if !sentinel {
		lengths = lengths[:nReal]
	}
	pairs := make([]pair, len(lengths))
	var maxLen uint8
	for sym, l := range lengths {
		pairs[sym] = pair{sym: sym, len: l}
		if l > maxLen {
			maxLen = l
		}
	}
	// Ensure sentinel is at maxLen so it always occupies the all-1s prefix.
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].len != pairs[j].len {
			return pairs[i].len < pairs[j].len
		}
		if pairs[i].sym == sentinelSym {
			return false
		}
		if pairs[j].sym == sentinelSym {
			return true
		}
		return pairs[i].sym < pairs[j].sym
	})

	codes := make([]huffCode, nReal)
	t := &huffTable{
		codes:  codes,
		maxLen: maxLen,
		left:   []int32{0},
		right:  []int32{0},
	}

	var curCode uint32
	var prevLen uint8
	for _, p := range pairs {
		if prevLen > 0 {
			curCode = (curCode + 1) << (p.len - prevLen)
		}
		prevLen = p.len
		if p.sym == sentinelSym {
			continue
		}
		codes[p.sym] = huffCode{code: curCode, len: p.len}
		// Insert into decode tree.
		node := int32(0)
		for bitIdx := int(p.len) - 1; bitIdx >= 0; bitIdx-- {
			bit := (curCode >> uint(bitIdx)) & 1
			isLeaf := bitIdx == 0
			if bit == 0 {
				if isLeaf {
					t.left[node] = -int32(p.sym + 1)
				} else {
					if t.left[node] == 0 {
						next := int32(len(t.left))
						t.left = append(t.left, 0)
						t.right = append(t.right, 0)
						t.left[node] = next
					}
					node = t.left[node]
				}
			} else {
				if isLeaf {
					t.right[node] = -int32(p.sym + 1)
				} else {
					if t.right[node] == 0 {
						next := int32(len(t.left))
						t.left = append(t.left, 0)
						t.right = append(t.right, 0)
						t.right[node] = next
					}
					node = t.right[node]
				}
			}
		}
	}
	return t
}

func (t *huffTable) encode(w *bitWriter, sym int) {
	c := t.codes[sym]
	w.WriteBits(c.code, c.len)
}

func (t *huffTable) decode(r *bitReader) (int, error) {
	node := int32(0)
	for {
		b, err := r.ReadBit()
		if err != nil {
			return 0, err
		}
		var next int32
		if b == 0 {
			next = t.left[node]
		} else {
			next = t.right[node]
		}
		if next == 0 {
			return 0, errors.New("invalid huffman code (hit reserved padding)")
		}
		if next < 0 {
			return int(-next - 1), nil
		}
		node = next
	}
}

// WriteVarUint / ReadVarUint for compact metadata & raw UTF-8 framing.
func writeVarBits(w *bitWriter, v uint32) {
	for {
		b := byte(v & 0x7F)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		w.writeByte(b)
		if v == 0 {
			break
		}
	}
}

func readVarBits(r *bitReader) (uint32, error) {
	var out uint32
	var shift uint
	for range 5 {
		v, err := r.ReadBits(8)
		if err != nil {
			return 0, err
		}
		out |= (v & 0x7F) << shift
		if (v & 0x80) == 0 {
			return out, nil
		}
		shift += 7
	}
	return 0, errors.New("varint overflow")
}

// Helper for writing/reading exact UTF-8 fallback codepoints (21 bits).
func writeRawRune(w *bitWriter, ru rune) {
	w.WriteBits(uint32(ru)&0x1FFFFF, 21)
}

func readRawRune(r *bitReader) (rune, error) {
	v, err := r.ReadBits(21)
	if err != nil {
		return 0, err
	}
	ru := rune(v)
	if !utf8.ValidRune(ru) {
		return 0, fmt.Errorf("invalid rune U+%X", v)
	}
	return ru, nil
}

// BatchMessage represents a single chat message inside a coalesced micro-batch packet.
type BatchMessage struct {
	ID          string
	User        string
	Country     string
	Gender      string
	Age         string
	Lang        string
	Text        string
	AI          bool
	Verified    bool
	Wait        *int
	CreatedAtMs int64
}

// Header of a batch: "KC" and the wire version.
const (
	batchMagic0 = 'K'
	batchMagic1 = 'C'
	batchVer    = 2 // 2: folded Chinese and packed metadata
)

// EncodeBatch packs multiple short chat messages into a single compressed binary
// payload using:
//   - Same-sender flag omission (when consecutive messages share the same author)
//   - Delta timestamp coding (0s = 1 bit, 1..15s = 6 bits, otherwise varint)
//   - Single continuous 3-table Huffman + Hangul bit stream across the batch
//     so per-message byte-alignment padding waste (avg 3.5 bits/msg) is eliminated.
func (c *Codec) EncodeBatch(defaultCtx int, msgs []BatchMessage) []byte {
	var header []byte
	header = append(header, batchMagic0, batchMagic1, batchVer)
	header = binary.AppendUvarint(header, uint64(len(msgs)))
	if len(msgs) == 0 {
		return header
	}
	baseSec := msgs[0].CreatedAtMs / 1000
	header = binary.AppendVarint(header, baseSec)

	bw := &bitWriter{}
	bw.WriteBits(uint32(defaultCtx&7), 3)

	prevSec := baseSec
	for i, m := range msgs {
		sameSender := i > 0 && m.User == msgs[i-1].User && m.Country == msgs[i-1].Country &&
			m.Gender == msgs[i-1].Gender && m.Age == msgs[i-1].Age && m.Lang == msgs[i-1].Lang
		var flags uint32
		if sameSender {
			flags |= 1 << 0
		}
		if m.AI {
			flags |= 1 << 1
		}
		if m.Verified {
			flags |= 1 << 2
		}
		if m.Wait != nil {
			flags |= 1 << 3
		}
		bw.WriteBits(flags, 4)

		// Timestamp delta in seconds.
		curSec := m.CreatedAtMs / 1000
		delta := curSec - prevSec
		switch {
		case delta == 0:
			bw.WriteBits(0, 1) // 0
		case delta > 0 && delta <= 15:
			bw.WriteBits(0b10, 2)
			bw.WriteBits(uint32(delta), 4)
		default:
			bw.WriteBits(0b11, 2)
			// Zigzag encode signed delta.
			zz := uint32((delta << 1) ^ (delta >> 63))
			writeVarBits(bw, zz)
		}
		prevSec = curSec

		// Message ID (compact length + bytes).
		writeID(bw, m.ID)

		if !sameSender {
			writeVarBits(bw, uint32(utf8.RuneCountInString(m.User)))
			c.encodeMessage(bw, CtxLatin, m.User)
			writeCountry(bw, m.Country)
			genderCodes.write(bw, m.Gender)
			ageCodes.write(bw, m.Age)
			langCodes.write(bw, m.Lang)
		}
		if m.Wait != nil {
			writeVarBits(bw, uint32(*m.Wait))
		}

		// Compress text body and prefix with rune count so multiple messages
		// share one bit stream without per-message byte-alignment padding!
		runeCount := utf8.RuneCountInString(m.Text)
		writeVarBits(bw, uint32(runeCount))
		c.encodeMessage(bw, langCtx(m.Lang, defaultCtx), m.Text)
	}

	body := bw.FinishAllOnes()
	out := make([]byte, 0, len(header)+len(body))
	out = append(out, header...)
	out = append(out, body...)
	return out
}

// DecodeBatch restores all BatchMessages losslessly from an EncodeBatch payload.
func (c *Codec) DecodeBatch(data []byte) ([]BatchMessage, error) {
	if len(data) < 4 || data[0] != batchMagic0 || data[1] != batchMagic1 || data[2] != batchVer {
		return nil, errors.New("invalid KC1 batch header")
	}
	pos := 3
	count, n := binary.Uvarint(data[pos:])
	if n <= 0 {
		return nil, errors.New("invalid batch count")
	}
	pos += n
	if count == 0 {
		return nil, nil
	}
	baseSec, n := binary.Varint(data[pos:])
	if n <= 0 {
		return nil, errors.New("invalid base timestamp")
	}
	pos += n

	br := newBitReader(data[pos:])
	ctxBits, err := br.ReadBits(3)
	if err != nil {
		return nil, err
	}
	defaultCtx := int(ctxBits)

	out := make([]BatchMessage, 0, min(count, 256))
	prevSec := baseSec
	for i := uint64(0); i < count; i++ {
		flags, err := br.ReadBits(4)
		if err != nil {
			return nil, err
		}
		sameSender := (flags & (1 << 0)) != 0
		isAI := (flags & (1 << 1)) != 0
		isVerified := (flags & (1 << 2)) != 0
		hasWait := (flags & (1 << 3)) != 0

		b0, err := br.ReadBit()
		if err != nil {
			return nil, err
		}
		var delta int64
		if b0 == 1 {
			b1, err := br.ReadBit()
			if err != nil {
				return nil, err
			}
			if b1 == 0 {
				d, err := br.ReadBits(4)
				if err != nil {
					return nil, err
				}
				delta = int64(d)
			} else {
				zz, err := readVarBits(br)
				if err != nil {
					return nil, err
				}
				delta = int64(zz>>1) ^ -int64(zz&1)
			}
		}
		curSec := prevSec + delta
		prevSec = curSec

		id, err := readID(br)
		if err != nil {
			return nil, err
		}

		var user, country, gender, age, lang string
		if sameSender && len(out) > 0 {
			prev := out[len(out)-1]
			user, country, gender, age, lang = prev.User, prev.Country, prev.Gender, prev.Age, prev.Lang
		} else {
			userRunes, err := readVarBits(br)
			if err != nil {
				return nil, err
			}
			if user, err = c.decodeMessage(br, CtxLatin, int(userRunes)); err != nil {
				return nil, err
			}
			if country, err = readCountry(br); err != nil {
				return nil, err
			}
			if gender, err = genderCodes.read(br); err != nil {
				return nil, err
			}
			if age, err = ageCodes.read(br); err != nil {
				return nil, err
			}
			if lang, err = langCodes.read(br); err != nil {
				return nil, err
			}
		}

		var waitPtr *int
		if hasWait {
			wv, err := readVarBits(br)
			if err != nil {
				return nil, err
			}
			w := int(wv)
			waitPtr = &w
		}

		runeCount, err := readVarBits(br)
		if err != nil {
			return nil, err
		}
		txt, err := c.decodeMessage(br, langCtx(lang, defaultCtx), int(runeCount))
		if err != nil {
			return nil, err
		}

		out = append(out, BatchMessage{
			ID:          id,
			User:        user,
			Country:     country,
			Gender:      gender,
			Age:         age,
			Lang:        lang,
			Text:        txt,
			AI:          isAI,
			Verified:    isVerified,
			Wait:        waitPtr,
			CreatedAtMs: curSec * 1000,
		})
	}
	return out, nil
}

func writeShortString(w *bitWriter, s string) {
	writeVarBits(w, uint32(len(s)))
	for i := 0; i < len(s); i++ {
		w.writeByte(s[i])
	}
}

func readShortString(r *bitReader) (string, error) {
	n, err := readVarBits(r)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", nil
	}
	if int64(n)*8 > int64(r.Remaining()) {
		return "", errors.New("string is longer than the data")
	}
	buf := make([]byte, n)
	for i := range buf {
		v, err := r.ReadBits(8)
		if err != nil {
			return "", err
		}
		buf[i] = byte(v)
	}
	return string(buf), nil
}
