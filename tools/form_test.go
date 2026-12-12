package tools

import "testing"

func TestPerRole(t *testing.T) {
	f := &fField{attr: "a1", relID: "r1", state: "default", notNull: true}
	roles := map[string]*fRole{
		"1": {name: "m.agent", rels: map[string]int{"r1": 2}, attr: map[string]int{}},
		"2": {name: "m.reader", rels: map[string]int{"r1": 1}, attr: map[string]int{}},
		"3": {name: "m.override", rels: map[string]int{"r1": 2}, attr: map[string]int{"a1": 1}},
	}
	got := perRole(f, roles)
	want := " [je Rolle – Pflicht: m.agent; schreibgeschützt (kein Schreibrecht): m.override, m.reader]"
	if got != want {
		t.Fatalf("perRole = %q", got)
	}
	f.notNull = false
	if got := perRole(f, map[string]*fRole{"1": roles["1"]}); got != "" {
		t.Fatalf("plain writable field should add nothing, got %q", got)
	}
}
