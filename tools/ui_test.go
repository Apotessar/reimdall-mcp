package tools

import (
	"context"
	"slices"
	"strings"
	"testing"

	"reimdall/versionpkg"
)

// TestUIIndex uses the shipped UI index of 3.13 (packages/ui/rei3-3.13.json).
func TestUIIndex(t *testing.T) {
	pkgs, err := versionpkg.LoadDir("../packages")
	if err != nil || pkgs["3.13"] == nil || pkgs["3.13"].UI == nil {
		t.Fatalf("load: %v", err)
	}
	d := &Deps{Packages: pkgs}
	search := func(a UIArgs) UIOut {
		t.Helper()
		_, out, err := d.uiSearch(context.Background(), nil, a)
		if err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
		return out
	}

	// German question about backups -> admin menu entry with menu path and access.
	out := search(UIArgs{Text: "Sicherungen"})
	h := out.Treffer[0]
	if h.Schluessel != "admin.navigationBackups" || len(h.Orte) == 0 || h.Orte[0].Menue != "Admin › Sicherungen" ||
		h.Orte[0].Pfad != "#/admin/backups" || !strings.Contains(h.Orte[0].Zugang, "Server-Symbol") {
		t.Errorf("Sicherungen: %+v", h)
	}

	// Round trip: Spanish term -> key -> German text and the same place.
	out = search(UIArgs{Text: "copias de seguridad", Sprachen: []string{"de_de"}})
	h = out.Treffer[0]
	if h.Schluessel != "admin.navigationBackups" || h.GefundenIn != "es_es" || h.Texte["de_de"] != "Sicherungen" {
		t.Errorf("es_es: %+v", h)
	}
	// Menu path in Spanish.
	out = search(UIArgs{Text: "Sicherungen", Sprachen: []string{"es_es"}})
	if m := out.Treffer[0].Orte[0].Menue; !strings.HasSuffix(m, "Copias de seguridad") {
		t.Errorf("menu es_es: %q", m)
	}

	// Page contents by prefix.
	out = search(UIArgs{Schluessel: "admin.backups", Max: 60})
	found := false
	for _, h := range out.Treffer {
		found = found || h.Schluessel == "admin.backups.dir" && h.Texte["de_de"] == "Zielverzeichnis*"
	}
	if !found || len(out.Treffer) < 5 {
		t.Errorf("prefix: %d hits", len(out.Treffer))
	}

	// A key prefix may end inside a segment (from a qwen run: admin.config.token).
	out = search(UIArgs{Schluessel: "admin.config.token"})
	found = false
	for _, h := range out.Treffer {
		found = found || h.Schluessel == "admin.config.tokenExpiryHours"
	}
	if !found {
		t.Errorf("prefix inside segment: %+v", out.Treffer)
	}
	// A guessed key without hits names the keys that exist one level up.
	out = search(UIArgs{Schluessel: "builder.function.schedule"})
	if len(out.Treffer) != 0 || !slices.Contains(out.Vorhanden, "builder.function.runOnce") {
		t.Errorf("guessed key: %d hits, vorhanden %v", len(out.Treffer), out.Vorhanden)
	}

	// Builder entity pages resolve to the module navigation.
	out = search(UIArgs{Schluessel: "builder.relation.retention"})
	if len(out.Treffer) == 0 || len(out.Treffer[0].Orte) == 0 || out.Treffer[0].Orte[0].Menue != "Builder › Relationen" {
		t.Errorf("builder: %+v", out.Treffer)
	}

	// Personal settings have no route but an access description.
	out = search(UIArgs{Text: "Dunkle Ansicht"})
	settings := false
	for _, o := range out.Treffer[0].Orte {
		settings = settings || strings.Contains(o.Zugang, "Personen-Symbol")
	}
	if !settings {
		t.Errorf("settings: %+v", out.Treffer[0])
	}

	if _, _, err := d.uiSearch(context.Background(), nil, UIArgs{Text: "x", Sprachen: []string{"xx_xx"}}); err == nil {
		t.Error("unknown language must fail")
	}
}
