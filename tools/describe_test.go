package tools

import "testing"

func TestReUUIDBare(t *testing.T) {
	l := "link := '/#/app/x/form/fc9b306a-9181-4810-8656-e42edb8141be/';"
	if m := reUUID.FindAllString(l, -1); len(m) != 1 || m[0] != "fc9b306a-9181-4810-8656-e42edb8141be" {
		t.Fatalf("got %v", m)
	}
}
