package kc1

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"sort"
	"strings"
	"unicode/utf8"
)

// bitWriter packs variable-length codes MSB-first using a 64-bit accumulator
// and terminates with all-1s padding so no explicit EOF symbol is needed.
type bitWriter struct {
	buf   []byte
	acc   uint64
	nbits uint8
}

func (w *bitWriter) reset() {
	w.buf = w.buf[:0]
	w.acc = 0
	w.nbits = 0
}

func (w *bitWriter) WriteBits(code uint32, length uint8) {
	if length == 0 {
		return
	}
	w.acc = (w.acc << length) | uint64(code)
	w.nbits += length
	for w.nbits >= 8 {
		w.nbits -= 8
		w.buf = append(w.buf, byte(w.acc>>w.nbits))
	}
}

func (w *bitWriter) writeByte(b byte) {
	w.acc = (w.acc << 8) | uint64(b)
	w.buf = append(w.buf, byte(w.acc>>w.nbits))
}

// FinishAllOnes pads the remaining 0..7 bits with 1s and returns the byte slice.
func (w *bitWriter) FinishAllOnes() []byte {
	if w.nbits > 0 {
		rem := 8 - w.nbits
		b := byte((w.acc<<rem)&0xFF) | byte((1<<rem)-1)
		w.buf = append(w.buf, b)
		w.acc = 0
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
	if n == 0 {
		return 0, nil
	}
	if r.total-r.bitPos < int(n) {
		return 0, errors.New("unexpected EOF reading bits")
	}
	var v uint32
	rem := int(n)
	for rem > 0 {
		byteIdx := r.bitPos >> 3
		bitOff := r.bitPos & 7
		avail := 8 - bitOff
		if avail > rem {
			avail = rem
		}
		shift := uint(8 - bitOff - avail)
		mask := byte((1 << uint(avail)) - 1)
		v = (v << uint(avail)) | uint32((r.buf[byteIdx]>>shift)&mask)
		r.bitPos += avail
		rem -= avail
	}
	return v, nil
}

// peek9 returns the next 9 bits (MSB-aligned, zero-padded past EOF) and how many
// valid bits were available (0..9), without advancing bitPos.
func (r *bitReader) peek9() (uint32, int) {
	rem := r.total - r.bitPos
	if rem <= 0 {
		return 0, 0
	}
	byteIdx := r.bitPos >> 3
	bitOff := uint(r.bitPos & 7)
	var v uint32
	if byteIdx+2 < len(r.buf) {
		v = uint32(r.buf[byteIdx])<<16 | uint32(r.buf[byteIdx+1])<<8 | uint32(r.buf[byteIdx+2])
	} else {
		for k := 0; k < 3 && byteIdx+k < len(r.buf); k++ {
			v |= uint32(r.buf[byteIdx+k]) << uint(16-8*k)
		}
	}
	if rem > 9 {
		rem = 9
	}
	return (v >> (15 - bitOff)) & 0x1FF, rem
}

// IsAllOnesPadding returns true when <= 7 bits remain and every remaining bit is 1.
func (r *bitReader) IsAllOnesPadding() bool {
	rem := r.total - r.bitPos
	if rem == 0 {
		return true
	}
	if rem > 7 {
		return false
	}
	mask := byte((1 << uint(rem)) - 1)
	return (r.buf[len(r.buf)-1] & mask) == mask
}

// Canonical static Huffman table with a reserved all-1s sentinel so no valid
// symbol code is composed solely of 1-bits, accelerated with a 9-bit LUT.
const (
	huffLUTBits = 9
	huffLUTSize = 1 << huffLUTBits
)

type huffCode struct {
	code uint32
	len  uint8
}

type huffTable struct {
	codes  []huffCode
	maxLen uint8
	// Fast 9-bit decode LUT: (sym << 8) | len, or 0 for codes > 9 bits / sentinel.
	lut [huffLUTSize]uint32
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

func huffLess(a, b *huffNode) bool {
	if a.weight != b.weight {
		return a.weight < b.weight
	}
	return a.sym < b.sym
}

func huffSiftDown(h []*huffNode, i, n int) {
	v := h[i]
	for {
		c := 2*i + 1
		if c >= n {
			break
		}
		if c+1 < n && huffLess(h[c+1], h[c]) {
			c++
		}
		if !huffLess(h[c], v) {
			break
		}
		h[i] = h[c]
		i = c
	}
	h[i] = v
}

// buildCanonicalHuffman makes the codes for symbols of the given weights. With a
// sentinel no code is all ones, which a table that can start a token needs, to be
// told from padding.
func buildCanonicalHuffman(weights []int, sentinel bool) *huffTable {
	// Add 1 extra virtual sentinel symbol with weight 1 so that the canonical
	// all-1s codeword is consumed by the sentinel and never assigned to a real symbol.
	nReal := len(weights)
	sentinelSym := nReal
	totalNodes := nReal
	if sentinel {
		totalNodes++
	}
	nodes := make([]huffNode, 2*totalNodes)
	h := make([]*huffNode, totalNodes)
	for sym, w := range weights {
		if w <= 0 {
			w = 1
		}
		nodes[sym] = huffNode{sym: sym, weight: w}
		h[sym] = &nodes[sym]
	}
	if sentinel {
		nodes[sentinelSym] = huffNode{sym: sentinelSym, weight: 1}
		h[sentinelSym] = &nodes[sentinelSym]
	}
	for i := totalNodes/2 - 1; i >= 0; i-- {
		huffSiftDown(h, i, totalNodes)
	}

	nextNode := totalNodes
	n := totalNodes
	for n > 1 {
		a := h[0]
		n--
		h[0] = h[n]
		huffSiftDown(h, 0, n)

		b := h[0]
		nd := &nodes[nextNode]
		nextNode++
		*nd = huffNode{
			sym:    min(a.sym, b.sym),
			weight: a.weight + b.weight,
			left:   a,
			right:  b,
		}
		h[0] = nd
		huffSiftDown(h, 0, n)
	}

	lengths := make([]uint8, totalNodes)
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
	pairs := make([]pair, totalNodes)
	var maxLen uint8
	for sym, l := range lengths {
		pairs[sym] = pair{sym: sym, len: l}
		if l > maxLen {
			maxLen = l
		}
	}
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
		left:   append(make([]int32, 0, totalNodes), 0),
		right:  append(make([]int32, 0, totalNodes), 0),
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
		// Populate 9-bit fast decode LUT.
		if p.len <= huffLUTBits {
			shift := huffLUTBits - p.len
			entry := (uint32(p.sym) << 8) | uint32(p.len)
			base := curCode << shift
			fill := uint32(1) << shift
			for k := uint32(0); k < fill; k++ {
				t.lut[base+k] = entry
			}
		}
		// Insert into decode tree for >9-bit codes and EOF edge cases.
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
	idx, avail := r.peek9()
	if avail == 0 {
		return 0, errors.New("unexpected EOF in bit stream")
	}
	if entry := t.lut[idx]; entry != 0 {
		n := int(entry & 0xFF)
		if n <= avail {
			r.bitPos += n
			return int(entry >> 8), nil
		}
	}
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

type batchSender struct {
	user, country, gender, age, lang string
}

func senderIdxBits(n int) uint8 {
	if n <= 1 {
		return 0
	}
	return uint8(bits.Len(uint(n - 1)))
}

// Header of a batch: "KC" and the wire version.
const (
	batchMagic0 = 'K'
	batchMagic1 = 'C'
	batchVer    = 11 // 10: kc1model3 Korean phonology, 11: cross-message batch back-references
)

const (
	batchHistMax   = 1024
	batchRefMinLen = 3
)

// encodeBatchText writes a framed message inside EncodeBatch, optionally using
// rune-level back-references into hist (previous messages' text in the same batch)
// whenever that produces strictly fewer bits than standalone encoding.
func (c *Codec) encodeBatchText(bw *bitWriter, ctx int, text string, hist []rune, pairPos map[uint64]int) {
	if len(hist) < batchRefMinLen {
		c.encodeMessage(bw, ctx, text, true)
		return
	}
	inRunes := []rune(text)
	type chunk struct {
		isRef  bool
		lit    string
		off    int
		length int
	}
	var chunks []chunk
	hasAnyRef := false
	litStart := 0
	for i := 0; i < len(inRunes); {
		bestOff, bestLen := -1, 0
		if i+batchRefMinLen <= len(inRunes) {
			key := (uint64(inRunes[i]) << 21) | uint64(inRunes[i+1])
			if pos, ok := pairPos[key]; ok {
				if pos >= 0 && pos+batchRefMinLen <= len(hist) && hist[pos] == inRunes[i] && hist[pos+1] == inRunes[i+1] {
					l := 2
					for pos+l < len(hist) && i+l < len(inRunes) && hist[pos+l] == inRunes[i+l] {
						l++
					}
					if l >= batchRefMinLen {
						bestOff, bestLen = pos, l
					}
				}
			}
		}
		if bestLen >= batchRefMinLen {
			if i > litStart {
				chunks = append(chunks, chunk{lit: string(inRunes[litStart:i])})
			}
			chunks = append(chunks, chunk{isRef: true, off: bestOff, length: bestLen})
			hasAnyRef = true
			i += bestLen
			litStart = i
		} else {
			i++
		}
	}
	if !hasAnyRef {
		bw.WriteBits(0, 1)
		c.encodeMessage(bw, ctx, text, true)
		return
	}
	if litStart < len(inRunes) {
		chunks = append(chunks, chunk{lit: string(inRunes[litStart:])})
	}

	plainBW := bwPool.Get().(*bitWriter)
	plainBW.reset()
	c.encodeMessage(plainBW, ctx, text, true)

	refBW := bwPool.Get().(*bitWriter)
	refBW.reset()
	offBits := senderIdxBits(len(hist))
	for _, ch := range chunks {
		if ch.isRef {
			refBW.WriteBits(2, 2)
			if offBits > 0 {
				refBW.WriteBits(uint32(ch.off), offBits)
			}
			if ch.length < batchRefMinLen+15 {
				refBW.WriteBits(uint32(ch.length-batchRefMinLen), 4)
			} else {
				refBW.WriteBits(15, 4)
				writeVarBits(refBW, uint32(ch.length-(batchRefMinLen+15)))
			}
		} else {
			refBW.WriteBits(1, 2)
			c.encodeMessage(refBW, ctx, ch.lit, true)
		}
	}
	refBW.WriteBits(0, 2)

	if refBW.BitLen() < plainBW.BitLen() {
		bw.WriteBits(1, 1)
		bw.append(refBW)
	} else {
		bw.WriteBits(0, 1)
		bw.append(plainBW)
	}
	bwPool.Put(plainBW)
	bwPool.Put(refBW)
}

func (c *Codec) decodeBatchText(br *bitReader, ctx int, hist []rune) (string, error) {
	if len(hist) < batchRefMinLen {
		return c.decodeMessage(br, ctx, true)
	}
	hasRef, err := br.ReadBit()
	if err != nil {
		return "", err
	}
	if hasRef == 0 {
		return c.decodeMessage(br, ctx, true)
	}
	offBits := senderIdxBits(len(hist))
	var out strings.Builder
	for {
		tag, err := br.ReadBits(2)
		if err != nil {
			return "", err
		}
		switch tag {
		case 0:
			return out.String(), nil
		case 1:
			lit, err := c.decodeMessage(br, ctx, true)
			if err != nil {
				return "", err
			}
			out.WriteString(lit)
		case 2:
			var off uint32
			if offBits > 0 {
				off, err = br.ReadBits(offBits)
				if err != nil {
					return "", err
				}
			}
			lc, err := br.ReadBits(4)
			if err != nil {
				return "", err
			}
			length := int(lc) + batchRefMinLen
			if lc == 15 {
				extra, err := readVarBits(br)
				if err != nil {
					return "", err
				}
				length = batchRefMinLen + 15 + int(extra)
			}
			if int(off)+length > len(hist) {
				return "", errors.New("invalid batch backref")
			}
			for k := int(off); k < int(off)+length; k++ {
				out.WriteRune(hist[k])
			}
		default:
			return "", errors.New("invalid batch text chunk tag")
		}
	}
}

func appendBatchHist(hist []rune, text string, pairPos map[uint64]int) []rune {
	if len(text) == 0 {
		return hist
	}
	start := len(hist)
	for _, r := range text {
		hist = append(hist, r)
	}
	if len(hist) > batchHistMax {
		drop := len(hist) - batchHistMax
		copy(hist, hist[drop:])
		hist = hist[:batchHistMax]
		if pairPos != nil {
			clear(pairPos)
			for i := 0; i+1 < len(hist); i++ {
				pairPos[(uint64(hist[i])<<21)|uint64(hist[i+1])] = i
			}
		}
		return hist
	}
	if pairPos != nil {
		from := max(0, start-1)
		for i := from; i+1 < len(hist); i++ {
			pairPos[(uint64(hist[i])<<21)|uint64(hist[i+1])] = i
		}
	}
	return hist
}

// EncodeBatch packs multiple short chat messages into a single compressed binary
// payload using:
//   - Same-sender flag omission and batch-local sender table (up to 16 senders)
//   - Delta timestamp coding (0s = 1 bit, 1..15s = 6 bits, otherwise varint)
//   - Single continuous bit stream across the batch so per-message byte-alignment
//     padding waste (avg 3.5 bits/msg) is eliminated.
func (c *Codec) EncodeBatch(defaultCtx int, msgs []BatchMessage) []byte {
	var header []byte
	header = append(header, batchMagic0, batchMagic1, batchVer)
	header = binary.AppendUvarint(header, uint64(len(msgs)))
	if len(msgs) == 0 {
		return header
	}
	baseSec := msgs[0].CreatedAtMs / 1000
	header = binary.AppendVarint(header, baseSec)

	bw := &bitWriter{buf: make([]byte, 0, len(msgs)*24)}
	bw.WriteBits(uint32(defaultCtx&31), 5)

	var senders [16]batchSender
	numSenders := 0
	var hist []rune
	pairPos := make(map[uint64]int, 128)
	prevSec := baseSec
	for i, m := range msgs {
		curSender := batchSender{m.User, m.Country, m.Gender, m.Age, m.Lang}
		sameSender := i > 0 && curSender == batchSender{msgs[i-1].User, msgs[i-1].Country, msgs[i-1].Gender, msgs[i-1].Age, msgs[i-1].Lang}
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
			foundIdx := -1
			if numSenders > 1 {
				for si := 0; si < numSenders; si++ {
					if senders[si] == curSender {
						foundIdx = si
						break
					}
				}
				if foundIdx >= 0 {
					bw.WriteBits(1, 1)
					bw.WriteBits(uint32(foundIdx), senderIdxBits(numSenders))
				} else {
					bw.WriteBits(0, 1)
				}
			}
			if foundIdx < 0 {
				c.encodeMessage(bw, CtxLatin, m.User, true)
				writeCountry(bw, m.Country)
				genderCodes.write(bw, m.Gender)
				ageCodes.write(bw, m.Age)
				langCodes.write(bw, m.Lang)
				if numSenders < len(senders) {
					senders[numSenders] = curSender
					numSenders++
				}
			}
		}
		if m.Wait != nil {
			writeVarBits(bw, uint32(*m.Wait))
		}

		// All messages share one bit stream, without padding between them.
		c.encodeBatchText(bw, langCtx(m.Lang, defaultCtx), m.Text, hist, pairPos)
		hist = appendBatchHist(hist, m.Text, pairPos)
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
	ctxBits, err := br.ReadBits(5)
	if err != nil {
		return nil, err
	}
	defaultCtx := int(ctxBits)

	out := make([]BatchMessage, 0, min(count, 256))
	var senders [16]batchSender
	numSenders := 0
	var hist []rune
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

		var s batchSender
		if sameSender && len(out) > 0 {
			prev := out[len(out)-1]
			s = batchSender{prev.User, prev.Country, prev.Gender, prev.Age, prev.Lang}
		} else {
			fromTable := false
			if numSenders > 1 {
				ft, err := br.ReadBit()
				if err != nil {
					return nil, err
				}
				if ft == 1 {
					idx, err := br.ReadBits(senderIdxBits(numSenders))
					if err != nil {
						return nil, err
					}
					if int(idx) >= numSenders {
						return nil, errors.New("invalid sender table index")
					}
					s = senders[idx]
					fromTable = true
				}
			}
			if !fromTable {
				if s.user, err = c.decodeMessage(br, CtxLatin, true); err != nil {
					return nil, err
				}
				if s.country, err = readCountry(br); err != nil {
					return nil, err
				}
				if s.gender, err = genderCodes.read(br); err != nil {
					return nil, err
				}
				if s.age, err = ageCodes.read(br); err != nil {
					return nil, err
				}
				if s.lang, err = langCodes.read(br); err != nil {
					return nil, err
				}
				if numSenders < len(senders) {
					senders[numSenders] = s
					numSenders++
				}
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

		txt, err := c.decodeBatchText(br, langCtx(s.lang, defaultCtx), hist)
		if err != nil {
			return nil, err
		}
		hist = appendBatchHist(hist, txt, nil)

		out = append(out, BatchMessage{
			ID:          id,
			User:        s.user,
			Country:     s.country,
			Gender:      s.gender,
			Age:         s.age,
			Lang:        s.lang,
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
