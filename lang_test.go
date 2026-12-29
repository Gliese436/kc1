package kc1

import (
	"bytes"
	"testing"
)

func TestISO(t *testing.T) {
	for tag, want := range map[string]string{
		"ko-KR": "ko", "ko_KR.UTF-8": "ko", "KO": "ko", "en-Latn-US": "en", "fr-CA": "fr", "ms-Arab-BN": "ms",
		"fil": "tl", "fil-PH": "tl", "tl": "tl", "in-ID": "id", "id": "id", "zsm": "ms",
		"zh": "zh", "zh-CN": "zh", "zh-SG": "zh", "zh-Hans": "zh", "zh-Hans-HK": "zh", "cmn-Hans-CN": "zh",
		"zh-TW": "zh-TW", "zh-tw": "zh-TW", "zh-Hant": "zh-TW", "zh_Hant_HK": "zh-TW", "zh-HK": "zh-TW", "zh-MO": "zh-TW",
		"pt-BR": "pt", "de-AT": "de", "es-MX": "es", "ar-SA": "ar", "nl-BE": "nl", "pl-PL": "pl", "tr-TR": "tr", "it-CH": "it",
		"sv-SE": "sv", "el-GR": "el", "he-IL": "he", "uk-UA": "uk", "fa-IR": "fa", "hu-HU": "hu", "fi-FI": "fi", "cs-CZ": "cs", "ro-RO": "ro",
		// Without a model, or no language at all.
		"": "", "da-DK": "da-DK", "nb": "nb", "-": "-", "xx-ko": "xx-ko",
	} {
		if got := ISO(tag); got != want {
			t.Errorf("ISO(%q) = %q, want %q", tag, got, want)
		}
	}
	for ctx, l := range languages {
		if l.code != "" && CtxFor(ISO(l.code)) != ctx {
			t.Errorf("ISO changes its own code %q", l.code)
		}
	}
	for from, to := range UnicodeToISO {
		if CtxFor(to) == CtxLatin {
			t.Errorf("%q maps to %q, which has no model", from, to)
		}
	}
}

func TestFacade(t *testing.T) {
	f := NewFacade(Phrases{})
	for _, tc := range []struct{ unicode, iso, text string }{
		{"fil-PH", "tl", "Gaano katagal ang pila ngayon?"},
		{"zh-Hant-HK", "zh-TW", "現在排隊要等二十分鐘。"},
		{"ko-KR", "ko", "지금 대기 20분이에요."},
	} {
		enc := f.EncodeText(tc.unicode, tc.text)
		if want := f.codec.EncodeText(CtxFor(tc.iso), tc.text); !bytes.Equal(enc, want) {
			t.Errorf("%s: not encoded as %s", tc.unicode, tc.iso)
		}
		if got, err := f.DecodeText(tc.iso, enc); err != nil || got != tc.text {
			t.Errorf("%s: got %q, %v", tc.unicode, got, err)
		}

		msgs := []BatchMessage{{User: "a", Lang: tc.unicode, Text: tc.text}}
		packed := f.EncodeBatch("ko-KR", msgs)
		if msgs[0].Lang != tc.unicode {
			t.Error("the caller's messages were changed")
		}
		msgs[0].Lang = tc.iso
		if !bytes.Equal(packed, f.codec.EncodeBatch(CtxKo, msgs)) {
			t.Errorf("%s: the batch is not the one of %s", tc.unicode, tc.iso)
		}
		if got, err := f.DecodeBatch(packed); err != nil || got[0].Lang != tc.iso || got[0].Text != tc.text {
			t.Errorf("%s: got %+v, %v", tc.unicode, got, err)
		}
	}
}
