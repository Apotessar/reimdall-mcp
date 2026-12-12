package wache

import (
	"testing"
	"unicode/utf8"
)

func TestClipRunes(t *testing.T) {
	s := "Prüfung " // 8 characters, 9 bytes
	long := ""
	for range 100 {
		long += s
	}
	got := clipRunes(long, 600)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 602 {
		t.Errorf("clipRunes: valid=%t runes=%d", utf8.ValidString(got), utf8.RuneCountInString(got))
	}
	if clipRunes("kurz", 600) != "kurz" {
		t.Error("short text must stay unchanged")
	}
}
