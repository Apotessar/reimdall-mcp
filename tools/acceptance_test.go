package tools

import (
	"strings"
	"testing"
	"time"
)

func TestReviewBoundToFingerprint(t *testing.T) {
	w := newWatcher()
	w.names["m1"] = "rd_abnahme"
	w.snap["m1"] = map[string]fpEntry{"f1": {kind: "Frontend-Funktion", name: "abnahme_knopf", hash: "h1"}}
	e := ChangeEvent{Module: "rd_abnahme", Kind: "Frontend-Funktion", ID: "f1", Name: "abnahme_knopf", Was: "geändert"}
	w.reviews["f1"] = review{Hash: w.curHash(e), By: "pascal", At: time.Now()}
	if w.reviews["f1"].Hash != "h1" {
		t.Fatalf("hash: %q", w.reviews["f1"].Hash)
	}
	w.snap["m1"]["f1"] = fpEntry{kind: "Frontend-Funktion", name: "abnahme_knopf", hash: "h2"} // changed after the review
	if w.curHash(e) == w.reviews["f1"].Hash {
		t.Fatal("review must expire after a change")
	}
	if w.curHash(ChangeEvent{ID: "x", Was: "gelöscht"}) != deletedHash {
		t.Fatal("deleted objects are reviewed against a fixed marker")
	}
}

func TestAcceptMarkdown(t *testing.T) {
	vs := versionSet{bezug: []string{"rd_abnahme: Stand 2"}}
	items := []accItem{
		{e: ChangeEvent{Seq: 1, Kind: "Formular", Name: "liste|2", Was: "geändert", Detail: "Felder"}, status: "offen"},
		{e: ChangeEvent{Seq: 2, Kind: "Frontend-Funktion", Name: "abnahme_knopf", Was: "geändert", Detail: "Code"}, status: "geprüft",
			rv: review{By: "pascal", At: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC), Note: "ok"}},
	}
	md := acceptMarkdown("rd_abnahme", vs, items, []string{"FEHLER #1 x"}, "2 Änderungen")
	for _, want := range []string{"# Abnahme rd_abnahme", "| offen | Formular | liste\\|2 |", "pascal, 2026-12-12 – ok", "## Befunde", "- Bezug: rd_abnahme: Stand 2"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}
