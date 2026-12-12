package tools

import (
	"context"
	"slices"
	"strings"
	"testing"

	"reimdall/versionpkg"
)

// TestHandbookPackage checks the shipped handbook and the hint keys the tools ask for.
func TestHandbookPackage(t *testing.T) {
	p, err := versionpkg.Load("../packages/rei3-3.13.json")
	if err != nil || p.Handbook == nil {
		t.Fatalf("load: %v", err)
	}
	d := &Deps{Packages: map[string]*versionpkg.Package{"3.13": p}}
	ex := d.explainer()
	for _, k := range []string{"status:wartungsmodus", "status:builder", "status:lizenz_ohne", "status:lizenz_abgelaufen", "status:knoten_still",
		"befund:scheitert", "befund:scheitert_einmalig", "befund:ueberfaellig", "befund:nie_gelaufen",
		"spool:mail_spool", "spool:rest_spool", "spool:file_spool", "spool:doc_spool", "spool:code_spool", "spool:db_sync_send_spool",
		"art:frontend_aufruf", "art:frontend_funktion", "art:spooler", "art:leere_id", "art:unique_index", "art:fremdschluessel", "art:trigger", "art:trigger_verzoegert", "art:policy", "art:preset",
		"einstellung:log", "klasse:zeitplan_fehler", "klasse:fehler_aktion", "klasse:ladefehler_sql", "klasse:rest_aufruf"} {
		if len(ex.keys(k)) != 1 {
			t.Errorf("missing hint %s", k)
		}
	}
	got := ex.logKeys(`task 'wf_register' failed to execute, ERROR: duplicate key value violates unique constraint "ind_x" (SQLSTATE 23505)`, "zeitplan_fehler")
	if !slices.Equal(got, []string{"sqlstate:23505", "klasse:zeitplan_fehler"}) {
		t.Errorf("logKeys = %v", got)
	}
	got = ex.logKeys("failed to authenticate user (IP 10.0.0.x), token expired", "sonstiges")
	if len(got) != 1 || got[0] != "meldung:failed to authenticate user" {
		t.Errorf("pattern = %v", got)
	}
	if r := ex.result(); r["sqlstate:23505"] == "" || r["meldung:failed to authenticate user"] == "" {
		t.Errorf("result incomplete: %d", len(r))
	}
	if (&explainer{used: map[string]string{}}).keys("x:y") != nil {
		t.Error("nil handbook must yield no keys")
	}
}

// TestHandbookSearchTerms: search terms lead to their topic, are part of the value list and never
// shadow a topic name; anything else is an error (the SDK rejects it before the handler anyway).
func TestHandbookSearchTerms(t *testing.T) {
	p, err := versionpkg.Load("../packages/rei3-3.13.json")
	if err != nil {
		t.Fatal(err)
	}
	d := &Deps{Packages: map[string]*versionpkg.Package{"3.13": p}}
	_, out, err := d.handbook(context.Background(), nil, HandbookArgs{Thema: "wartung"})
	if err != nil || out.Thema != "betriebszustaende" || out.Text == "" || out.Hinweis == "" {
		t.Fatalf("wartung: thema=%q hinweis=%q err=%v", out.Thema, out.Hinweis, err)
	}
	if _, out, err := d.handbook(context.Background(), nil, HandbookArgs{Thema: "logs"}); err != nil || out.Thema != "logs" || out.Hinweis != "" {
		t.Errorf("logs: thema=%q hinweis=%q err=%v", out.Thema, out.Hinweis, err)
	}
	if _, _, err := d.handbook(context.Background(), nil, HandbookArgs{Thema: "xyzzy"}); err == nil {
		t.Error("xyzzy: expected error")
	}
	vals := topicValues(p.Handbook)
	seen := map[string]bool{}
	for _, v := range vals {
		if seen[v] {
			t.Errorf("value %q twice in the list", v)
		}
		seen[v] = true
	}
	if !seen["wartung"] || !seen["betriebszustaende"] {
		t.Error("value list lacks topic or search term")
	}
	t.Logf("%d values, %d characters", len(vals), len(strings.Join(vals, ",")))
}
