package tools

import "testing"

func TestCountArgs(t *testing.T) {
	for in, want := range map[string]int{
		`).then(`:                           0,
		`, _id).then(`:                      1,
		`, a, 'x,y', [1,2], {a:1, b:2})`:    4,
		`, f(a, b), "c")`:                   2,
		`, ...args)`:                        -1,
		`, a /* x, y */, b // c, d` + "\n)": 2,
		"\n\t, `t,${x}`\n)":                 1,
	} {
		if got := countArgs(in); got != want {
			t.Errorf("countArgs(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestPgArityAndNote(t *testing.T) {
	tot, def, v := pgArity("_id integer, _name text DEFAULT NULL, _n numeric(10,2) = 0")
	if tot != 3 || def != 2 || v {
		t.Fatalf("pgArity = %d %d %v", tot, def, v)
	}
	f := &gFunc{Args: "_id integer, _manuell boolean"}
	if n := argNote(1, f); n != "übergibt 1 · Signatur 2 · PASST NICHT" {
		t.Errorf("argNote = %q", n)
	}
	if n := argNote(2, f); n != "übergibt 2 · Signatur 2" {
		t.Errorf("argNote = %q", n)
	}
}

func TestJsCalls(t *testing.T) {
	body := "let id = app.get_record_id(0);\napp.call_backend('b1f9ccc5-bd8e-4c23-9d05-767b480fdb97', id).then(r => {});\napp.form_open('0acd89fb-30bc-40f8-bd45-aed190549f1c', null, false)"
	c := jsCalls(body)
	if len(c) != 2 || c[0].Kind != "backend" || c[0].Line != 2 || c[0].N != 1 || c[1].Kind != "form" || c[1].N != 2 {
		t.Fatalf("jsCalls = %+v", c)
	}
}

func TestStaleWriters(t *testing.T) {
	g := &appGraph{
		F: map[string]*gFunc{}, R: map[string]*gRel{"r:m.t": {Trigs: []gTrig{{ID: "trg_1", Func: "f:m.trg", Ops: []string{"INSERT"}}}}},
		C: map[string]*gColl{"c:m.c": {Mod: "m", Name: "c", Rel: "r:m.t"}},
		callers: map[string][]gEdge{"c:m.c": {{To: "f:m.trg", Op: "update_collection"}, {To: "f:m.refresh", Op: "update_collection"}, {To: "j:m.add", Op: "collection_update"}},
			"f:m.set": {{To: "j:m.add", Op: "call_backend"}}},
		writers: map[string][]gEdge{"r:m.t": {
			{To: "f:m.ins", Op: "INSERT", Line: 3},     // covered by the refreshing trigger
			{To: "f:m.refresh", Op: "UPDATE", Line: 4}, // refreshes itself
			{To: "f:m.upd", Op: "UPDATE", Line: 7},     // stale
			{To: "f:m.set", Op: "DELETE", Line: 2},     // only called by a refreshing frontend function
		}},
	}
	got := g.staleWriters("c:m.c")
	if len(got) != 1 || got[0] != "m.upd Z.7 UPDATE" {
		t.Fatalf("staleWriters = %q", got)
	}
}
