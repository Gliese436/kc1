package kc1

import (
	"encoding/hex"
	"errors"
	"slices"
)

// enumCodec writes one of a few known strings in a fixed number of bits, and any
// other string after an all-ones code. The order of values is wire format.
type enumCodec struct {
	bits   uint8
	values []string
}

var (
	genderCodes = enumCodec{3, []string{"", "F", "M", "X"}}
	ageCodes    = enumCodec{3, []string{"", "10", "20", "30", "40", "50"}}
	langCodes   = enumCodec{4, []string{"", "zh", "zh-TW", "tl", "id", "ms", "en", "ja", "ru", "fr", "hi", "vi", "th", "ko"}}
)

func (c enumCodec) write(w *bitWriter, s string) {
	if i := slices.Index(c.values, s); i >= 0 {
		w.WriteBits(uint32(i), c.bits)
		return
	}
	w.WriteBits(1<<c.bits-1, c.bits)
	writeShortString(w, s)
}

func (c enumCodec) read(r *bitReader) (string, error) {
	v, err := r.ReadBits(c.bits)
	if err != nil {
		return "", err
	}
	if v == 1<<c.bits-1 {
		return readShortString(r)
	}
	if int(v) >= len(c.values) {
		return "", errors.New("unknown metadata code")
	}
	return c.values[v], nil
}

// langCtx is the table a message in lang starts in, which spares it a switch.
func langCtx(lang string, fallback int) int {
	switch lang {
	case "":
		return fallback
	case "ko":
		return CtxKo
	case "zh", "zh-TW":
		return CtxHanja
	case "en":
		return CtxEnglish
	case "ja":
		return CtxJapanese
	default:
		return CtxLatin
	}
}

// parseUUID accepts only the form String gives back: lowercase, with hyphens.
func parseUUID(s string) (id [16]byte, ok bool) {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return id, false
	}
	for i := range len(s) {
		if s[i] >= 'A' && s[i] <= 'F' {
			return id, false
		}
	}
	digits := s[:8] + s[9:13] + s[14:18] + s[19:23] + s[24:]
	_, err := hex.Decode(id[:], []byte(digits))
	return id, err == nil
}

// writeID sends a UUID as its 16 bytes instead of 36 characters.
func writeID(w *bitWriter, s string) {
	id, ok := parseUUID(s)
	if !ok {
		w.WriteBits(0, 1)
		writeShortString(w, s)
		return
	}
	w.WriteBits(1, 1)
	for _, b := range id {
		w.writeByte(b)
	}
}

func readID(r *bitReader) (string, error) {
	packed, err := r.ReadBit()
	if err != nil {
		return "", err
	}
	if packed == 0 {
		return readShortString(r)
	}
	var id [16]byte
	for i := range id {
		v, err := r.ReadBits(8)
		if err != nil {
			return "", err
		}
		id[i] = byte(v)
	}
	h := hex.EncodeToString(id[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], nil
}

// writeCountry sends an ISO 3166 alpha-2 code as two 5-bit letters.
func writeCountry(w *bitWriter, s string) {
	isLetter := func(b byte) bool { return b >= 'A' && b <= 'Z' }
	switch {
	case s == "":
		w.WriteBits(0b00, 2)
	case len(s) == 2 && isLetter(s[0]) && isLetter(s[1]):
		w.WriteBits(0b01, 2)
		w.WriteBits(uint32(s[0]-'A'), 5)
		w.WriteBits(uint32(s[1]-'A'), 5)
	default:
		w.WriteBits(0b10, 2)
		writeShortString(w, s)
	}
}

func readCountry(r *bitReader) (string, error) {
	kind, err := r.ReadBits(2)
	if err != nil {
		return "", err
	}
	switch kind {
	case 0b00:
		return "", nil
	case 0b01:
		v, err := r.ReadBits(10)
		if err != nil {
			return "", err
		}
		if v>>5 > 25 || v&31 > 25 {
			return "", errors.New("invalid country code")
		}
		return string([]byte{'A' + byte(v>>5), 'A' + byte(v&31)}), nil
	case 0b10:
		return readShortString(r)
	}
	return "", errors.New("unknown country form")
}
