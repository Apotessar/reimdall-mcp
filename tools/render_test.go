package tools

import (
	"slices"
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	out := FunctionOut{Instanz: "test", Modul: "m", Funktion: "f", Gefunden: true,
		Zeitplaene:      []string{"einmalig"},
		AusgeloestDurch: []Trig{{Name: "trg_1", Tabelle: "m.r", Zeitpunkt: "AFTER", Ereignis: "INSERT", JeZeile: true, Funktion: "m.f", Status: "aktiv"}},
		Deutungen:       map[string]string{"b:x": "zwei", "a:x": "eins"},
		Code:            "CREATE FUNCTION m.f()\n 1| BEGIN\n 2| \tRETURN \"x\";\n",
	}
	got := render(out)
	for _, want := range []string{
		"instanz: test\n", "gefunden: ja\n", "frontendAufruf: nein\n", "zeitplaene: einmalig\n",
		"ausgeloestDurchTrigger: trg_1 m.r AFTER INSERT je Zeile → m.f\n",
		"deutungen:\n  a:x: eins\n  b:x: zwei\n",
		"code:\n  CREATE FUNCTION m.f()\n   1| BEGIN\n   2| \tRETURN \"x\";\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "argumente") || strings.Contains(got, `\n`) {
		t.Errorf("omitempty or escaping wrong:\n%s", got)
	}
}

func TestSpoolCalls(t *testing.T) {
	got := spoolCalls("BEGIN\n  PERFORM instance.pdf_create_attach(a,b,c,d);\n  x := 1;\n  PERFORM INSTANCE.rest_call('GET', u, NULL);\n  PERFORM instance.files_get(a, b);\nEND")
	if len(got) != 2 || got[0] != "Z.2 pdf_create_attach" || got[1] != "Z.4 rest_call" {
		t.Fatalf("spoolCalls = %v", got)
	}
}

func TestCapOutput(t *testing.T) {
	text := strings.Repeat("zeile mit etwas text\n", 2000)
	got := capOutput(text, narrowing(QueryArgs{}))
	if len(got) > outputLimit || !strings.HasSuffix(got, "eingrenzen mit formular, relation, nur]\n") {
		t.Errorf("len %d, tail %q", len(got), got[len(got)-90:])
	}
	if !strings.HasSuffix(strings.Split(got, "…")[0], "text\n") {
		t.Error("not cut at a line boundary")
	}
}

func TestNormalizeLog(t *testing.T) {
	a := normalizeLog("TRANSACTION 190060, started by login ID 1 (192.0.2.x)")
	b := normalizeLog("TRANSACTION 151526, started by login ID 1 (192.0.2.x)")
	if a != b {
		t.Fatalf("transaction numbers not ignored: %q vs %q", a, b)
	}
	c := normalizeLog("will start next task at 2026-12-10 20:22:27 +0000 UTC ('Email dispatch')")
	if c != "will start next task at <zeit> ('Email dispatch')" {
		t.Fatalf("time not normalized: %q", c)
	}
	if normalizeLog("TRANSACTION 5, get data, payload: {\"x\":1}") != normalizeLog("TRANSACTION 7, get data, payload: {}") {
		t.Fatal("payload not ignored")
	}
	if levelRank("Fehler") >= levelRank("Info") {
		t.Fatal("level order")
	}
}

func TestPageList(t *testing.T) {
	var l []string
	for _, n := range []string{"alpha", "beta", "gamma", "delta2", "epsilon"} {
		l = append(l, n+"() → INTEGER · schreibt: x(UPDATE)")
	}
	slices.Sort(l)
	p, note := pageList(l, "", 100)
	if len(p) != 2 || !strings.Contains(note, "Weiter mit ab=delta2.") {
		t.Fatalf("first page: %v %q", p, note)
	}
	p, note = pageList(l, "delta2", 100)
	if !strings.HasPrefix(p[0], "delta2") || !strings.Contains(note, "Einträge 3–4 von 5") {
		t.Fatalf("second page: %v %q", p, note)
	}
	if p, note = pageList(l, "", 100000); len(p) != 5 || note != "" {
		t.Fatalf("all: %v %q", p, note)
	}
}

func TestRenderListWithCommas(t *testing.T) {
	out := render(struct {
		A []string `json:"a"`
		B []string `json:"b"`
	}{[]string{"x: Code, Felder", "y"}, []string{"x", "y"}})
	if !strings.Contains(out, "a:\n  - x: Code, Felder\n  - y") || !strings.Contains(out, "b: x, y") {
		t.Fatalf("render = %q", out)
	}
}

func TestChartSummary(t *testing.T) {
	opt := `{"series":[{"type":"pie","encode":{"itemName":1,"value":0,"tooltip":-1}},{"type":"bar","encode":{"x":0,"y":[1,3]}}]}`
	l, iss := chartSummary("abcd1234", opt, []string{"_r0.anzahl [count]", "_r0.status"})
	if !strings.Contains(l, "pie(itemName=_r0.status value=_r0.anzahl [count] tooltip=–)") || !strings.Contains(l, "y=_r0.status+Spalte 3 fehlt") {
		t.Fatalf("label: %s", l)
	}
	if len(iss) != 1 || !strings.Contains(iss[0], "Spalte 3") {
		t.Fatalf("issues: %v", iss)
	}
	if _, iss := chartSummary("x", "{kaputt", nil); len(iss) != 1 {
		t.Fatalf("invalid json: %v", iss)
	}
}

func TestSecretNamesAndDataOptions(t *testing.T) {
	for _, n := range []string{"api_key", "Token", "client_secret", "password", "auth_header", "cert_pem"} {
		if !reSecret.MatchString(n) {
			t.Errorf("%s should be secret", n)
		}
	}
	for _, n := range []string{"name", "titel", "status", "url"} {
		if reSecret.MatchString(n) {
			t.Errorf("%s should not be secret", n)
		}
	}
	if dataOptionsDE("0") != "" || dataOptionsDE("6") != "Daten: nur anlegen/ändern (nur Oberfläche)" || dataOptionsDE("-1") == "" {
		t.Fatal(dataOptionsDE("6"))
	}
}
