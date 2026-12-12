package tools

import "testing"

func TestFmtRows(t *testing.T) {
	for n, want := range map[int64]string{-1: "?", 0: "~0", 840: "~840", 3400: "~3.4k", 12345: "~12k", 3400000: "~3.4M"} {
		if got := fmtRows(n); got != want {
			t.Errorf("fmtRows(%d) = %q, want %q", n, got, want)
		}
	}
}
