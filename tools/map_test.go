package tools

import (
	"slices"
	"strings"
	"testing"
)

// TestNameInCode: calls and mentions count only when they point to the module of the function
// (cases from the qwen series: lsw_workflow registration by name, get_config_value_* called
// without REI3 placeholders, wf_register in several modules).
func TestNameInCode(t *testing.T) {
	g := &appGraph{F: map[string]*gFunc{
		"f:a.notify":   {Mod: "a", Name: "notify", body: "x := k.get_value('mail', 1);"},
		"f:k.helper":   {Mod: "k", Name: "helper", body: "PERFORM get_value('x', 2);"},
		"f:a.wf_const": {Mod: "a", Name: "wf_const", body: "RETURN 'wf_action_delete';"},
		"f:b.wf_reg":   {Mod: "b", Name: "wf_reg", body: "PERFORM w.wf_register(); PERFORM wf_action_delete();"},
	}}
	calls, text := nameInCode(g, "k", "get_value")
	if !slices.Equal(calls, []string{"a.notify", "k.helper"}) || len(text) != 0 {
		t.Errorf("get_value: calls %v, text %v", calls, text)
	}
	// Unqualified call in another module does not count; the mention in the own module does.
	calls, text = nameInCode(g, "a", "wf_action_delete")
	if len(calls) != 0 || !slices.Equal(text, []string{"a.wf_const"}) {
		t.Errorf("wf_action_delete: calls %v, text %v", calls, text)
	}
	// Qualified with another module: not this function.
	if calls, text = nameInCode(g, "a", "wf_register"); len(calls)+len(text) != 0 {
		t.Errorf("wf_register: calls %v, text %v", calls, text)
	}
}

// TestIsModule: aufrufweg names a module given as start point instead of failing silently.
func TestIsModule(t *testing.T) {
	g := &appGraph{F: map[string]*gFunc{"f:wf.reg": {Mod: "wf", Name: "reg"}}, R: map[string]*gRel{}, J: map[string]*gJs{}, O: map[string]*gForm{}}
	if !g.isModule("wf") || g.isModule("other") {
		t.Error("isModule")
	}
	if _, err := g.key("wf"); err == nil || !strings.Contains(err.Error(), "ist ein Modul") {
		t.Errorf("key(wf): %v", err)
	}
}
