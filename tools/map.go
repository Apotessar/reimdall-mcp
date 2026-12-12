package tools

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type MapArgs struct {
	Target
	Modul string `json:"modul,omitempty" jsonschema:"Modulname = Datenbankschema, z. B. lsw_tickets; leer = alle Module der Instanz bzw. mit suche: Suche über alle Module"`
	Teil  string `json:"teil,omitempty" jsonschema:"Nur einen Teil zeigen: relationen, attribute (alle Attribute des Moduls mit Typ, Pflicht, Standard, Beziehung, Index, Verwendung), funktionen, frontend, formulare, menues, variablen, sammlungen, uebersetzungen (fehlende Texte je Sprache) oder apis (Standard: alles); ohne modul: teil=apis = alle APIs der Instanz, teil=relationen = größte Tabellen der Datenbank"`
	Suche string `json:"suche,omitempty" jsonschema:"Nur Zeilen, die diesen Text enthalten (ohne Groß/Klein), z. B. einen Relations- oder Funktionsnamen"`
	Ab    string `json:"ab,omitempty" jsonschema:"Mit teil: Liste ab diesem Namen fortsetzen (große Module kommen in Teilen, die Ausgabe nennt den nächsten Namen)"`
}

type MapOut struct {
	Instanz    string   `json:"instanz"`
	Modul      string   `json:"modul,omitempty"`
	Module     []string `json:"module,omitempty"`     // without modul: all modules of the instance
	Uebersicht []string `json:"uebersicht,omitempty"` // without teil/suche: counts per part instead of the lists (O3)
	Auffaellig []string `json:"auffaellig,omitempty"` // without teil/suche: findings worth a look
	Relationen []string `json:"relationen,omitempty"`
	Attribute  []string `json:"attribute,omitempty"` // teil=attribute: every attribute of the module
	Funktionen []string `json:"funktionen,omitempty"`
	Eingehend  []string `json:"eingehend,omitempty"` // calls from other modules into this one
	Frontend   []string `json:"frontendFunktionen,omitempty"`
	Aufrufe    []string `json:"aufrufe,omitempty"`             // teil=aufrufe: every call_backend site with arguments, signature and release
	CallCheck  string   `json:"callBackendPruefung,omitempty"` // all call_backend sites of the module against the signatures
	Formulare  []string `json:"formulare,omitempty"`
	Menues     []string `json:"menues,omitempty"` // teil=menues: every menu entry as path, with form and roles
	Variablen  []string `json:"variablen,omitempty"`
	Sammlungen []string `json:"sammlungen,omitempty"`
	Apis       []string `json:"apis,omitempty"`
	Texte      []string `json:"fehlendeTexte,omitempty"` // teil=uebersetzungen
	Hinweis    string   `json:"hinweis"`
}

const mapDesc = `Ohne modul: alle Module der Instanz (Titel, Stand, Größe, nutzt/genutzt von); ohne modul mit suche (und optional teil): Treffer aus allen Modulen als modul.name. Mit modul: Landkarte des Moduls, Einstieg jeder Analyse: Relationen mit Unique-Indexen, Triggern, Vorgaben, Richtlinien, Verschlüsselung und Schreibern aus anderen Modulen, alle Attribute (teil=attribute), Backend-Funktionen (Zeitplan, Frontend-Aufruf, ruft, schreibt, genutzte instance.*-Funktionen wie mail_send, EXECUTE, EXCEPTION, Zeilen), ` +
	`Frontend-Funktionen mit Auslösern, genutzten app.*-Funktionen (dialog_show …) und callBackendPruefung (alle call_backend des Moduls gegen Signatur und Freigabe; teil=aufrufe zeigt jede Stelle mit Nachweis), Formulare mit Feldarten (Liste, Kalender, Diagramm, Schaltfläche …), Menüs, Rollen, Schreibzugriffen, Zustandsregeln und welche Formulare sie öffnen, Menüs als Baum (teil=menues), Variablen, Sammlungen, APIs. ` +
	`Ohne teil: Übersicht (Anzahl je Teil, auch Suchleisten, Widgets, Client-Ereignisse/Hotkeys, Anmeldeformulare, PDF-Dokumente, Hilfe) und Auffälligkeiten; Listen mit teil, einzelne Einträge mit suche. Details mit funktion_zeigen/relation_zeigen/formular_zeigen, Wege mit aufrufweg.`

type PathArgs struct {
	Target
	Von      string `json:"von" jsonschema:"Startpunkt: modul.funktion (Backend oder Frontend), modul.relation, Unique-Index ind_xxxxxxxx; eindeutig mit frontend:modul.funktion, formular:modul.formular, variable:…, sammlung:modul.sammlung bzw. api:modul.api"`
	Nach     string `json:"nach,omitempty" jsonschema:"Optionales Ziel (gleiches Format): dann nur die Wege von 'von' nach 'nach'"`
	Richtung string `json:"richtung,omitempty" jsonschema:"vorwaerts (Standard: was löst 'von' aus) oder rueckwaerts (wer führt zu 'von', z. B. wer schreibt in die Tabelle eines Index)"`
	Tiefe    int    `json:"tiefe,omitempty" jsonschema:"Maximale Schrittzahl, 1-8 (Standard 5)"`
}

type PathOut struct {
	Instanz string `json:"instanz"`
	Baum    string `json:"baum"`
	Hinweis string `json:"hinweis"`
}

const pathDesc = `Verfolgt Wege durch alle Module als Baum: Funktion ruft Funktion, schreibt in Relation, löst Trigger aus; ` +
	`Formular → Frontend-Funktion → call_backend (Argumentzahl gegen Signatur). vorwaerts: was 'von' auslöst; rueckwaerts: wer zu 'von' führt. ` +
	`Typisch: von = Unique-Index aus einer Fehlermeldung, richtung = rueckwaerts.`

func (d *Deps) AddMap(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "modul_karte", Title: "Landkarte eines Moduls", Description: mapDesc,
		InputSchema: inputSchema[MapArgs](map[string][]string{"teil": {"relationen", "attribute", "funktionen", "frontend", "formulare", "menues", "variablen", "sammlungen", "apis", "aufrufe", "uebersetzungen"}}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "modul_karte", d.moduleMap))
}

func (d *Deps) AddPath(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "aufrufweg", Title: "Aufrufwege verfolgen", Description: pathDesc,
		InputSchema: inputSchema[PathArgs](map[string][]string{"richtung": {"vorwaerts", "rueckwaerts"}}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "aufrufweg", d.callPath))
}

func (d *Deps) moduleMap(ctx context.Context, _ *mcp.CallToolRequest, a MapArgs) (*mcp.CallToolResult, MapOut, error) {
	out := MapOut{Instanz: a.Instanz, Modul: a.Modul}
	g, err := d.graph(ctx, a.Instanz)
	if err != nil {
		return nil, out, err
	}
	mod := strings.ToLower(a.Modul)
	pool, _, err := d.Ready(ctx, a.Instanz, "review")
	if err != nil {
		return nil, out, err
	}
	allApis := mod == "" && strings.ToLower(a.Teil) == "apis" // 2.16: all APIs of the instance in one call
	if mod == "" && !allApis {
		if a.Suche != "" {
			return nil, out, d.searchAllModules(ctx, pool, a, &out)
		}
		if strings.ToLower(a.Teil) == "relationen" {
			if out.Relationen, err = largestTables(ctx, pool, 30); err != nil {
				return nil, out, err
			}
			size, err := databaseSize(ctx, pool)
			out.Hinweis = "Die 30 größten Tabellen der Datenbank (gesamt " + size + ") mit Indexen, auch REI3-eigene (instance, app …). Relationen eines Moduls mit modul."
			return nil, out, err
		}
		if a.Teil != "" {
			return nil, out, fmt.Errorf("teil ohne modul gibt es nur für apis und relationen; über alle Module mit suche (z. B. suche=zeitplan), sonst modul angeben")
		}
		hidden := map[string]bool{}
		if bp, _, err := d.Ready(ctx, a.Instanz, "betrieb"); err == nil { // instance.module_meta.hidden is granted to betrieb only
			if err := scanAll(ctx, bp, `SELECT m.name FROM instance.module_meta i JOIN app.module m ON m.id = i.module_id WHERE i.hidden`,
				func(s []string) { hidden[s[0]] = true }); err != nil {
				return nil, out, err
			}
			out.Hinweis = fmt.Sprintf("Für Benutzer ausgeblendet (Admin › Anwendungen): %d Module. ", len(hidden))
		}
		return nil, out, instanceMap(ctx, pool, g, hidden, &out)
	}
	est, err := rowEstimates(ctx, pool, mod)
	if err != nil {
		return nil, out, err
	}
	short := func(k string) string { // own module without prefix
		return strings.TrimPrefix(k[2:], mod+".")
	}
	total := 0
	keep := func(line string) bool {
		total++
		return a.Suche == "" || strings.Contains(strings.ToLower(line), strings.ToLower(a.Suche))
	}
	part := strings.ToLower(a.Teil)
	full := a.Suche != "" || part != "" // without a filter: table of contents with findings (O3)
	found := false
	var flags []string // findings for the overview
	nRel, nTrig, nUniq, nSched, nFront, nTrigFn, nUnused, nPreset, nPolicy, nCrypt, nForeign := 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0
	var plain []string
	if part == "" || part == "relationen" {
		relCounts := map[string][2]int{} // presets, policies
		encrypted, history, rows := map[string]bool{}, map[string]string{}, int64(0)
		if err := scanAll(ctx, pool, `SELECT r.name, (SELECT count(*) FROM app.preset p WHERE p.relation_id = r.id)::text,
			(SELECT count(*) FROM app.relation_policy rp WHERE rp.relation_id = r.id)::text, r.encryption::text,
			concat_ws(' oder ', NULLIF(r.retention_count, 0) || ' Änderungen', NULLIF(r.retention_days, 0) || ' Tage')
			FROM app.relation r JOIN app.module m ON m.id = r.module_id WHERE m.name = $1`, func(s []string) {
			var c [2]int
			fmt.Sscan(s[1], &c[0])
			fmt.Sscan(s[2], &c[1])
			relCounts[s[0]] = c
			encrypted[s[0]] = s[3] == "true"
			if s[4] != "" {
				history[s[0]] = s[4]
			}
		}, mod); err != nil {
			return nil, out, err
		}
		forms := map[string][]string{} // relation -> forms opening its records
		for _, k := range slices.Sorted(maps.Keys(g.O)) {
			if o := g.O[k]; o.Rel != "" {
				rk := "r:" + o.Rel
				if !strings.Contains(o.Rel, ".") {
					rk = "r:" + o.Mod + "." + o.Rel
				}
				forms[rk] = append(forms[rk], short(k))
			}
		}
		incoming, nIn, err := incomingRelationships(ctx, pool, mod)
		if err != nil {
			return nil, out, err
		}
		if part == "relationen" {
			big, err := largestRelations(ctx, pool, mod, 3)
			if err != nil {
				return nil, out, err
			}
			out.Hinweis += fmt.Sprintf("Größte nach Speicherplatz: %s. Beziehungen aus anderen Modulen hierher: %d („Beziehung von“). ", strings.Join(big, ", "), nIn)
		}
		indexes, err := relationIndexes(ctx, pool, mod)
		if err != nil {
			return nil, out, err
		}
		for _, k := range slices.Sorted(maps.Keys(g.R)) {
			r := g.R[k]
			if r.Mod != mod {
				continue
			}
			found = true
			nRel++
			rows += max(lookupRows(est, r.Name), 0)
			if len(r.Trigs) > 0 {
				nTrig++
			}
			if len(r.Unique) > 0 {
				nUniq++
			}
			if c := relCounts[r.Name]; c[0] > 0 {
				nPreset++
			}
			if encrypted[r.Name] {
				nCrypt++
			}
			var foreign []string // writers from other modules, ops per writer
			fops := map[string][]string{}
			for _, w := range g.writers[k] {
				if wm := strings.SplitN(w.To[2:], ".", 2)[0]; wm != mod && !slices.Contains(fops[w.To[2:]], w.Op) {
					fops[w.To[2:]] = append(fops[w.To[2:]], w.Op)
				}
			}
			for _, wk := range slices.Sorted(maps.Keys(fops)) {
				foreign = append(foreign, wk+"("+strings.Join(fops[wk], ",")+")")
			}
			if len(foreign) > 0 {
				nForeign++
			}
			if c := relCounts[r.Name]; c[1] > 0 {
				nPolicy++
			}
			if !full && len(r.Unique) == 0 && len(r.Trigs) == 0 && !encrypted[r.Name] && len(foreign) == 0 {
				plain = append(plain, r.Name+" "+fmtRows(lookupRows(est, r.Name)))
				continue
			}
			s := fmt.Sprintf("%s [%d Attr, %s Zeilen]", r.Name, r.Attrs, fmtRows(lookupRows(est, r.Name)))
			if len(r.Unique) > 0 {
				s += " unique: " + strings.Join(r.Unique, " ")
			}
			if ix := indexes[r.Name]; len(ix) > 0 {
				s += " · Index: " + strings.Join(ix, ", ")
			}
			if c := relCounts[r.Name]; c[0] > 0 || c[1] > 0 {
				s += fmt.Sprintf(" · Vorgaben %d · Richtlinien %d", c[0], c[1])
			}
			if encrypted[r.Name] {
				s += " · verschlüsselt"
			}
			if f := forms[k]; len(f) > 0 {
				s += " · Formular: " + strings.Join(f, ", ")
			} else {
				s += " · kein Formular"
			}
			if in := incoming[r.Name]; len(in) > 8 {
				s += fmt.Sprintf(" · Beziehung von: %s … (%d)", strings.Join(in[:8], ", "), len(in))
			} else if len(in) > 0 {
				s += " · Beziehung von: " + strings.Join(in, ", ")
			}
			if h := history[r.Name]; h != "" {
				s += " · Änderungshistorie: behält " + h
			}
			if len(foreign) > 0 {
				slices.Sort(foreign)
				s += " · beschrieben von anderen Modulen: " + strings.Join(foreign, ", ")
			}
			for i, t := range r.Trigs {
				if i == 0 {
					s += " · trigger: "
				} else {
					s += "; "
				}
				s += t.Label + " → " + short(t.Func)
			}
			if keep(s) {
				out.Relationen = append(out.Relationen, s)
			}
		}
		if part == "relationen" {
			out.Hinweis += fmt.Sprintf("Zeilen insgesamt %s (Schätzung der PostgreSQL-Statistik). Relationen mit Änderungshistorie (Retention): %d. ", fmtRows(rows), len(history))
		}
		if len(plain) > 0 {
			out.Relationen = append(out.Relationen, "ohne Unique-Index und Trigger: "+strings.Join(plain, ", "))
		}
	}
	if part == "attribute" || part == "" && a.Suche != "" {
		x, err := d.refs(ctx, a.Instanz)
		if err != nil {
			return nil, out, err
		}
		attrs, unused, err := moduleAttributes(ctx, pool, x, mod)
		if err != nil {
			return nil, out, err
		}
		if part == "attribute" {
			out.Hinweis = fmt.Sprintf("%d Attribute, davon %d „nirgends verwendet“ (kein Verweis in Modell oder Code; Indexe zählen nicht), die übrigen sind genutzt. ", len(attrs), unused) +
				"Ohne das Attribut id, das jede Relation zusätzlich hat. Beziehungen zu REI3-Logins gibt es nicht; Module speichern die Login-ID als Zahl. "
		}
		rels := map[string]int{}
		for _, s := range attrs {
			found = true
			for _, c := range []string{"1:1", "n:1"} {
				if strings.Contains(s, " · "+c+" → ") {
					rels[c]++
				}
			}
			if keep(s) {
				out.Attribute = append(out.Attribute, s)
			}
		}
		if part == "attribute" {
			out.Hinweis = fmt.Sprintf("Beziehungen des Moduls: %d × n:1, %d × 1:1. ", rels["n:1"], rels["1:1"]) + out.Hinweis
		}
	}
	if part == "" || part == "funktionen" {
		unused, err := d.uncalledFunctions(ctx, pool, g, a.Instanz, mod)
		if err != nil {
			return nil, out, err
		}
		nDefault := 0               // functions with optional arguments
		nTraits := [4]int{}         // functions with dynamic SQL, exception blocks, REI3 functions
		in := map[string][]string{} // own function -> calling modules
		for _, k := range slices.Sorted(maps.Keys(g.F)) {
			f := g.F[k]
			if f.Mod != mod {
				for _, c := range f.Calls {
					if strings.HasPrefix(c.To, "f:"+mod+".") && !slices.Contains(in[c.To], f.Mod) {
						in[c.To] = append(in[c.To], f.Mod)
					}
				}
				continue
			}
			found = true
			if len(f.Sched) > 0 {
				nSched++
			}
			if f.Frontend {
				nFront++
			}
			if f.Trigger {
				nTrigFn++
			}
			s := f.Name + "(" + f.Args + ")"
			if f.Ret != "" {
				s += " → " + f.Ret
			}
			if t := f.tags(); t != "" {
				s += " [" + t + "]"
			}
			if len(f.Calls) > 0 {
				var c []string
				for _, e := range f.Calls {
					c = append(c, short(e.To))
				}
				slices.Sort(c)
				s += " · ruft: " + strings.Join(slices.Compact(c), ", ")
			}
			if len(f.Writes) > 0 {
				ops := map[string][]string{}
				for _, w := range f.Writes {
					if !slices.Contains(ops[w.To], w.Op) {
						ops[w.To] = append(ops[w.To], w.Op)
					}
				}
				var w []string
				for _, rk := range slices.Sorted(maps.Keys(ops)) {
					w = append(w, short(rk)+"("+strings.Join(ops[rk], ",")+")")
				}
				s += " · schreibt: " + strings.Join(w, ", ")
			}
			if _, def, _ := pgArity(f.Args); def > 0 {
				nDefault++
			}
			traits := codeTraits(f.body)
			for i, t := range []string{"dynamisches SQL", "EXCEPTION", "instance:", "bricht mit Meldung ab"} {
				if strings.Contains(traits, t) {
					nTraits[i]++
				}
			}
			s += traits
			if note := unused[f.Name]; note != "" {
				nUnused++
				s += " · " + note
				flags = append(flags, "Funktion "+f.Name+": "+note)
			}
			if keep(s) {
				out.Funktionen = append(out.Funktionen, s)
			}
		}
		switch {
		case nUnused > 0:
			out.Hinweis = uncalledHint + out.Hinweis
		case len(unused) == 0 && part == "funktionen" && a.Suche == "":
			out.Hinweis = "Jede Backend-Funktion des Moduls hat einen Aufrufer im Modell (Funktion, Trigger, Zeitplan, Frontend, Richtlinie o. Ä.). " + out.Hinweis
		}
		if part == "funktionen" {
			out.Hinweis += fmt.Sprintf("Im Code aller Funktionen geprüft und je Zeile markiert: dynamisches SQL (EXECUTE) in %d, Fehlerbehandlung (EXCEPTION) in %d, REI3-Funktionen (instance:) in %d, Abbruch mit Meldung (RAISE, abort_show_message) in %d; Argumente mit DEFAULT (steht in der Signatur): %d, Trigger-Funktionen: %d, mit Zeitplan: %d. ", nTraits[0], nTraits[1], nTraits[2], nTraits[3], nDefault, nTrigFn, nSched)
			var same []string // functions of other modules with the same name
			for _, k := range slices.Sorted(maps.Keys(g.F)) {
				if f := g.F[k]; f.Mod != mod && g.F["f:"+mod+"."+f.Name] != nil {
					same = append(same, f.Mod+"."+f.Name)
				}
			}
			if len(same) > 15 {
				same = append(same[:15], fmt.Sprintf("… (%d)", len(same)))
			}
			if len(same) > 0 {
				out.Hinweis += "Gleicher Funktionsname in anderen Modulen: " + strings.Join(same, ", ") + ". "
			} else {
				out.Hinweis += "Kein Funktionsname kommt in einem anderen Modul vor. "
			}
			definer, err := definerFunctions(ctx, pool, mod)
			if err != nil {
				return nil, out, err
			}
			if len(definer) == 0 {
				out.Hinweis += "Keine Funktion ist SECURITY DEFINER (REI3 legt alle ohne diese Option an). "
			} else {
				out.Hinweis += "SECURITY DEFINER (außerhalb von REI3 gesetzt): " + strings.Join(definer, ", ") + ". "
			}
			out.Hinweis += "„instance:“ nennt alle REI3-Funktionen im Code (Mail = mail_send, REST = rest_call, PDF = pdf_create_…); fehlt es, ruft der Code keine auf. "
		}
		for _, k := range slices.Sorted(maps.Keys(in)) {
			if s := short(k) + " ← " + strings.Join(in[k], ", "); keep(s) {
				out.Eingehend = append(out.Eingehend, s)
			}
		}
	}
	if part == "" || part == "frontend" || part == "aufrufe" {
		nCalls, bad := 0, []string{}
		nFns, nSpread, other := 0, 0, map[string]bool{}
		for _, k := range slices.Sorted(maps.Keys(g.J)) {
			j := g.J[k]
			if j.Mod != mod {
				continue
			}
			found = true
			counted := false
			for _, e := range j.Calls {
				if e.To[0] != 'f' {
					continue
				}
				nCalls++
				if !counted {
					nFns, counted = nFns+1, true
				}
				if m := strings.SplitN(e.To[2:], ".", 2)[0]; m != mod {
					other[m] = true
				}
				if strings.Contains(e.Op, "nicht zählbar") {
					nSpread++
				}
				why := []string{}
				if strings.Contains(e.Op, "PASST NICHT") {
					why = append(why, e.Op)
				}
				if f := g.F[e.To]; f != nil && !f.Frontend {
					why = append(why, "ohne Frontend-Aufruf-Freigabe")
				}
				if part == "aufrufe" {
					t := strings.TrimPrefix(e.To[2:], mod+".")
					rel := "freigegeben"
					if f := g.F[e.To]; f == nil {
						rel = "Ziel unbekannt"
					} else if !f.Frontend {
						rel = "NICHT freigegeben"
					}
					src := j.Name
					if j.Form != "" {
						src += " [" + j.Form + "]"
					}
					line := fmt.Sprintf("%s Z.%d → %s · %s · %s", src, e.Line, t, e.Op, rel)
					if keep(line) {
						out.Aufrufe = append(out.Aufrufe, line)
					}
				}
				if len(why) > 0 {
					bad = append(bad, fmt.Sprintf("%s Z.%d → %s (%s)", strings.TrimPrefix(k[2:], mod+"."), e.Line, short(e.To), strings.Join(why, "; ")))
				}
			}
			s := strings.TrimPrefix(k[2:], mod+".") + "(" + j.Args + ")"
			if j.Form != "" {
				s += " [Formular " + j.Form + "]"
			}
			var by []string // form events and frontend functions that run it
			for _, c := range g.callers[k] {
				switch c.To[0] {
				case 'o':
					by = append(by, "Formular "+short(c.To)+" "+c.Op)
				case 'j':
					by = append(by, short(c.To)+" (frontend)")
				}
			}
			if len(by) > 0 {
				slices.Sort(by)
				s += " · ausgelöst: " + strings.Join(slices.Compact(by), ", ")
			}
			if len(j.Sources) > 0 {
				s += " [" + strings.Join(slices.Compact(slices.Sorted(slices.Values(j.Sources))), ", ") + "]"
			}
			var c []string
			for _, e := range j.Calls {
				t := short(e.To)
				switch e.To[0] {
				case 'o':
					t = "Formular " + t
				case 'j':
					t += " (frontend)"
				case 'v':
					t = "setzt Variable " + t
				case 'c':
					t = "aktualisiert Sammlung " + t
				}
				if strings.Contains(e.Op, "PASST NICHT") {
					t += " (Argumente passen nicht)"
				}
				c = append(c, t)
			}
			if len(c) > 0 {
				slices.Sort(c)
				s += " · ruft: " + strings.Join(slices.Compact(c), ", ")
			}
			s += jsTraits(j.body)
			if len(j.Dangling) > 0 {
				s += fmt.Sprintf(" · %d Verweis(e) ohne Ziel", len(j.Dangling))
				flags = append(flags, fmt.Sprintf("Frontend-Funktion %s: %d Verweis(e) ohne Ziel", strings.TrimPrefix(k[2:], mod+"."), len(j.Dangling)))
			}
			if part != "aufrufe" && keep(s) {
				out.Frontend = append(out.Frontend, s)
			}
		}
		if nCalls > 0 {
			scope := fmt.Sprintf("alle %d call_backend-Aufrufe aus %d Frontend-Funktionen", nCalls, nFns)
			if len(other) > 0 {
				scope += " (auch Ziele in " + strings.Join(slices.Sorted(maps.Keys(other)), ", ") + ")"
			}
			scope += " einzeln gegen Argumentzahl der Signatur (DEFAULT, VARIADIC berücksichtigt) und Frontend-Freigabe geprüft"
			if nSpread > 0 {
				scope += fmt.Sprintf("; %d mit Spread nicht zählbar", nSpread)
			}
			if len(bad) == 0 {
				out.CallCheck = "keine Abweichung · " + scope + "; Nachweis aller Stellen in einem Aufruf: teil=aufrufe"
			} else {
				out.CallCheck = fmt.Sprintf("%d Abweichung(en): %s · %s", len(bad), strings.Join(bad, "; "), scope)
			}
		}
	}
	if part == "" || part == "formulare" {
		opens, openedBy := map[string][]string{}, map[string][]string{} // form name in mod -> other forms
		if err := scanAll(ctx, pool, `SELECT DISTINCT sm.name, sf.name, tm.name, tf.name,
			CASE o.pop_up_type::text WHEN 'float' THEN ' (Popup)' WHEN 'inline' THEN ' (eingebettet)' ELSE '' END
			FROM app.open_form o LEFT JOIN app.field f ON f.id = o.field_id LEFT JOIN app.form_action fa ON fa.id = o.form_action_id
			JOIN app.form sf ON sf.id = COALESCE(f.form_id, fa.form_id) JOIN app.module sm ON sm.id = sf.module_id
			JOIN app.form tf ON tf.id = o.form_id_open JOIN app.module tm ON tm.id = tf.module_id
			WHERE (sm.name = $1 OR tm.name = $1) AND sf.id <> tf.id`, func(s []string) {
			src, dst := s[1], s[3]
			if s[0] != mod {
				src = s[0] + "." + src
			}
			if s[2] != mod {
				dst = s[2] + "." + dst
			}
			if s[0] == mod {
				opens[s[1]] = append(opens[s[1]], dst+s[4])
			}
			if s[2] == mod {
				openedBy[s[3]] = append(openedBy[s[3]], src+s[4])
			}
		}, mod); err != nil {
			return nil, out, err
		}
		fields, err := formFields(ctx, pool, mod)
		if err != nil {
			return nil, out, err
		}
		noWay, events := false, map[string]int{}
		states := map[string]string{}
		if err := scanAll(ctx, pool, `SELECT f.name, count(*)::text FROM app.form_state s JOIN app.form f ON f.id = s.form_id
			JOIN app.module m ON m.id = f.module_id WHERE m.name = $1 GROUP BY 1`, func(s []string) { states[s[0]] = s[1] }, mod); err != nil {
			return nil, out, err
		}
		for _, k := range slices.Sorted(maps.Keys(g.O)) {
			o := g.O[k]
			if o.Mod != mod {
				continue
			}
			found = true
			s := o.Name
			if o.Rel != "" {
				s += " [" + o.Rel + "]"
			}
			if l := fields[o.Name]; l != "" {
				s += " · Felder: " + l
			}
			if len(o.Menus) > 0 {
				m := slices.Clone(o.Menus)
				slices.Sort(m)
				s += " · Menü: " + strings.Join(slices.Compact(m), "; ")
			}
			if len(o.Calls) > 0 {
				var c []string
				for _, e := range o.Calls {
					c = append(c, e.Op+" → "+short(e.To))
					if w := strings.Fields(e.Op); w[0] == "vor" || w[0] == "nach" {
						events[w[1]]++
					}
				}
				slices.Sort(c)
				s += " · " + strings.Join(slices.Compact(c), ", ")
			}
			if len(o.Writes) > 0 {
				ops := map[string][]string{}
				for _, w := range o.Writes {
					if !slices.Contains(ops[w.To], w.Op) {
						ops[w.To] = append(ops[w.To], w.Op)
					}
				}
				var w []string
				for _, rk := range slices.Sorted(maps.Keys(ops)) {
					w = append(w, short(rk)+"("+strings.Join(ops[rk], ",")+")")
				}
				s += " · schreibt: " + strings.Join(w, ", ")
			}
			if n := states[o.Name]; n != "" {
				s += " · Zustandsregeln " + n
			}
			if t := opens[o.Name]; len(t) > 0 {
				s += " · öffnet: " + strings.Join(t, ", ")
			}
			if len(o.Menus) == 0 {
				b := openedBy[o.Name]
				for _, c := range g.callers[k] { // form_open in frontend functions
					if c.To[0] == 'j' && !slices.Contains(b, short(c.To)+" (frontend)") {
						b = append(b, short(c.To)+" (frontend)")
					}
				}
				if len(b) > 0 {
					s += " · kein Menü, geöffnet von: " + strings.Join(b, ", ")
				} else {
					s += " · kein Menü, von keinem Formular geöffnet"
					noWay = true
				}
			}
			if keep(s) {
				out.Formulare = append(out.Formulare, s)
			}
		}
		if part == "formulare" {
			out.Hinweis += fmt.Sprintf("Formularereignisse mit Frontend-Funktion (vor/nach): open %d, save %d, delete %d; beim Speichern laufen zusätzlich die Trigger der beschriebenen Relationen (teil=relationen). ", events["open"], events["save"], events["delete"])
		}
		if noWay && part == "formulare" {
			out.Hinweis += "„von keinem Formular geöffnet“ zählt Schaltflächen, Aktionen und form_open; Start-, Widget- und Anmeldeformular prüft formular_zeigen. "
		}
	}
	if part == "" || part == "menues" {
		menus, err := menuPaths(ctx, pool, mod)
		if err != nil {
			return nil, out, err
		}
		for _, m := range menus {
			found = true
			if keep(m) {
				out.Menues = append(out.Menues, m)
			}
		}
	}
	if part == "" || part == "variablen" {
		for _, k := range slices.Sorted(maps.Keys(g.V)) {
			v := g.V[k]
			if v.Mod != mod {
				continue
			}
			found = true
			s := g.label(k)[len("Variable "+mod+"."):]
			var set, get []string
			for _, c := range g.callers[k] {
				set = append(set, short(c.To)+note(c.Op))
			}
			for _, r := range v.Readers {
				get = append(get, short(r.To)+note(r.Op))
			}
			if len(set) > 0 {
				s += " · gesetzt von: " + strings.Join(sortCompact(set), ", ")
			} else {
				s += " · nie gesetzt (nur Standardwert)"
			}
			if len(get) > 0 {
				s += " · gelesen von: " + strings.Join(sortCompact(get), ", ")
			} else {
				s += " · nie gelesen"
			}
			switch {
			case len(set) == 0 && len(get) == 0:
				flags = append(flags, "Variable "+v.Name+": nie gesetzt und nie gelesen")
			case len(set) == 0:
				flags = append(flags, "Variable "+v.Name+": nie gesetzt")
			case len(get) == 0:
				flags = append(flags, "Variable "+v.Name+": nie gelesen")
			}
			if keep(s) {
				out.Variablen = append(out.Variablen, s)
			}
		}
	}
	if part == "" || part == "sammlungen" {
		for _, k := range slices.Sorted(maps.Keys(g.C)) {
			c := g.C[k]
			if c.Mod != mod {
				continue
			}
			found = true
			s := c.Name
			if c.Rel != "" {
				s += " [" + short(c.Rel) + "]"
			}
			s += " · id " + c.ID
			var get, upd []string
			for _, r := range c.Readers {
				get = append(get, short(r.To)+note(r.Op))
			}
			for _, e := range g.callers[k] {
				upd = append(upd, short(e.To)+" "+strings.TrimSpace(at(e.Line))+note(e.Op))
			}
			if c.Roles == 0 {
				s += " · KEINE Rolle mit Zugriff: wird im Browser nie geladen (www/comps/shared/collection.js 162)"
				flags = append(flags, "Sammlung "+c.Name+": keine Rolle mit Zugriff")
			}
			if len(get) > 0 {
				s += " · gelesen von: " + strings.Join(sortCompact(get), ", ")
			} else {
				s += " · nirgends angezeigt oder gelesen (kein Menü, Feld, Widget, keine Funktion)"
				flags = append(flags, "Sammlung "+c.Name+": nirgends gelesen")
			}
			if len(upd) > 0 {
				s += " · aktualisiert von: " + strings.Join(sortCompact(upd), ", ")
			} else {
				s += " · nie ausdrücklich aktualisiert (nur Login/Neuanmeldung)"
			}
			if w := g.staleWriters(k); len(w) > 0 {
				flags = append(flags, fmt.Sprintf("Sammlung %s: %d Funktion(en) schreiben ihre Relation ohne Aktualisierung", c.Name, len(w)))
				s += fmt.Sprintf(" · %d Funktion(en) schreiben die Relation ohne Aktualisierung: %s", len(w), strings.Join(w[:min(len(w), 6)], ", "))
				if len(w) > 6 {
					s += ", …"
				}
			}
			if keep(s) {
				out.Sammlungen = append(out.Sammlungen, s)
			}
		}
	}
	if part == "" || part == "apis" {
		for _, k := range slices.Sorted(maps.Keys(g.A)) {
			ap := g.A[k]
			if !allApis && ap.Mod != mod {
				continue
			}
			found = true
			s := ap.Name + " [" + ap.Info + "]"
			if allApis {
				s = ap.Mod + "." + s
			}
			if len(ap.Roles) > 0 {
				s += " · Rollen: " + strings.Join(ap.Roles, ", ")
			} else {
				s += " · keine Rolle mit Zugriff: jeder Aufruf endet mit 403 (handler/api/api.go 151)"
				flags = append(flags, "API "+ap.Name+": keine Rolle mit Zugriff (403)")
			}
			var w []string
			for i, e := range ap.Writes {
				w = append(w, e.Op+" "+short(e.To)+" ("+ap.WNote[i]+")")
			}
			if len(w) > 0 {
				s += " · schreibt: " + strings.Join(w, ", ")
			}
			var r, ref []string
			for _, e := range ap.Reads {
				if strings.HasPrefix(e.Op, "GET") {
					r = append(r, short(e.To))
				} else {
					ref = append(ref, short(e.To)+" ("+e.Op[strings.LastIndex(e.Op, "Join"):]+")")
				}
			}
			if len(r) > 0 {
				s += " · GET liest: " + strings.Join(slices.Compact(r), ", ")
			}
			if len(ref) > 0 {
				s += " · POST verweist nur auf vorhandene Datensätze (Lookup über Unique-Index): " + strings.Join(ref, ", ")
			}
			for _, c := range ap.Calls {
				s += " · Spaltenfunktion " + short(c.To)
			}
			if keep(s) {
				out.Apis = append(out.Apis, s)
			}
		}
	}
	if part == "" && !full || part == "uebersetzungen" {
		x, err := d.refs(ctx, a.Instanz)
		if err != nil {
			return nil, out, err
		}
		list, langs, n, err := missingTexts(ctx, pool, x, mod)
		if err != nil {
			return nil, out, err
		}
		found = found || part != "" && len(langs) > 0
		var miss []string
		for _, l := range langs {
			miss = append(miss, fmt.Sprintf("%s fehlt %d", l, n[l]))
		}
		sum := fmt.Sprintf("sprachen: %s (erste = Hauptsprache); Texte, die nicht in allen Sprachen vorliegen: %s", strings.Join(langs, ", "), strings.Join(miss, ", "))
		if part == "" && len(langs) > 0 {
			out.Uebersicht = append(out.Uebersicht, sum+" → teil=uebersetzungen")
		}
		if part != "" {
			out.Hinweis = sum + ". Ohne Übersetzungen des Admins (Admin › Übersetzungen) und ohne Elemente, die in keiner Sprache einen Text haben. " + out.Hinweis
			for _, l := range list {
				if keep(l) {
					out.Texte = append(out.Texte, l)
				}
			}
		}
	}
	if !found {
		var docs int
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM app.doc d WHERE d.module_id = m.id) FROM app.module m WHERE m.name = $1`, mod).Scan(&docs); err == nil {
			if part != "" && a.Suche == "" {
				out.Hinweis = fmt.Sprintf("Das Modul %s hat keine Einträge für teil=%s (vollständig geprüft). ", mod, part) + out.Hinweis
			} else if part != "" || a.Suche != "" {
				out.Hinweis = "Keine Einträge für diesen Teil bzw. diese Suche. " + out.Hinweis
			} else {
				out.Hinweis = fmt.Sprintf("Modul ohne Relationen, Backend-/Frontend-Funktionen, Formulare, Variablen, Sammlungen und APIs; PDF-Dokumente: %d (dokument_zeigen). ", docs) + out.Hinweis
			}
			return nil, out, nil
		}
		if err := checkModule(ctx, pool, mod); err != nil {
			return nil, out, err
		}
		return nil, out, fmt.Errorf("Modul %q nicht lesbar", mod)
	}
	if full {
		empty := true
		for _, l := range []*[]string{&out.Relationen, &out.Attribute, &out.Funktionen, &out.Frontend, &out.Aufrufe, &out.Formulare, &out.Menues, &out.Variablen, &out.Sammlungen, &out.Apis, &out.Texte} {
			empty = empty && len(*l) == 0
		}
		switch {
		case empty && a.Suche != "" && total > 0:
			out.Hinweis = fmt.Sprintf("Keiner der %d Einträge enthält „%s“. ", total, a.Suche) + out.Hinweis
		case empty && part == "uebersetzungen" && a.Suche == "":
			out.Hinweis = "Kein Text fehlt: alle Beschriftungen, Titel, Hilfen und Meldungen des Moduls liegen in allen Modulsprachen vor (vollständig geprüft). " + out.Hinweis
		case empty:
			out.Hinweis = "Keine Einträge für diesen Teil bzw. diese Suche. " + out.Hinweis
		default:
			out.Hinweis += mapLegend[part]
		}
	}
	if part != "" {
		for _, l := range []*[]string{&out.Relationen, &out.Attribute, &out.Funktionen, &out.Frontend, &out.Aufrufe, &out.Formulare, &out.Menues, &out.Variablen, &out.Sammlungen, &out.Apis, &out.Texte} {
			if len(*l) > 0 {
				var note string
				*l, note = pageList(*l, a.Ab, mapListBudget)
				if note != "" {
					out.Hinweis = note + " " + out.Hinweis
				}
			}
		}
	}
	if !full {
		if err := mapOverview(ctx, pool, mod, &out, flags, [11]int{nRel, nTrig, nUniq, nSched, nFront, nTrigFn, nUnused, nPreset, nPolicy, nCrypt, nForeign}); err != nil {
			return nil, out, err
		}
	}
	return nil, out, nil
}

// mapLegend says which properties a list line names, so a missing one reads as "does not have it".
var mapLegend = map[string]string{
	"relationen": "Formular = Formular mit dieser Relation als Basis; kein Formular = höchstens über Beziehungs- oder Listenfelder anderer Formulare. Jede Zeile nennt Unique-Indexe, weitere Indexe mit Methode (gin = Textindex/Volltext; ohne Primärschlüssel und automatische Fremdschlüssel-Indexe), Trigger (BEFORE/AFTER), Vorgaben, Richtlinien, Verschlüsselung und fremde Schreiber vollständig; fehlt eine Angabe, gibt es sie nicht.",
	"formulare":  "Jede Zeile nennt alle Feldarten, geöffnete Formulare mit Öffnungsart („(Popup)“ = schwebendes Fenster, „(eingebettet)“, sonst ganze Seite), Listenoptionen CSV-Export/CSV-Import, Aktionen, Schreibzugriffe und Zustandsregeln; fehlt eine Angabe, gibt es sie nicht. Pflicht/schreibgeschützt = Grundzustand, Zustandsregeln können ihn ändern.",
	"funktionen": "Schreibzugriffe und Aufrufe per EXECUTE fehlen; sonst ist jede Zeile vollständig.",
}

// mapOverview replaces the lists by counts per part and the findings, so the map of a large
// module stays a table of contents (O3); the lists come with teil or suche.
func mapOverview(ctx context.Context, pool *pgxpool.Pool, mod string, out *MapOut, flags []string, n [11]int) error {
	var docs, bars, articles, menus, attrs int
	var attrNote string
	var start *string
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM app.doc WHERE module_id = m.id), (SELECT count(*) FROM app.search_bar WHERE module_id = m.id),
		(SELECT count(*) FROM app.article WHERE module_id = m.id),
		(SELECT count(*) FROM app.menu mu JOIN app.menu_tab t ON t.id = mu.menu_tab_id WHERE t.module_id = m.id),
		(SELECT f.name FROM app.form f WHERE f.id = m.form_id), at.n, at.t
		FROM app.module m, LATERAL (SELECT count(*) AS n, ' (' || count(*) FILTER (WHERE NOT a.nullable AND a.def = '') || ' Pflicht ohne Standard, '
			|| count(*) FILTER (WHERE a.relationship_id IS NOT NULL) || ' Beziehungen, ' || count(*) FILTER (WHERE a.content::text = 'files') || ' Dateien, '
			|| count(*) FILTER (WHERE a.encrypted) || ' verschlüsselt)' AS t
			FROM app.attribute a JOIN app.relation r ON r.id = a.relation_id WHERE r.module_id = m.id AND a.name <> 'id') at
		WHERE m.name = $1`, mod).Scan(&docs, &bars, &articles, &menus, &start, &attrs, &attrNote); err != nil {
		return err
	}
	var byRole []string // start forms per role: the first position whose role the user has wins, else the default (REI3 www/comps/shared/access.js 46-50)
	if err := scanAll(ctx, pool, `SELECT ro.name || ' → ' || f.name FROM app.module_start_form sf JOIN app.module m ON m.id = sf.module_id
		JOIN app.role ro ON ro.id = sf.role_id JOIN app.form f ON f.id = sf.form_id WHERE m.name = $1 ORDER BY sf.position`,
		func(s []string) { byRole = append(byRole, s[0]) }, mod); err != nil {
		return err
	}
	switch {
	case start != nil && len(byRole) > 0:
		out.Uebersicht = append(out.Uebersicht, "startformular: "+*start+" (Standard); je Rolle, erste passende gilt: "+strings.Join(byRole, ", "))
	case start != nil:
		out.Uebersicht = append(out.Uebersicht, "startformular: "+*start+" (keine rollenabhängigen Startformulare)")
	case len(byRole) > 0:
		out.Uebersicht = append(out.Uebersicht, "startformular: je Rolle, erste passende gilt: "+strings.Join(byRole, ", "))
	}
	var none []string // parts without entries, so their absence is visible
	callers := map[string]bool{}
	for _, e := range out.Eingehend {
		_, from, _ := strings.Cut(e, " ← ")
		for _, m := range strings.Split(from, ", ") {
			callers[m] = true
		}
	}
	line := func(name string, cnt int, detail string) {
		switch {
		case cnt > 0:
			out.Uebersicht = append(out.Uebersicht, fmt.Sprintf("%s: %d%s", name, cnt, detail))
		case name != "aufgerufen aus Modulen":
			none = append(none, name)
		}
	}
	line("relationen", n[0], fmt.Sprintf(" (%d mit Trigger, %d mit Unique-Index, %d mit Vorgaben, %d mit Richtlinien, %d verschlüsselt, %d von anderen Modulen beschrieben) → teil=relationen", n[1], n[2], n[7], n[8], n[9], n[10]))
	line("attribute", attrs, attrNote+" → teil=attribute")
	line("funktionen", len(out.Funktionen), fmt.Sprintf(" (%d mit Zeitplan, %d Frontend-Aufruf, %d Trigger, %d ohne Aufrufer im Modell) → teil=funktionen", n[3], n[4], n[5], n[6]))
	line("aufgerufen aus Modulen", len(callers), ": "+strings.Join(slices.Sorted(maps.Keys(callers)), ", "))
	line("frontendFunktionen", len(out.Frontend), " → teil=frontend")
	line("formulare", len(out.Formulare), " (mit Menüs, Ereignissen, Schaltflächen, Schreibzugriffen, Zustandsregeln, geöffneten Formularen) → teil=formulare, Details formular_zeigen")
	line("variablen", len(out.Variablen), " → teil=variablen")
	line("sammlungen", len(out.Sammlungen), " → teil=sammlungen")
	line("apis", len(out.Apis), " → teil=apis")
	line("menueeintraege", menus, " → teil=menues (Pfad, Formular, Rollen)")
	var barNames []string
	if bars > 0 {
		if err := scanAll(ctx, pool, `SELECT b.name FROM app.search_bar b JOIN app.module m ON m.id = b.module_id WHERE m.name = $1 ORDER BY 1`,
			func(s []string) { barNames = append(barNames, s[0]) }, mod); err != nil {
			return err
		}
	}
	line("suchleisten", bars, ": "+strings.Join(barNames, ", ")+" → abfrage_zeigen formular=<name>, rollenmatrix")
	line("pdfDokumente", docs, " → dokument_zeigen")
	line("hilfeartikel", articles, " → hilfe_zeigen")
	extras, err := moduleExtras(ctx, pool, mod)
	if err != nil {
		return err
	}
	for _, k := range []string{"clientEreignisse", "widgets", "anmeldeformulare"} {
		line(k, len(extras[k]), ": "+strings.Join(extras[k], "; "))
	}
	if len(none) > 0 {
		out.Uebersicht = append(out.Uebersicht, "ohne: "+strings.Join(none, ", "))
	}
	if out.CallCheck != "" {
		out.Auffaellig = append(out.Auffaellig, "callBackendPruefung: "+out.CallCheck)
	}
	out.Auffaellig = append(out.Auffaellig, flags...)
	out.Relationen, out.Funktionen, out.Eingehend, out.Frontend, out.CallCheck = nil, nil, nil, nil, ""
	out.Formulare, out.Menues, out.Variablen, out.Sammlungen, out.Apis = nil, nil, nil, nil, nil
	out.Hinweis += "Übersicht ohne teil/suche: Listen mit teil, einzelne Einträge mit suche."
	return nil
}

func (d *Deps) callPath(ctx context.Context, _ *mcp.CallToolRequest, a PathArgs) (*mcp.CallToolResult, PathOut, error) {
	out := PathOut{Instanz: a.Instanz,
		Hinweis: "Z.n = Zeile im Code der aufrufenden Funktion; " +
			"bei Triggern läuft die Funktion in derselben Transaktion (verzögert: beim COMMIT)."}
	g, err := d.graph(ctx, a.Instanz)
	if err != nil {
		return nil, out, err
	}
	from, err := g.key(a.Von)
	if err != nil {
		return nil, out, err
	}
	to := ""
	if a.Nach != "" {
		if to, err = g.key(a.Nach); err != nil {
			return nil, out, err
		}
	}
	depth := a.Tiefe
	if depth < 1 || depth > 8 {
		depth = 5
	}
	back := strings.HasPrefix(strings.ToLower(a.Richtung), "r")

	var b strings.Builder
	lines := 0
	const maxLines = 120
	fmt.Fprintln(&b, g.label(from))
	// reaches reports whether 'to' is reachable from k within n steps (for pruning when a target is given).
	var reaches func(k, op string, n int, seen map[string]bool) bool
	reaches = func(k, op string, n int, seen map[string]bool) bool {
		if k == to {
			return true
		}
		if n == 0 || seen[k] {
			return false
		}
		seen[k] = true
		defer delete(seen, k)
		for _, s := range g.next(k, op, back) {
			if reaches(s[1], s[2], n-1, seen) {
				return true
			}
		}
		return false
	}
	var walk func(k, op, ind string, n int, path map[string]bool)
	walk = func(k, op, ind string, n int, path map[string]bool) {
		if n == 0 {
			return
		}
		for _, s := range g.next(k, op, back) {
			if to != "" && !reaches(s[1], s[2], n-1, map[string]bool{}) {
				continue
			}
			if lines >= maxLines {
				return
			}
			lines++
			if path[s[1]] {
				fmt.Fprintf(&b, "%s└ %s (Kreis)\n", ind, s[0])
				continue
			}
			fmt.Fprintf(&b, "%s└ %s\n", ind, s[0])
			path[s[1]] = true
			walk(s[1], s[2], ind+"  ", n-1, path)
			delete(path, s[1])
		}
	}
	walk(from, "", "", depth, map[string]bool{from: true})
	switch {
	case lines == 0 && to != "":
		fmt.Fprintf(&b, "(kein Weg nach %s in %d Schritten)\n", g.label(to), depth)
	case lines == 0:
		fmt.Fprintln(&b, "(keine weiteren Schritte)")
	case lines >= maxLines:
		fmt.Fprintf(&b, "… gekürzt nach %d Zeilen; mit nach, tiefe oder einem genaueren Startpunkt eingrenzen\n", maxLines)
	}
	out.Baum = b.String()
	return nil, out, nil
}

// instanceMap lists all modules with title, release, size and the modules they use or are used by
// (from calls and writes across module borders), so no module name has to be guessed (O3).
func instanceMap(ctx context.Context, pool *pgxpool.Pool, g *appGraph, hidden map[string]bool, out *MapOut) error {
	type mInfo struct {
		title, release, parent string
		n                      [4]int // relations, functions, frontend functions, forms
		uses, declared         map[string]bool
	}
	mods := map[string]*mInfo{}
	info := func(m string) *mInfo {
		if mods[m] == nil {
			mods[m] = &mInfo{uses: map[string]bool{}, declared: map[string]bool{}}
		}
		return mods[m]
	}
	if err := scanAll(ctx, pool, `
		SELECT m.name, COALESCE(p.name, ''), CASE WHEN m.release_build = 0 THEN 'nie veröffentlicht' ELSE m.release_build::text || COALESCE(' vom ' || to_char(to_timestamp(NULLIF(m.release_date, 0)), 'YYYY-MM-DD'), '') END,
			COALESCE((SELECT c.value FROM app.caption c WHERE c.module_id = m.id AND c.content = 'moduleTitle'
				ORDER BY c.language_code <> 'de_de', c.language_code <> 'en_us', c.language_code LIMIT 1), '')
		FROM app.module m LEFT JOIN app.module p ON p.id = m.parent_id`, func(s []string) {
		mi := info(s[0])
		mi.parent, mi.release, mi.title = s[1], s[2], s[3]
	}); err != nil {
		return err
	}
	// Declared dependencies (Builder › Anwendung › Abhängigkeiten); they decide the import order (transfer_import.go 749-760).
	if err := scanAll(ctx, pool, `SELECT m.name, o.name FROM app.module_depends d JOIN app.module m ON m.id = d.module_id
		JOIN app.module o ON o.id = d.module_id_on`, func(s []string) { info(s[0]).declared[s[1]] = true }); err != nil {
		return err
	}
	use := func(from, to string) { // to = node key like "f:modul.name"
		if i := strings.IndexByte(to, '.'); i > 2 && to[2:i] != from {
			info(from).uses[to[2:i]] = true
		}
	}
	for _, r := range g.R {
		info(r.Mod).n[0]++
	}
	// Relationship attributes and role inheritance across modules also need the other module.
	if err := scanAll(ctx, pool, `
		SELECT rm.name, tm.name FROM app.attribute a JOIN app.relation r ON r.id = a.relation_id JOIN app.module rm ON rm.id = r.module_id
		JOIN app.relation t ON t.id = a.relationship_id JOIN app.module tm ON tm.id = t.module_id WHERE rm.id <> tm.id
		UNION SELECT pm.name, cm.name FROM app.role_child rc JOIN app.role p ON p.id = rc.role_id JOIN app.module pm ON pm.id = p.module_id
		JOIN app.role c ON c.id = rc.role_id_child JOIN app.module cm ON cm.id = c.module_id WHERE pm.id <> cm.id`,
		func(s []string) { info(s[0]).uses[s[1]] = true }); err != nil {
		return err
	}
	for _, f := range g.F {
		info(f.Mod).n[1]++
		for _, e := range append(slices.Clone(f.Calls), f.Writes...) {
			use(f.Mod, e.To)
		}
	}
	for _, j := range g.J {
		info(j.Mod).n[2]++
		for _, e := range j.Calls {
			use(j.Mod, e.To)
		}
	}
	for _, o := range g.O {
		info(o.Mod).n[3]++
	}
	sizes, err := schemaSizes(ctx, pool)
	if err != nil {
		return err
	}
	usedBy := map[string][]string{}
	for m, mi := range mods {
		for u := range mi.uses {
			usedBy[u] = append(usedBy[u], m)
		}
	}
	for _, m := range slices.Sorted(maps.Keys(mods)) {
		mi := mods[m]
		s := m
		if mi.title != "" {
			s += " – " + mi.title
		}
		if mi.release != "" {
			s += " [Stand " + mi.release + "]"
		}
		if hidden[m] {
			s += " · ausgeblendet"
		}
		if mi.parent != "" {
			s += " · Teil von " + mi.parent
		}
		if mi.n == [4]int{} {
			s += " · Sammelmodul ohne eigene Objekte"
		} else {
			s += fmt.Sprintf(" · %d Relationen, %d Funktionen, %d Frontend-Funktionen, %d Formulare", mi.n[0], mi.n[1], mi.n[2], mi.n[3]) + ", " + fmtBytes(sizes[m])
		}
		if len(mi.uses) > 0 {
			s += " · nutzt: " + strings.Join(slices.Sorted(maps.Keys(mi.uses)), ", ")
		}
		var undeclared []string
		for u := range mi.uses {
			if !mi.declared[u] {
				undeclared = append(undeclared, u)
			}
		}
		if len(undeclared) > 0 {
			slices.Sort(undeclared)
			s += " · nutzt ohne erklärte Abhängigkeit: " + strings.Join(undeclared, ", ")
		}
		if u := usedBy[m]; len(u) > 0 {
			slices.Sort(u)
			s += " · genutzt von: " + strings.Join(u, ", ")
		}
		out.Module = append(out.Module, s)
	}
	var logins []string
	if err := scanAll(ctx, pool, `SELECT m.name || '.' || l.name || ' → ' || f.name FROM app.login_form l JOIN app.module m ON m.id = l.module_id
		JOIN app.form f ON f.id = l.form_id ORDER BY 1`, func(s []string) { logins = append(logins, s[0]) }); err != nil {
		return err
	}
	if len(logins) == 0 {
		logins = []string{"in keinem Modul"}
	}
	out.Hinweis += "Anmeldeformulare: " + strings.Join(logins, ", ") + ". "
	out.Hinweis += "Alle Module der Instanz; nutzt/genutzt von aus Aufrufen, Schreibzugriffen, Beziehungsattributen und Rollenvererbung über Modulgrenzen (ohne reine Lese-Joins in Abfragen). " +
		"„ohne erklärte Abhängigkeit“: im Builder nicht als Abhängigkeit eingetragen; erklärte Abhängigkeiten bestimmen die Importreihenfolge. Landkarte eines Moduls mit modul."
	return nil
}

// mapListBudget keeps one page of a teil list below the output limit (outputLimit) with room for the header.
var mapListBudget = 15000

var reEntryName = regexp.MustCompile(`^[^\s(·\[]+`)

// pageList returns the entries from the first one whose name is >= from (case-insensitive) up to the budget,
// and a note with the next start name when entries remain. Lists are sorted by name.
// menuPaths lists every menu entry of a module as "Reiter › Gruppe › Eintrag → Formular (Rollen …)",
// entries without a form included (groups), in the order of the Builder (REI3 schema/menuTab/menuTab.go 133).
func menuPaths(ctx context.Context, pool *pgxpool.Pool, mod string) ([]string, error) {
	type entry struct{ parent, title, rest string }
	byID := map[string]*entry{}
	var order []string
	err := scanAll(ctx, pool, `
		SELECT mn.id::text, COALESCE(mn.parent_id::text, ''),
			COALESCE((SELECT c.value FROM app.caption c WHERE c.menu_tab_id = mt.id AND c.content::text = 'menuTabTitle' ORDER BY c.language_code LIMIT 1),
				'Reiter ' || (mt.position + 1)),
			COALESCE((SELECT c.value FROM app.caption c WHERE c.menu_id = mn.id AND c.content::text = 'menuTitle' ORDER BY c.language_code LIMIT 1),
				'[' || left(mn.id::text, 8) || ']'),
			COALESCE(' → ' || fm.name || '.' || f.name, ' (Gruppe ohne Formular)')
				|| COALESCE(' (Rollen ' || (SELECT string_agg(DISTINCT ro.name, ', ') FROM app.role_access ra JOIN app.role ro ON ro.id = ra.role_id
					WHERE ra.menu_id = mn.id AND ra.access > 0) || ')', ' (keine Rolle)')
		FROM app.menu mn JOIN app.menu_tab mt ON mt.id = mn.menu_tab_id JOIN app.module m ON m.id = mt.module_id
		LEFT JOIN app.form f ON f.id = mn.form_id LEFT JOIN app.module fm ON fm.id = f.module_id
		WHERE m.name = $1 ORDER BY mt.position, mn.position`,
		func(s []string) {
			byID[s[0]] = &entry{parent: s[1], title: s[3], rest: s[4]}
			if s[1] == "" {
				byID[s[0]].parent = "tab:" + s[2]
			}
			order = append(order, s[0])
		}, mod)
	if err != nil {
		return nil, err
	}
	path := func(id string) string {
		var p []string
		for e := byID[id]; e != nil; e = byID[e.parent] {
			p = append([]string{e.title}, p...)
			if tab, ok := strings.CutPrefix(e.parent, "tab:"); ok {
				p = append([]string{tab}, p...)
				break
			}
		}
		return strings.Join(p, " › ")
	}
	// Depth-first in Builder order: children follow their parent.
	kids := map[string][]string{}
	var roots []string
	for _, id := range order {
		if e := byID[id]; byID[e.parent] != nil {
			kids[e.parent] = append(kids[e.parent], id)
		} else {
			roots = append(roots, id)
		}
	}
	var res []string
	var walk func(id string)
	walk = func(id string) {
		res = append(res, path(id)+byID[id].rest)
		for _, k := range kids[id] {
			walk(k)
		}
	}
	for _, id := range roots {
		walk(id)
	}
	return res, nil
}

// uncalledNote marks a backend function that nothing in the model refers to.
const (
	uncalledNote = "ohne Aufrufer im Modell"
	uncalledHint = "„ohne Aufrufer im Modell“: kein Verweis von Funktion, Trigger, Zeitplan, Frontend, Richtlinie oder anderem Modell-Element. " +
		"Steht der Name in anderem Code, nennt die Zeile die Fundstelle: „direkt aufgerufen“ = Aufruf ohne REI3-Platzhalter (REI3 kennt die Abhängigkeit nicht), „nur als Text“ = vermutlich dynamischer Aufruf (EXECUTE, Registrierung per Name). "
)

// uncalledFunctions marks the backend functions of a module that no other model element refers
// to: every foreign key and code reference counts (other functions via pg_function_depends,
// frontend call_backend, policies, client events …), and so do own schedules and triggers. A function
// whose name only appears as text in other code gets the dynamic-call note instead (EXECUTE,
// registration by name as in lsw_workflow).
func (d *Deps) uncalledFunctions(ctx context.Context, pool *pgxpool.Pool, g *appGraph, inst, mod string) (map[string]string, error) {
	x, err := d.refs(ctx, inst)
	if err != nil {
		return nil, err
	}
	res := map[string]string{}
	err = scanAll(ctx, pool, `SELECT f.id::text, f.name FROM app.pg_function f JOIN app.module m ON m.id = f.module_id WHERE m.name = $1`,
		func(s []string) {
			id, name := s[0], s[1]
			if x.children[id]["pg_function_schedule"] > 0 || x.children[id]["pg_trigger"] > 0 {
				return
			}
			for _, e := range x.in[id] {
				if e.from != id {
					return
				}
			}
			res[name] = uncalledNote
			if calls, text := nameInCode(g, mod, name); len(calls) > 0 {
				res[name] += ", direkt aufgerufen ohne REI3-Platzhalter von " + strings.Join(calls, ", ")
			} else if len(text) > 0 {
				res[name] += ", Name nur als Text im Code von " + strings.Join(text, ", ") + " (vermutlich dynamischer Aufruf)"
			}
		}, mod)
	return res, err
}

// nameInCode lists other backend functions (at most 3 each) whose code calls the function by
// name (name followed by "(") or only mentions it as a word. A mention counts when it is qualified
// with the module (mod.name) or stands unqualified in a function of the same module.
func nameInCode(g *appGraph, mod, name string) (calls, text []string) {
	re := regexp.MustCompile(`(?i)(?:\b(\w+)\s*\.\s*)?\b` + regexp.QuoteMeta(name) + `\b(\s*\()?`)
	for _, k := range slices.Sorted(maps.Keys(g.F)) {
		f := g.F[k]
		if f.Mod == mod && f.Name == name || !strings.Contains(strings.ToLower(f.body), strings.ToLower(name)) {
			continue
		}
		isCall, isText := false, false
		for _, m := range re.FindAllStringSubmatch(f.body, -1) {
			if schema := strings.ToLower(m[1]); schema != mod && (schema != "" || f.Mod != mod) {
				continue
			}
			isCall, isText = isCall || m[2] != "", true
		}
		switch {
		case isCall && len(calls) < 3:
			calls = append(calls, f.Mod+"."+f.Name)
		case isText && !isCall && len(text) < 3:
			text = append(text, f.Mod+"."+f.Name)
		}
	}
	return calls, text
}

// searchAllModules runs the map of every module with the same teil/suche and merges the lines
// as modul.name, so one call answers "where in the instance is …".
func (d *Deps) searchAllModules(ctx context.Context, pool *pgxpool.Pool, a MapArgs, out *MapOut) error {
	var mods []string
	if err := scanAll(ctx, pool, `SELECT name FROM app.module ORDER BY name`, func(s []string) { mods = append(mods, s[0]) }); err != nil {
		return err
	}
	lists := func(o *MapOut) []*[]string {
		return []*[]string{&o.Relationen, &o.Attribute, &o.Funktionen, &o.Frontend, &o.Aufrufe, &o.Formulare, &o.Menues, &o.Variablen, &o.Sammlungen, &o.Apis, &o.Texte}
	}
	dst := lists(out)
	for _, m := range mods {
		sub := a
		sub.Modul, sub.Ab = m, ""
		_, o, err := d.moduleMap(ctx, nil, sub)
		if err != nil {
			continue // modules without own objects
		}
		for i, l := range lists(&o) {
			for _, e := range *l {
				*dst[i] = append(*dst[i], m+"."+e)
			}
		}
	}
	n := 0
	for _, l := range dst {
		if len(*l) == 0 {
			continue
		}
		n += len(*l)
		var note string
		if *l, note = pageList(*l, a.Ab, mapListBudget); note != "" {
			out.Hinweis += note + " "
		}
	}
	if n == 0 {
		out.Hinweis += "Kein Treffer in einem Modul. "
	}
	out.Hinweis += "Suche über alle Module: Einträge als modul.name; Details mit modul=…"
	return nil
}

func pageList(list []string, from string, budget int) ([]string, string) {
	start := 0
	if from != "" {
		f := strings.ToLower(from)
		start = len(list)
		for i, l := range list {
			if strings.ToLower(reEntryName.FindString(l)) >= f {
				start = i
				break
			}
		}
	}
	end, size := start, 0
	for end < len(list) && (end == start || size+len(list[end])+6 <= budget) {
		size += len(list[end]) + 6
		end++
	}
	if start == 0 && end == len(list) {
		return list, ""
	}
	note := fmt.Sprintf("Einträge %d–%d von %d.", start+1, end, len(list))
	if end < len(list) {
		note += " Weiter mit ab=" + reEntryName.FindString(list[end]) + "."
	}
	if start >= len(list) {
		note = fmt.Sprintf("Kein Eintrag ab %q (%d Einträge).", from, len(list))
	}
	return list[start:end], note
}
