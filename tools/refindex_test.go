package tools

import (
	"strings"
	"testing"
)

const (
	tMod  = "11111111-0000-0000-0000-000000000001"
	tRel  = "22222222-0000-0000-0000-000000000002"
	tAttr = "33333333-0000-0000-0000-000000000003"
	tForm = "44444444-0000-0000-0000-000000000004"
	tJs   = "55555555-0000-0000-0000-000000000005"
	tFld  = "66666666-0000-0000-0000-000000000006"
)

func testIndex() *refIndex {
	return &refIndex{
		table:  map[string]string{tMod: "module", tRel: "relation", tAttr: "attribute", tForm: "form", tJs: "js_function", tFld: "field"},
		name:   map[string]string{tMod: "lsw_tasks", tRel: "task", tAttr: "date_deadline", tForm: "task", tJs: "close_task"},
		module: map[string]string{tRel: tMod, tForm: tMod, tJs: tMod},
		owner:  map[string]string{tAttr: tRel, tJs: tForm, tFld: tForm},
	}
}

func TestRefIndexLabelAndResolve(t *testing.T) {
	x := testIndex()
	for id, want := range map[string]string{
		tAttr: "lsw_tasks.task.date_deadline",
		tJs:   "lsw_tasks.close_task (",
		tFld:  "66666666 in ",
		tMod:  "lsw_tasks",
	} {
		if got := x.label(id); !strings.Contains(got, want) {
			t.Errorf("label(%s) = %q, want %q", id[:8], got, want)
		}
	}
	for in, want := range map[string]string{"lsw_tasks.task.date_deadline": tAttr, "33333333": tAttr, tForm: tForm} {
		got, err := x.resolve(in)
		if err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("resolve(%q) = %v %v, want %s", in, got, err, want)
		}
	}
	if _, err := x.resolve("99999999-0000-0000-0000-000000000009"); err == nil {
		t.Error("data UUID must not resolve")
	}
	if got := x.codeText("PERFORM app.call_backend('" + tJs + "') -- " + tFld); !strings.Contains(got, "close_task") || strings.Contains(got, tJs) {
		t.Errorf("codeText: %q", got)
	}
}

func TestModelName(t *testing.T) {
	x := testIndex()
	r := Resolved{Art: "unbekannt"}
	modelName(x, tAttr, &r)
	if r.Art != "modell" || r.Modul != "lsw_tasks" || r.Tabelle != "app.attribute" || !strings.Contains(r.Name, "date_deadline") || !strings.Contains(r.Definition, "objekt_zeigen id=33333333") {
		t.Errorf("model element: %+v", r)
	}
	r = Resolved{Art: "unbekannt"}
	modelName(x, "99999999-0000-0000-0000-000000000009", &r)
	if r.Art != "unbekannt" || !strings.Contains(r.Definition, "Datensatz") {
		t.Errorf("data row: %+v", r)
	}
	r = Resolved{Art: "unbekannt"}
	modelName(nil, tAttr, &r)
	if r.Art != "unbekannt" || !strings.Contains(r.Definition, "Profil review") {
		t.Errorf("no review profile: %+v", r)
	}
}
