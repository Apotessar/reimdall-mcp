package tools

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFpSQLOnlyGrantedColumns(t *testing.T) {
	inv := map[string][]string{
		"app.pg_function": {"id", "module_id", "name", "code_function"},
		"app.caption":     {"pg_function_id", "content", "value"},
	}
	var k fpKind
	for _, x := range fpKinds {
		if x.kind == "Backend-Funktion" {
			k = x
		}
	}
	sql, missing := fpSQL(k, inv)
	if !strings.Contains(sql, `o."code_function"`) || !strings.Contains(sql, `c."value"`) || !strings.Contains(sql, "to_jsonb") {
		t.Fatalf("granted columns missing: %s", sql)
	}
	if strings.Contains(sql, "is_frontend_exec") || strings.Contains(sql, "pg_function_schedule c") {
		t.Fatalf("ungranted column or table used: %s", sql)
	}
	if len(missing) != 1 || missing[0] != "app.pg_function_schedule" {
		t.Fatalf("missing = %v", missing)
	}
	if s, _ := fpSQL(k, map[string][]string{}); s != "" {
		t.Fatal("owner table without grant must yield no query")
	}
}

func fe(kind, name, h string) fpEntry {
	return newEntry(kind, name, `{"name":"`+name+`","x":"`+h+`"}`, nil, nil)
}

func TestWatcherDiff(t *testing.T) {
	w := newWatcher()
	old := map[string]fpEntry{
		"a": fe("Backend-Funktion", "f1", "h1"),
		"b": fe("Formular", "form1", "h2"),
		"c": fe("Relation", "rel", "h3"),
		"d": fe("Variable", "v_alt", "h4"),
	}
	cur := map[string]fpEntry{
		"a": fe("Backend-Funktion", "f1", "h1"),  // saved without change
		"b": fe("Formular", "form1", "h2x"),      // changed
		"d": fe("Variable", "v_neu", "h4y"),      // renamed
		"e": fe("Frontend-Funktion", "js", "h5"), // new
	}
	if !w.diff(time.Now(), "m", old, cur, false) {
		t.Fatal("changes expected")
	}
	got := map[string]string{}
	for _, e := range w.events {
		got[e.Name] = e.Was + "|" + e.PrevName
	}
	want := map[string]string{"form1": "geändert|", "v_neu": "geändert|v_alt", "js": "neu|", "rel": "gelöscht|"}
	if len(got) != len(want) {
		t.Fatalf("events %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: got %q want %q", k, got[k], v)
		}
	}
	if w.diff(time.Now(), "m", cur, cur, false) {
		t.Fatal("no change expected for identical fingerprints")
	}
}

func TestDetail(t *testing.T) {
	code := strings.Repeat("x", 50)
	o := newEntry("Backend-Funktion", "f", `{"name":"f","is_frontend_exec":false,"code_function":"`+code+`"}`, []string{"a", "b"}, []string{"Zeitpläne", "Beschriftungen"})
	e := newEntry("Backend-Funktion", "f", `{"name":"f","is_frontend_exec":true,"code_function":"`+code+`y"}`, []string{"a", "c"}, []string{"Zeitpläne", "Beschriftungen"})
	if d := detail(o, e); d != "Code, Frontend-Aufruf-Freigabe false → true, Beschriftungen" {
		t.Fatalf("detail = %q", d)
	}
	if detail(o, o) != "" || o.hash == e.hash {
		t.Fatal("hash/detail")
	}
}

func TestSortFindings(t *testing.T) {
	got := sortFindings([]finding{{sevOK, 1, "a"}, {sevWarn, 2, "b"}, {sevError, 3, "c"}, {sevError, 1, "d"}})
	want := []string{"FEHLER d", "FEHLER c", "WARNUNG b", "ok a"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %v", got)
	}
}

func TestWatcherStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w := newWatcher()
	w.path, w.format = filepath.Join(dir, "s.json"), "f1"
	e := newEntry("Formular", "auftraege", `{"name":"auftraege","is_list":false}`, []string{"a"}, []string{"Felder"})
	w.snap["m"] = map[string]fpEntry{"o1": e}
	w.builds["m"] = 3
	w.versions["m"] = versionBase{Build: 3, Snap: w.snap["m"]}
	w.diff(time.Now(), "mod", map[string]fpEntry{}, w.snap["m"], false)
	w.save()

	w2 := newWatcher()
	w2.path = w.path
	w2.load("f1")
	if w2.seq != 1 || w2.snap["m"]["o1"].hash != e.hash || w2.snap["m"]["o1"].cols["is_list"] != "false" || w2.versions["m"].Build != 3 {
		t.Fatalf("round trip: seq=%d snap=%+v versions=%+v", w2.seq, w2.snap["m"], w2.versions)
	}
	if evs := diffSnaps("mod", w2.versions["m"].Snap, w2.snap["m"]); len(evs) != 0 {
		t.Fatalf("unchanged since version: %v", evs)
	}
	w3 := newWatcher()
	w3.path = w.path
	w3.load("f2") // other fingerprint format: history kept, fingerprints dropped
	if w3.seq != 1 || len(w3.snap) != 0 || len(w3.versions) != 0 || w3.note == "" {
		t.Fatalf("format change: seq=%d snap=%d versions=%d note=%q", w3.seq, len(w3.snap), len(w3.versions), w3.note)
	}
}

func TestPartDiff(t *testing.T) {
	file := map[string]string{"a": "fields", "b": "fields", "c": "columns"}
	db := map[string]string{"a": "field", "c": "column", "d": "field"}
	if got := partDiff(file, db); got != "Teile +1 Feld −1 Feld" {
		t.Fatalf("partDiff: %q", got)
	}
	if partDiff(file, map[string]string{"a": "field", "b": "field", "c": "column"}) != "" {
		t.Fatal("equal sets must give no difference")
	}
	ids := map[string]string{}
	var v any
	_ = json.Unmarshal([]byte(`{"id":"11111111-0000-0000-0000-000000000001","fields":[{"id":"22222222-0000-0000-0000-000000000002","columns":[{"id":"33333333-0000-0000-0000-000000000003"}]}]}`), &v)
	collectIDs(v, "forms", ids)
	if ids["22222222-0000-0000-0000-000000000002"] != "fields" || ids["33333333-0000-0000-0000-000000000003"] != "columns" {
		t.Fatalf("collectIDs: %v", ids)
	}
}

func TestDetailNewVersion(t *testing.T) {
	o := newEntry("Modulrahmen", "Einstellungen", `{"release_build":1,"release_date":100}`, nil, nil)
	e := newEntry("Modulrahmen", "Einstellungen", `{"release_build":2,"release_date":200}`, nil, nil)
	if got := detail(o, e); got != "neue Version 1 → 2" {
		t.Fatalf("detail: %q", got)
	}
}

func TestSummarise(t *testing.T) {
	cur := map[string]fpEntry{}
	for i := range 60 {
		cur[fmt.Sprint(i)] = fpEntry{kind: "Icon", name: fmt.Sprint(i), hash: "h"}
	}
	if evs := summarise("m", map[string]fpEntry{}, cur, diffSnaps("m", map[string]fpEntry{}, cur)); len(evs) != 1 || evs[0].Was != "neu" || !strings.Contains(evs[0].Detail, "60 Objekten") {
		t.Fatalf("import: %+v", evs)
	}
	if evs := summarise("m", cur, map[string]fpEntry{}, diffSnaps("m", cur, map[string]fpEntry{})); len(evs) != 1 || evs[0].Was != "gelöscht" {
		t.Fatalf("module deleted: %+v", evs)
	}
	old := map[string]fpEntry{"x": {kind: "Formular", name: "x", hash: "a"}}
	if evs := summarise("m", old, cur, diffSnaps("m", old, cur)); len(evs) != 1 || !strings.Contains(evs[0].Detail, "60 Icon neu") || !strings.Contains(evs[0].Detail, "1 Formular gelöscht") {
		t.Fatalf("bulk: %+v", evs)
	}
	small := map[string]fpEntry{"x": {kind: "Formular", name: "x", hash: "b"}}
	if evs := summarise("m", old, small, diffSnaps("m", old, small)); len(evs) != 1 || evs[0].Kind != "Formular" {
		t.Fatalf("small change must stay single: %+v", evs)
	}
}
