package tools

import (
	"strings"
	"testing"
)

func testGraph() *appGraph {
	g := &appGraph{F: map[string]*gFunc{}, R: map[string]*gRel{}, callers: map[string][]gEdge{}, writers: map[string][]gEdge{}, trigOn: map[string][]string{}}
	g.F["f:t.quick"] = &gFunc{Mod: "t", Name: "quick", Sched: []string{"einmalig"}, Writes: []gEdge{{To: "r:t.context", Op: "UPDATE", Line: 38}}}
	g.F["f:t.trg_list"] = &gFunc{Mod: "t", Name: "trg_list", Trigger: true, Calls: []gEdge{{To: "f:t.wf_register", Line: 4}}}
	g.F["f:t.wf_register"] = &gFunc{Mod: "t", Name: "wf_register", Calls: []gEdge{{To: "f:w.app_register", Line: 49}}}
	g.F["f:w.app_register"] = &gFunc{Mod: "w", Name: "app_register", Writes: []gEdge{{To: "r:w.template_app", Op: "INSERT", Line: 13}}}
	g.R["r:t.context"] = &gRel{Mod: "t", Name: "context", Trigs: []gTrig{
		{ID: "trg_fb3818cb", Label: "AFTER I/U/D je Zeile verzögert", Func: "f:t.trg_list", Ops: []string{"INSERT", "UPDATE", "DELETE"}},
		{ID: "trg_00000000", Label: "BEFORE D je Zeile", Func: "f:t.other", Ops: []string{"DELETE"}}}}
	g.R["r:w.template_app"] = &gRel{Mod: "w", Name: "template_app", Unique: []string{"ind_d98fa6a4(name)"}}
	g.trigOn["f:t.trg_list"] = []string{"r:t.context"}
	g.callers["f:t.wf_register"] = []gEdge{{To: "f:t.trg_list", Line: 4}}
	g.callers["f:w.app_register"] = []gEdge{{To: "f:t.wf_register", Line: 49}}
	g.writers["r:w.template_app"] = []gEdge{{To: "f:w.app_register", Op: "INSERT", Line: 13}}
	g.writers["r:t.context"] = []gEdge{{To: "f:t.quick", Op: "UPDATE", Line: 38}}
	return g
}

func TestGraphSteps(t *testing.T) {
	g := testGraph()
	if k, err := g.key("ind_d98fa6a4-4517-407a-901e-f3e2c5dc8665"); err != nil || k != "r:w.template_app" {
		t.Fatalf("key = %q %v", k, err)
	}
	// Forward: UPDATE on context fires only the trigger covering UPDATE.
	s := g.next("r:t.context", "UPDATE", false)
	if len(s) != 1 || !strings.Contains(s[0][0], "trg_fb3818cb") {
		t.Errorf("forward trigger steps = %v", s)
	}
	f := g.next("f:t.quick", "", false)
	if len(f) != 1 || f[0][0] != "Z.38 UPDATE t.context" {
		t.Errorf("forward write = %v", f)
	}
	// Backward from the index table to the writer and its callers.
	b := g.next("r:w.template_app", "", true)
	if len(b) != 1 || b[0][0] != "geschrieben von w.app_register() Z.13 INSERT" {
		t.Errorf("backward = %v", b)
	}
	tb := g.next("f:t.trg_list", "", true)
	if len(tb) != 1 || !strings.Contains(tb[0][0], "auf t.context") {
		t.Errorf("trigger backward = %v", tb)
	}
	if callLine("x\n\tPERFORM \"lsw_workflow\".\"app_register\"(_n);", "lsw_workflow.app_register") != 2 {
		t.Error("callLine")
	}
}
