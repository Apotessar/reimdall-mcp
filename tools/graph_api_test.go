package tools

import (
	"strings"
	"testing"
)

func TestApiNode(t *testing.T) {
	g := &appGraph{F: map[string]*gFunc{}, R: map[string]*gRel{"r:m.t": {Mod: "m", Name: "t",
		Trigs: []gTrig{{ID: "trg_1", Label: "BEFORE I", Func: "f:m.trg", Ops: []string{"INSERT"}}}}},
		J: map[string]*gJs{}, O: map[string]*gForm{}, V: map[string]*gVar{}, C: map[string]*gColl{},
		A: map[string]*gApi{"a:m.create": {Mod: "m", Name: "create", Info: "v1, POST", Roles: []string{"api"},
			Writes: []gEdge{{To: "r:m.t", Op: "INSERT"}}, WNote: []string{"POST, Join 0"}}}}
	g.F["f:m.trg"] = &gFunc{Mod: "m", Name: "trg", Trigger: true}
	k, err := g.key("api:m.create")
	if err != nil || k != "a:m.create" {
		t.Fatalf("key: %q %v", k, err)
	}
	st := g.next(k, "", false)
	if len(st) != 1 || !strings.Contains(st[0][0], "INSERT m.t (POST, Join 0)") || st[0][2] != "INSERT" {
		t.Fatalf("forward: %v", st)
	}
	if tr := g.next("r:m.t", st[0][2], false); len(tr) != 1 {
		t.Fatalf("trigger not followed: %v", tr)
	}
	if !strings.Contains(g.label(k), "Rollen api") {
		t.Fatalf("label: %s", g.label(k))
	}
}
