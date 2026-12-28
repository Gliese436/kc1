package kc1

import "strings"

// LangMap maps language identifiers of one standard to those of another.
type LangMap map[string]string

// UnicodeToISO maps the identifiers that Unicode (CLDR, and so browsers, ICU and
// phones) has for the languages of this package to the ISO codes that it uses
// itself, where they differ. Keys are lowercase, with hyphens. Do not change it.
var UnicodeToISO = LangMap{
	// The script decides for Chinese, and the region if there is no script.
	"zh-hans": "zh",
	"zh-hant": "zh-TW",
	"zh-tw":   "zh-TW",
	"zh-hk":   "zh-TW",
	"zh-mo":   "zh-TW",
	"cmn":     "zh",
	// ISO 639-1 has only Tagalog, which Filipino is a standard of.
	"fil": "tl",
	"tgl": "tl",
	// Withdrawn, but Java and old Androids still send it.
	"in":  "id",
	"zsm": "ms",
}

// ISO returns the code that this package uses for a language identifier, such
// as "tl" for "fil-PH", "zh-TW" for "zh_Hant_HK" and "ko" for "ko-KR". One of a
// language without a model is returned as it is.
func ISO(tag string) string {
	id := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
	id, _, _ = strings.Cut(id, ".") // ko_KR.UTF-8
	for id != "" {
		if code, ok := UnicodeToISO[id]; ok {
			return code
		}
		if CtxFor(id) != CtxLatin {
			return id
		}
		id = id[:max(strings.LastIndexByte(id, '-'), 0)]
	}
	return tag
}

// Facade is a [Codec] for callers that have language identifiers, of Unicode or
// of ISO. Everything inside, and on the wire, has the ISO codes.
type Facade struct{ codec *Codec }

// NewFacade builds a codec, as [New] does, and its facade.
func NewFacade(p Phrases) *Facade { return &Facade{New(p)} }

// Warm loads the models of all languages, so that no message has to wait for one.
func (f *Facade) Warm() { f.codec.Warm() }

// EncodeText encodes a text that is expected to be in lang.
func (f *Facade) EncodeText(lang, text string) []byte {
	return f.codec.EncodeText(CtxFor(ISO(lang)), text)
}

// DecodeText decodes the output of EncodeText for the same language.
func (f *Facade) DecodeText(lang string, data []byte) (string, error) {
	return f.codec.DecodeText(CtxFor(ISO(lang)), data)
}

// EncodeBatch packs messages into one payload. Those without a language are
// expected to be in defaultLang. The messages are not changed, and are decoded
// with ISO codes.
func (f *Facade) EncodeBatch(defaultLang string, msgs []BatchMessage) []byte {
	iso := make([]BatchMessage, len(msgs))
	for i, m := range msgs {
		m.Lang = ISO(m.Lang)
		iso[i] = m
	}
	return f.codec.EncodeBatch(CtxFor(ISO(defaultLang)), iso)
}

// DecodeBatch restores the messages of a payload.
func (f *Facade) DecodeBatch(data []byte) ([]BatchMessage, error) { return f.codec.DecodeBatch(data) }
