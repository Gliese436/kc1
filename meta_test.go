package kc1

import (
	"reflect"
	"testing"
)

func TestBatchMetadataRoundTrip(t *testing.T) {
	const uuid = "3f2b8c1e-9d47-4a6b-8e21-0c5d7f9a1b34"
	msgs := []BatchMessage{
		{ID: uuid, User: "김민수", Country: "KR", Gender: "M", Age: "20", Lang: "ko", Text: "안녕하세요"},
		{ID: uuid, User: "김민수", Country: "KR", Gender: "M", Age: "20", Lang: "zh", Text: "头发发现"}, // same sender, other language
		{ID: "3F2B8C1E-9D47-4A6B-8E21-0C5D7F9A1B34", User: "小明", Country: "kr", Gender: "other", Age: "60", Lang: "pt-BR", Text: "olá"},
		{ID: "", Text: "x"},
	}
	got, err := codec.DecodeBatch(codec.EncodeBatch(CtxKo, msgs))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, msgs) {
		t.Fatalf("got  %+v\nwant %+v", got, msgs)
	}
	one := msgs[:1]
	t.Logf("one Korean message with a UUID: %d bytes", len(codec.EncodeBatch(CtxKo, one)))
}
