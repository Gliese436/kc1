package kc1

import (
	"errors"
	"strings"
)

// Compact zero-table script window modes for first-class non-Latin/non-Hangul scripts:
// Japanese Kana, Russian Cyrillic, Hindi Devanagari, and Thai.
const (
	scriptKana       = 0 // Hiragana U+3040..U+309F (0..95), Katakana U+30A0..U+30FF (96..191), 8 bits/char, 0xFF=end
	scriptCyrillic   = 1 // Cyrillic U+0410..U+044F (0..63), ё=64, Ё=65, space=66, .=67, ,=68, ?=69, !=70, 7 bits/char, 127=end
	scriptDevanagari = 2 // Devanagari U+0900..U+097F (0..125), space=126, 7 bits/char, 127=end
	scriptThai       = 3 // Thai U+0E01..U+0E7E (1..126), space=0, 7 bits/char, 127=end
)

func detectCompactScript(r rune) int {
	switch {
	case (r >= 0x3040 && r <= 0x30FF):
		return scriptKana
	case (r >= 0x0410 && r <= 0x044F) || r == 'ё' || r == 'Ё':
		return scriptCyrillic
	case r >= 0x0900 && r <= 0x097D:
		return scriptDevanagari
	case r >= 0x0E01 && r <= 0x0E7E:
		return scriptThai
	default:
		return -1
	}
}

func encodeScriptRune(scriptID int, r rune) (uint32, uint8, bool) {
	switch scriptID {
	case scriptKana:
		switch {
		case r >= 0x3040 && r <= 0x309F:
			return uint32(r - 0x3040), 8, true
		case r >= 0x30A0 && r <= 0x30FF:
			return uint32(96 + (r - 0x30A0)), 8, true
		case r == ' ':
			return 192, 8, true
		case r == '。':
			return 193, 8, true
		case r == '、':
			return 194, 8, true
		case r == '？':
			return 195, 8, true
		case r == '！':
			return 196, 8, true
		case r == 'ー':
			return 197, 8, true
		}
	case scriptCyrillic:
		switch {
		case r >= 0x0410 && r <= 0x044F:
			return uint32(r - 0x0410), 7, true
		case r == 'ё':
			return 64, 7, true
		case r == 'Ё':
			return 65, 7, true
		case r == ' ':
			return 66, 7, true
		case r == '.':
			return 67, 7, true
		case r == ',':
			return 68, 7, true
		case r == '?':
			return 69, 7, true
		case r == '!':
			return 70, 7, true
		case r == '-':
			return 71, 7, true
		case r >= '0' && r <= '9':
			return uint32(72 + (r - '0')), 7, true
		}
	case scriptDevanagari:
		switch {
		case r >= 0x0900 && r <= 0x097D:
			return uint32(r - 0x0900), 7, true
		case r == ' ':
			return 126, 7, true
		}
	case scriptThai:
		switch {
		case r >= 0x0E01 && r <= 0x0E7E:
			return uint32(r - 0x0E00), 7, true
		case r == ' ':
			return 0, 7, true
		}
	}
	return 0, 0, false
}

func scriptTerminator(scriptID int) (uint32, uint8) {
	if scriptID == scriptKana {
		return 0xFF, 8
	}
	return 0x7F, 7
}

func decodeScriptRun(r *bitReader) (string, error) {
	id, err := r.ReadBits(2)
	if err != nil {
		return "", err
	}
	scriptID := int(id)
	term, width := scriptTerminator(scriptID)

	var b strings.Builder
	for {
		v, err := r.ReadBits(width)
		if err != nil {
			return "", err
		}
		if v == term {
			return b.String(), nil
		}
		switch scriptID {
		case scriptKana:
			switch {
			case v < 96:
				b.WriteRune(rune(0x3040 + v))
			case v < 192:
				b.WriteRune(rune(0x30A0 + (v - 96)))
			case v == 192:
				b.WriteByte(' ')
			case v == 193:
				b.WriteRune('。')
			case v == 194:
				b.WriteRune('、')
			case v == 195:
				b.WriteRune('？')
			case v == 196:
				b.WriteRune('！')
			case v == 197:
				b.WriteRune('ー')
			default:
				return "", errors.New("invalid kana code")
			}
		case scriptCyrillic:
			switch {
			case v < 64:
				b.WriteRune(rune(0x0410 + v))
			case v == 64:
				b.WriteRune('ё')
			case v == 65:
				b.WriteRune('Ё')
			case v == 66:
				b.WriteByte(' ')
			case v == 67:
				b.WriteByte('.')
			case v == 68:
				b.WriteByte(',')
			case v == 69:
				b.WriteByte('?')
			case v == 70:
				b.WriteByte('!')
			case v == 71:
				b.WriteByte('-')
			case v >= 72 && v <= 81:
				b.WriteByte(byte('0' + (v - 72)))
			default:
				return "", errors.New("invalid cyrillic code")
			}
		case scriptDevanagari:
			if v == 126 {
				b.WriteByte(' ')
			} else if v <= 0x7D {
				b.WriteRune(rune(0x0900 + v))
			} else {
				return "", errors.New("invalid devanagari code")
			}
		case scriptThai:
			if v == 0 {
				b.WriteByte(' ')
			} else if v >= 1 && v <= 0x7E {
				b.WriteRune(rune(0x0E00 + v))
			} else {
				return "", errors.New("invalid thai code")
			}
		}
	}
}
