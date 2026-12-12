package tools

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// formular_zeigen: a form as REI3 renders it – field tree with attributes, the field state per role
// (www/comps/field.js 938-968: state 'default' on a data field becomes 'readonly' without write access and
// 'required' with write access on a NOT NULL attribute), readable state rules (form states), events, actions,
// buttons and the frontend/backend chain from the application graph, and which roles reach the form via menus.

type FormArgs struct {
	Target
	Modul    string `json:"modul" jsonschema:"Modulname, z. B. lsw_tickets"`
	Formular string `json:"formular" jsonschema:"Name des Formulars"`
	Teil     string `json:"teil,omitempty" jsonschema:"Nur einen Teil: felder, zustaende, ausloeser (Standard: alles, lange Teile gekürzt)"`
	Suche    string `json:"suche,omitempty" jsonschema:"Nur Feldzeilen und Zustandsregeln, die diesen Text enthalten (z. B. ein Attributname)"`
	Rolle    string `json:"rolle,omitempty" jsonschema:"Nur für diese Rolle (modul.rolle oder rolle) den Feldzustand zeigen; Standard: alle Rollen, die das Formular über ein Menü erreichen"`
}

type FormOut struct {
	Instanz    string   `json:"instanz"`
	Formular   string   `json:"formular"`
	Gefunden   bool     `json:"gefunden"`
	Relation   string   `json:"relation,omitempty"`
	Optionen   string   `json:"optionen,omitempty"`
	Erreichbar []string `json:"erreichbarUeber,omitempty"` // menus and roles
	Felder     string   `json:"felder,omitempty"`
	Zustaende  []string `json:"zustandsregeln,omitempty"`
	Ausloeser  []string `json:"ausloeser,omitempty"` // events, actions, buttons, field changes -> frontend function -> backend
	Oeffnet    []string `json:"oeffnet,omitempty"`
	Schreibt   []string `json:"schreibt,omitempty"` // save/delete/list CSV import/bulk per join; triggers via aufrufweg
	Auffaellig []string `json:"auffaellig,omitempty"`
	Aehnlich   []string `json:"aehnlich,omitempty"`
	Hinweis    string   `json:"hinweis"`
}

const formDesc = `Ein Formular: Feldbaum mit Attributen, wirksamer Feldzustand je Rolle (verborgen/schreibgeschützt/Pflicht), Zustandsregeln, ` +
	`Ereignisse/Aktionen/Schaltflächen mit der Kette Frontend-Funktion → call_backend → Backend-Funktion, Schreibwege (Speichern, Löschen, CSV-Import), geöffnete Formulare, Menüs und Rollen. ` +
	`auffaellig nennt belegbare Brüche. Große Formulare mit teil oder suche eingrenzen.`

func (d *Deps) AddForm(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "formular_zeigen", Title: "Formular zeigen", Description: formDesc,
		InputSchema: inputSchema[FormArgs](map[string][]string{"teil": {"felder", "zustaende", "ausloeser"}}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "formular_zeigen", d.form))
}

type fField struct {
	id, parent, tab, content, state, label string
	detail                                 string // special field configuration, shown in the tree only
	pos                                    int
	attr, attrRel, relID                   string // attribute id, "modul.relation.attribut", relation id
	notNull                                bool
	def, regex                             string
}

func (d *Deps) form(ctx context.Context, _ *mcp.CallToolRequest, a FormArgs) (*mcp.CallToolResult, FormOut, error) {
	out := FormOut{Instanz: a.Instanz, Formular: a.Modul + "." + a.Formular,
		Hinweis: "Feldzustand je Rolle aus Rechten (ohne Richtlinien und Join-Optionen); Zustandsregeln überschreiben ihn zur Laufzeit. Details zu Funktionen mit frontend_funktion_zeigen/funktion_zeigen, Wege mit aufrufweg von=formular:modul.formular."}
	pool, _, err := d.Ready(ctx, a.Instanz, "review")
	if err != nil {
		return nil, out, err
	}
	var formID, rel, relID string
	if err := scanAll(ctx, pool, `
		SELECT f.id::text, COALESCE(rm.name || '.' || r.name, ''), COALESCE(r.id::text, '')
		FROM app.form f JOIN app.module m ON m.id = f.module_id
		LEFT JOIN app.query q ON q.form_id = f.id LEFT JOIN app.relation r ON r.id = q.relation_id LEFT JOIN app.module rm ON rm.id = r.module_id
		WHERE m.name = $1 AND f.name = $2`, func(s []string) { formID, rel, relID = s[0], s[1], s[2] }, a.Modul, a.Formular); err != nil {
		return nil, out, err
	}
	if formID == "" {
		err := scanAll(ctx, pool, `SELECT m.name || '.' || f.name FROM app.form f JOIN app.module m ON m.id = f.module_id
			WHERE f.name ILIKE '%' || $1 || '%' ORDER BY 1 LIMIT 15`, func(s []string) { out.Aehnlich = append(out.Aehnlich, s[0]) }, a.Formular)
		return nil, out, err
	}
	out.Gefunden, out.Relation = true, rel
	beforeInsert := ""
	if g, err := d.graph(ctx, a.Instanz); err == nil {
		if r := g.R["r:"+rel]; r != nil {
			for _, t := range r.Trigs {
				if strings.HasPrefix(t.Label, "BEFORE") && slices.Contains(t.Ops, "INSERT") {
					beforeInsert += " " + t.ID + "→" + t.Func[2:]
				}
			}
		}
	}
	if beforeInsert != "" {
		beforeInsert = " (vorhanden:" + beforeInsert + " – Code prüfen)"
	}

	// Fields.
	fields := map[string]*fField{}
	if err := scanAll(ctx, pool, `
		SELECT f.id::text, COALESCE(f.parent_id::text, ''), COALESCE(f.tab_id::text, ''), f.content::text, f.state::text, f.position::text,
			COALESCE(fd.attribute_id::text, ''), COALESCE(am.name || '.' || ar.name || '.' || at.name, ''), COALESCE(NOT at.nullable, false)::text, COALESCE(ar.id::text, ''),
			COALESCE(NULLIF(fd.def, ''), at.def, ''), COALESCE(fd.regex_check, ''),
			COALESCE(CASE f.content::text
				WHEN 'list' THEN 'Liste ' || left(f.id::text, 8) || COALESCE(' ' || lr.name, '')
					|| COALESCE(' [' || NULLIF(concat_ws(', ',
						CASE WHEN fl.layout::text = 'cards' THEN 'Kacheln' END,
						CASE WHEN fl.csv_import THEN 'CSV-Import' END,
						CASE WHEN fl.csv_export THEN 'CSV-Export' END,
						CASE WHEN fl.auto_renew IS NOT NULL THEN 'aktualisiert alle ' || fl.auto_renew || ' s' END,
						CASE WHEN fl.result_limit > 0 THEN 'Limit ' || fl.result_limit END,
						(SELECT 'Massenbearbeitung' FROM app.open_form o WHERE o.field_id = f.id AND o.context = 'bulk' LIMIT 1),
						(SELECT count(*) || ' Filtersätze' FROM app.query_choice qc WHERE qc.query_id = lq.id HAVING count(*) > 0)), '') || ']', '')
				WHEN 'button' THEN 'Schaltfläche'
				WHEN 'variable' THEN 'Variable ' || COALESCE(v.name, '?')
				ELSE initcap(f.content::text) END, '')
		FROM app.field f
		LEFT JOIN app.field_data fd ON fd.field_id = f.id LEFT JOIN app.attribute at ON at.id = fd.attribute_id
		LEFT JOIN app.relation ar ON ar.id = at.relation_id LEFT JOIN app.module am ON am.id = ar.module_id
		LEFT JOIN app.query lq ON lq.field_id = f.id LEFT JOIN app.relation lr ON lr.id = lq.relation_id
		LEFT JOIN app.field_list fl ON fl.field_id = f.id
		LEFT JOIN app.field_variable fv ON fv.field_id = f.id LEFT JOIN app.variable v ON v.id = fv.variable_id
		WHERE f.form_id = $1::uuid`,
		func(s []string) {
			p, _ := strconv.Atoi(s[5])
			ff := &fField{id: s[0], parent: s[1], tab: s[2], content: s[3], state: s[4], pos: p, attr: s[6], attrRel: s[7], notNull: s[8] == "true", relID: s[9], def: s[10], regex: s[11], label: s[12]}
			if ff.attrRel != "" {
				ff.label = strings.TrimPrefix(ff.attrRel, a.Modul+".")
			}
			fields[ff.id] = ff
		}, formID); err != nil {
		return nil, out, err
	}
	special, specialIssues, err := specialFields(ctx, pool, formID)
	if err != nil {
		return nil, out, err
	}
	for id, l := range special {
		if f := fields[id]; f != nil {
			f.label, f.detail, _ = strings.Cut(l, " [")
			f.detail = strings.TrimSuffix(f.detail, "]")
		}
	}
	out.Auffaellig = append(out.Auffaellig, specialIssues...)
	relDetails, err := relFieldDetails(ctx, pool, formID)
	if err != nil {
		return nil, out, err
	}
	for id, dt := range relDetails {
		if f := fields[id]; f != nil {
			f.detail = dt
		}
	}
	// Form options: fixed record via preset, no data actions, record title, focus field.
	if err := scanAll(ctx, pool, `
		SELECT concat_ws('; ',
			CASE WHEN f.preset_id_open IS NOT NULL THEN 'öffnet immer den Vorgabedatensatz ' || COALESCE(pm.name || '.' || pr.name || ' „' || p.name || '“', '?') END,
			CASE WHEN f.no_data_actions THEN 'ohne Datenaktionen (kein Neu/Speichern/Löschen in der Leiste)' END,
			CASE WHEN f.record_title THEN 'Datensatztitel im Kopf' END)
		FROM app.form f LEFT JOIN app.preset p ON p.id = f.preset_id_open
		LEFT JOIN app.relation pr ON pr.id = p.relation_id LEFT JOIN app.module pm ON pm.id = pr.module_id
		WHERE f.id = $1::uuid`, func(s []string) { out.Optionen = s[0] }, formID); err != nil {
		return nil, out, err
	}
	tabs := map[string]string{} // tab id -> "Tab n"
	tabsOf := map[string][]string{}
	if err := scanAll(ctx, pool, `SELECT t.id::text, t.field_id::text, t.position::text, t.state::text FROM app.tab t
		JOIN app.field f ON f.id = t.field_id WHERE f.form_id = $1::uuid ORDER BY t.position`,
		func(s []string) {
			n, _ := strconv.Atoi(s[2])
			l := fmt.Sprintf("Tab %d", n+1)
			if s[3] != "default" {
				l += " [" + stateDE(s[3]) + "]"
			}
			tabs[s[0]] = l
			tabsOf[s[1]] = append(tabsOf[s[1]], s[0])
		}, formID); err != nil {
		return nil, out, err
	}

	// Roles reaching the form via menus, and their effective access (own role, children recursively, all everyone roles).
	roles := map[string]*fRole{}
	if err := scanAll(ctx, pool, effAccessSQL, func(s []string) {
		r := roles[s[0]]
		if r == nil {
			r = &fRole{name: s[1], attr: map[string]int{}, rels: map[string]int{}}
			roles[s[0]] = r
		}
		v, _ := strconv.Atoi(s[4])
		switch s[2] {
		case "menu":
			r.menu = max(r.menu, v)
		case "rel":
			r.rels[s[3]] = max(r.rels[s[3]], v)
		case "attr":
			r.attr[s[3]] = max(r.attr[s[3]], v)
		}
	}, formID, append(relIDs(fields), relID), attrIDs(fields)); err != nil {
		return nil, out, err
	}
	var menus []string
	if err := scanAll(ctx, pool, `SELECT id::text FROM app.menu WHERE form_id = $1::uuid`,
		func(s []string) { menus = append(menus, s[0]) }, formID); err != nil {
		return nil, out, err
	}
	var reach []string
	want := strings.ToLower(a.Rolle)
	for _, id := range slices.Sorted(maps.Keys(roles)) {
		r := roles[id]
		keep := r.menu >= 1
		if want != "" {
			keep = r.name == want || strings.HasSuffix(r.name, "."+want)
		}
		if !keep {
			delete(roles, id)
			continue
		}
		if relID == "" { // form without base relation (e.g. a list form): rights of its lists in rollenmatrix
			reach = append(reach, r.name)
		} else {
			reach = append(reach, fmt.Sprintf("%s (Relation %s)", r.name, accessDE(r.rels[relID])))
		}
		if r.rels[relID] < 1 && relID != "" {
			out.Auffaellig = append(out.Auffaellig, fmt.Sprintf("Rolle %s erreicht das Formular über ein Menü, hat aber kein Leserecht auf %s", r.name, rel))
		}
	}
	if len(menus) > 0 {
		out.Erreichbar = append(out.Erreichbar, "Menü vorhanden ("+fmt.Sprint(len(menus))+" Eintrag/Einträge)")
	}
	// Other entries: start form of the module or per role, widgets, login forms, other forms opening it.
	other := 0
	if err := scanAll(ctx, pool, `
		SELECT 'Startformular des Moduls ' || m.name FROM app.module m WHERE m.form_id = $1::uuid
		UNION ALL SELECT 'Startformular für Rolle ' || rm.name || '.' || ro.name || ' (Position ' || sf.position || ')'
		FROM app.module_start_form sf JOIN app.role ro ON ro.id = sf.role_id JOIN app.module rm ON rm.id = ro.module_id WHERE sf.form_id = $1::uuid
		UNION ALL SELECT 'Widget ' || wm.name || '.' || w.name || ' auf der Startseite (Rollen: ' ||
			COALESCE((SELECT string_agg(DISTINCT ro.name, ', ') FROM app.role_access ra JOIN app.role ro ON ro.id = ra.role_id WHERE ra.widget_id = w.id), 'keine') || ')'
		FROM app.widget w JOIN app.module wm ON wm.id = w.module_id WHERE w.form_id = $1::uuid
		UNION ALL SELECT 'Anmeldeformular ' || lm.name || '.' || lf.name || ' (verknüpft Login mit Datensatz über ' || COALESCE(al.name, '?') || ')'
		FROM app.login_form lf JOIN app.module lm ON lm.id = lf.module_id LEFT JOIN app.attribute al ON al.id = lf.attribute_id_login WHERE lf.form_id = $1::uuid
		UNION ALL SELECT 'geöffnet von ' || count(*) || ' Formular(en): ' || string_agg(n, ', ' ORDER BY n) FILTER (WHERE rn <= 10)
			|| CASE WHEN count(*) > 10 THEN ' …' ELSE '' END
		FROM (SELECT DISTINCT om.name || '.' || ofo.name AS n, dense_rank() OVER (ORDER BY om.name || '.' || ofo.name) AS rn
			FROM app.open_form o LEFT JOIN app.field f ON f.id = o.field_id LEFT JOIN app.form_action fa ON fa.id = o.form_action_id
			JOIN app.form ofo ON ofo.id = COALESCE(f.form_id, fa.form_id) JOIN app.module om ON om.id = ofo.module_id
			WHERE o.form_id_open = $1::uuid AND ofo.id <> $1::uuid) x HAVING count(*) > 0`,
		func(s []string) { out.Erreichbar, other = append(out.Erreichbar, s[0]), other+1 }, formID); err != nil {
		return nil, out, err
	}
	if len(reach) == 0 && other == 0 {
		out.Erreichbar = append(out.Erreichbar, "keine Rolle mit Menüzugriff, kein Start-, Widget- oder Anmeldeformular, von keinem Formular geöffnet (höchstens per form_open oder Link)")
	} else if len(reach) == 0 {
		out.Erreichbar = append(out.Erreichbar, "keine Rolle mit Menüzugriff")
	} else {
		out.Erreichbar = append(out.Erreichbar, "Rollen mit Menüzugriff: "+strings.Join(reach, "; "))
	}

	// State rules.
	effects, err := formStates(ctx, pool, formID, fields, tabs, &out)
	if err != nil {
		return nil, out, err
	}

	// Field tree with per-role state.
	var b strings.Builder
	children := map[string][]*fField{}
	for _, f := range fields {
		key := f.parent
		if f.tab != "" {
			key = "tab:" + f.tab
		}
		children[key] = append(children[key], f)
	}
	for k := range children {
		slices.SortFunc(children[k], func(x, y *fField) int { return x.pos - y.pos })
	}
	var walk func(key, ind string)
	walk = func(key, ind string) {
		for _, f := range children[key] {
			if f.content == "container" && f.state == "default" {
				walk(f.id, ind) // plain layout container: children at the same level
				continue
			}
			line := ind + "└ " + f.label
			if f.detail != "" {
				line += " [" + f.detail + "]"
			}
			if f.notNull {
				line += " (NOT NULL)"
			}
			if f.state != "default" {
				line += " [" + stateDE(f.state) + "]"
			}
			if f.def != "" {
				line += " def=" + clip(f.def, 40)
			}
			if f.regex != "" {
				line += " prüft " + clip(f.regex, 40)
			}
			if f.content == "data" {
				line += perRole(f, roles)
				var rules []string
				for _, e := range effects[f.id] {
					if f.notNull && f.def == "" && f.relID == relID && (e.state == "hidden" || e.state == "readonly") && !e.existingOnly {
						rules = append(rules, "„"+e.rule+"“ ("+stateDE(e.state)+")")
					}
				}
				if len(rules) > 0 {
					out.Auffaellig = append(out.Auffaellig, fmt.Sprintf("%s ist NOT NULL ohne Standardwert, kann aber auch bei neuen Datensätzen verborgen/schreibgeschützt werden: %s – "+
						"solche Felder prüft REI3 nicht als Pflicht; bleibt der Wert leer und setzt ihn kein BEFORE-INSERT-Trigger%s, scheitert das Speichern in der Datenbank (23502)",
						f.label, strings.Join(rules, ", "), beforeInsert))
				}
				if f.notNull && f.state == "optional" && f.def == "" {
					out.Auffaellig = append(out.Auffaellig, fmt.Sprintf("Feld %s ist als optional markiert, das Attribut ist NOT NULL ohne Standardwert im Feld – leer gespeichert ergibt Fehler 23502", f.label))
				}
			}
			fmt.Fprintln(&b, line)
			walk(f.id, ind+"  ")
			for _, t := range tabsOf[f.id] {
				fmt.Fprintln(&b, ind+"  └ "+tabs[t])
				walk("tab:"+t, ind+"    ")
			}
		}
	}
	walk("", "")
	out.Felder = b.String()

	// Triggers and opened forms from the application graph.
	if g, err := d.graph(ctx, a.Instanz); err == nil {
		if o := g.O["o:"+strings.ToLower(a.Modul+"."+a.Formular)]; o != nil {
			for _, c := range o.Calls {
				s := c.Op + " → " + c.To[2:]
				if j := g.J[c.To]; j != nil {
					for _, e := range j.Calls {
						if e.To[0] == 'f' {
							s += " → " + at(e.Line) + "call_backend " + e.To[2:] + note(e.Op)
							if strings.Contains(e.Op, "PASST NICHT") {
								out.Auffaellig = append(out.Auffaellig, "Frontend-Funktion "+c.To[2:]+" ("+c.Op+"): "+at(e.Line)+"call_backend "+e.To[2:]+" – "+e.Op)
							}
							if f := g.F[e.To]; f != nil && !f.Frontend {
								out.Auffaellig = append(out.Auffaellig, "Frontend-Funktion "+c.To[2:]+" ruft "+e.To[2:]+" ohne Frontend-Aufruf-Freigabe – REI3 lehnt den Aufruf ab")
							}
						}
					}
				}
				out.Ausloeser = append(out.Ausloeser, s)
			}
			for i, w := range o.Writes {
				out.Schreibt = append(out.Schreibt, w.Op+" "+w.To[2:]+" ("+o.WNote[i]+")")
			}
		}
	}
	if err := scanAll(ctx, pool, `
		SELECT DISTINCT COALESCE(fl.id::text, ''), tm.name || '.' || tf.name || COALESCE(' (' || o.pop_up_type::text || ')', '')
		FROM app.open_form o JOIN app.form tf ON tf.id = o.form_id_open JOIN app.module tm ON tm.id = tf.module_id
		LEFT JOIN app.field fl ON fl.id = o.field_id LEFT JOIN app.field_data fd ON fd.field_id = fl.id
		LEFT JOIN app.attribute at ON at.id = fd.attribute_id LEFT JOIN app.relation ar ON ar.id = at.relation_id LEFT JOIN app.module am ON am.id = ar.module_id
		LEFT JOIN app.form_action fa ON fa.id = o.form_action_id
		WHERE fl.form_id = $1::uuid OR fa.form_id = $1::uuid ORDER BY 1`,
		func(s []string) {
			src := "Aktion"
			if f := fields[s[0]]; f != nil {
				src = f.label + " [" + short8(f.id) + "]"
			}
			out.Oeffnet = append(out.Oeffnet, src+" öffnet "+s[1])
		}, formID); err != nil {
		return nil, out, err
	}
	slices.Sort(out.Auffaellig)
	out.Auffaellig = slices.Compact(out.Auffaellig)
	part, q := strings.ToLower(a.Teil), strings.ToLower(a.Suche)
	if q != "" {
		var keep []string
		for _, l := range strings.Split(out.Felder, "\n") {
			if strings.Contains(strings.ToLower(l), q) {
				keep = append(keep, strings.TrimLeft(l, " "))
			}
		}
		out.Felder = strings.Join(keep, "\n")
		out.Zustaende = slices.DeleteFunc(out.Zustaende, func(z string) bool { return !strings.Contains(strings.ToLower(z), q) })
	}
	switch part {
	case "felder":
		out.Zustaende, out.Ausloeser, out.Oeffnet, out.Schreibt = nil, nil, nil, nil
	case "zustaende":
		out.Felder, out.Ausloeser, out.Oeffnet, out.Schreibt = "", nil, nil, nil
	case "ausloeser":
		out.Felder, out.Zustaende = "", nil
	default:
		if q == "" {
			out.Felder = clip(out.Felder, 12000)
			if len(out.Zustaende) > 25 {
				out.Hinweis += fmt.Sprintf(" %d Zustandsregeln, gezeigt 25: mit teil=zustaende alle, mit suche gezielt.", len(out.Zustaende))
				out.Zustaende = out.Zustaende[:25]
			}
		}
	}
	return nil, out, nil
}

// effAccessSQL: per role (any module) the effective access through itself, its children (recursive) and all
// everyone roles – for the menus of the form ($1), its base relation ($2) and the attributes of its fields ($3).
const effAccessSQL = `
	WITH RECURSIVE k(root, r) AS (
		SELECT id, id FROM app.role
		UNION SELECT k.root, rc.role_id_child FROM k JOIN app.role_child rc ON rc.role_id = k.r),
	eff(root, r) AS (SELECT root, r FROM k UNION SELECT k.root, e.id FROM k, app.role e WHERE e.content = 'everyone')
	SELECT DISTINCT eff.root::text, m.name || '.' || ro.name,
		CASE WHEN ra.menu_id IS NOT NULL THEN 'menu' WHEN ra.attribute_id IS NOT NULL THEN 'attr' ELSE 'rel' END,
		COALESCE(ra.attribute_id::text, ra.relation_id::text, ''), ra.access::text
	FROM eff JOIN app.role_access ra ON ra.role_id = eff.r
	JOIN app.role ro ON ro.id = eff.root JOIN app.module m ON m.id = ro.module_id
	WHERE ra.menu_id IN (SELECT id FROM app.menu WHERE form_id = $1::uuid)
	   OR ra.relation_id::text = ANY($2)
	   OR ra.attribute_id::text = ANY($3)`

func attrIDs(fields map[string]*fField) []string {
	var ids []string
	for _, f := range fields {
		if f.attr != "" {
			ids = append(ids, f.attr)
		}
	}
	return ids
}

type fRole struct {
	name string
	menu int
	rels map[string]int // relation id -> access
	attr map[string]int // attribute id -> access (attribute-level rows only)
}

func relIDs(fields map[string]*fField) []string {
	var ids []string
	for _, f := range fields {
		if f.relID != "" {
			ids = append(ids, f.relID)
		}
	}
	return ids
}

// perRole renders the effective field state per role, grouped by state (www/comps/field.js 938-968): an
// attribute right replaces the relation right; 'default' becomes readonly without write access and
// required with write access on a NOT NULL attribute (for new records only without default value).
func perRole(f *fField, roles map[string]*fRole) string {
	if len(roles) == 0 {
		return ""
	}
	group := map[string][]string{}
	for _, r := range roles {
		acc, ok := r.attr[f.attr]
		if !ok {
			acc = r.rels[f.relID]
		}
		st := stateDE(f.state)
		switch {
		case acc < 1:
			st = "kein Leserecht"
		case f.state == "default" && acc < 2:
			st = "schreibgeschützt (kein Schreibrecht)"
		case f.state == "default" && f.notNull:
			st = "Pflicht"
		case f.state == "default":
			st = "änderbar"
		}
		group[st] = append(group[st], r.name)
	}
	if len(group) == 1 {
		for st := range group {
			if st == stateDE(f.state) || (f.state == "default" && st == "änderbar") {
				return ""
			}
			return " [" + st + "]"
		}
	}
	var parts []string
	for _, st := range slices.Sorted(maps.Keys(group)) {
		n := group[st]
		slices.Sort(n)
		parts = append(parts, st+": "+strings.Join(n, ", "))
	}
	return " [je Rolle – " + strings.Join(parts, "; ") + "]"
}

type fEffect struct {
	rule, state  string
	existingOnly bool // the rule requires "not a new record" at top level
}

func stateDE(s string) string {
	switch s {
	case "hidden":
		return "verborgen"
	case "readonly":
		return "schreibgeschützt"
	case "required":
		return "Pflicht"
	case "optional":
		return "optional"
	}
	return s
}

func accessDE(v int) string {
	switch {
	case v >= 3:
		return "löschen"
	case v == 2:
		return "schreiben"
	case v == 1:
		return "lesen"
	}
	return "kein Recht"
}

// formStates renders the state rules of a form and returns their effects per field id.
func formStates(ctx context.Context, pool *pgxpool.Pool, formID string, fields map[string]*fField, tabs map[string]string, out *FormOut) (map[string][]fEffect, error) {
	type cond struct {
		pos         int
		conn, op    string
		side        [2]string
		open, close int
	}
	desc := map[string]string{}
	var order []string
	if err := scanAll(ctx, pool, `SELECT id::text, COALESCE(description, '') FROM app.form_state WHERE form_id = $1::uuid ORDER BY description`,
		func(s []string) { desc[s[0]] = s[1]; order = append(order, s[0]) }, formID); err != nil {
		return nil, err
	}
	conds := map[string]map[int]*cond{}
	if err := scanAll(ctx, pool, `SELECT c.form_state_id::text, c.position::text, c.connector::text, c.operator::text
		FROM app.form_state_condition c JOIN app.form_state s ON s.id = c.form_state_id WHERE s.form_id = $1::uuid`,
		func(s []string) {
			p, _ := strconv.Atoi(s[1])
			if conds[s[0]] == nil {
				conds[s[0]] = map[int]*cond{}
			}
			conds[s[0]][p] = &cond{pos: p, conn: s[2], op: s[3]}
		}, formID); err != nil {
		return nil, err
	}
	fieldName := func(id string) string {
		if f := fields[id]; f != nil {
			return f.label
		}
		return "Feld " + short8(id)
	}
	if err := scanAll(ctx, pool, `
		SELECT cs.form_state_id::text, cs.form_state_condition_position::text, cs.side::text, cs.content::text, cs.brackets::text,
			COALESCE(cs.field_id::text, ''), COALESCE(rm.name || '.' || ro.name, ''), COALESCE(p.name, ''), COALESCE(v.name, ''),
			COALESCE(co.name, ''), COALESCE(fs.description, ''), COALESCE(cs.value, '')
		FROM app.form_state_condition_side cs JOIN app.form_state s ON s.id = cs.form_state_id
		LEFT JOIN app.role ro ON ro.id = cs.role_id LEFT JOIN app.module rm ON rm.id = ro.module_id
		LEFT JOIN app.preset p ON p.id = cs.preset_id LEFT JOIN app.variable v ON v.id = cs.variable_id
		LEFT JOIN app.collection co ON co.id = cs.collection_id LEFT JOIN app.form_state fs ON fs.id = cs.form_state_id_result
		WHERE s.form_id = $1::uuid`,
		func(s []string) {
			p, _ := strconv.Atoi(s[1])
			sd, _ := strconv.Atoi(s[2])
			br, _ := strconv.Atoi(s[4])
			c := conds[s[0]][p]
			if c == nil || sd < 0 || sd > 1 {
				return
			}
			var t string
			switch s[3] {
			case "field":
				t = "Feld " + fieldName(s[5])
			case "fieldChanged":
				t = "geändert(" + fieldName(s[5]) + ")"
			case "fieldValid":
				t = "gültig(" + fieldName(s[5]) + ")"
			case "role":
				t = "Rolle " + s[6]
			case "preset":
				t = "Vorgabe " + s[7]
			case "variable":
				t = "Variable " + s[8]
			case "collection":
				t = "Sammlung " + s[9]
			case "formState":
				t = "Zustand „" + s[10] + "“"
			case "value":
				t = "'" + clip(s[11], 40) + "'"
			case "true":
				t = "wahr"
			case "recordNew":
				t = "neuer Datensatz"
			case "formChanged":
				t = "Formular geändert"
			default:
				t = s[3]
			}
			if sd == 0 {
				c.side[0], c.open = t, br
			} else {
				c.side[1], c.close = t, br
			}
		}, formID); err != nil {
		return nil, err
	}
	// Rules restricted to existing records: a condition without top-level OR containing "neuer Datensatz <> wahr" (or = falsch).
	existing := map[string]bool{}
	for id, cs := range conds {
		hasOr, hasNotNew, depth := false, false, 0
		for _, p := range slices.Sorted(maps.Keys(cs)) {
			c := cs[p]
			if c.conn == "OR" && p > 0 && depth+c.open == 0 {
				hasOr = true // OR at top level; ORs inside brackets keep the outer AND
			}
			depth += c.open - c.close
			if (c.side[0] == "neuer Datensatz" && c.op == "<>" && c.side[1] == "wahr") || (c.side[1] == "neuer Datensatz" && c.op == "<>" && c.side[0] == "wahr") {
				hasNotNew = true
			}
		}
		existing[id] = hasNotNew && !hasOr
	}
	effects := map[string][]fEffect{}
	type eff struct{ target, state, data string }
	effs := map[string][]eff{}
	if err := scanAll(ctx, pool, `
		SELECT e.form_state_id::text, COALESCE(e.field_id::text, ''), COALESCE(e.tab_id::text, ''), (e.form_action_id IS NOT NULL)::text, e.new_state::text, e.new_data::text
		FROM app.form_state_effect e JOIN app.form_state s ON s.id = e.form_state_id WHERE s.form_id = $1::uuid`,
		func(s []string) {
			var target string
			switch {
			case s[1] != "":
				target = fieldName(s[1])
				effects[s[1]] = append(effects[s[1]], fEffect{rule: desc[s[0]], state: s[4], existingOnly: existing[s[0]]})
			case s[2] != "":
				target = tabs[s[2]]
				if target == "" {
					target = "Tab"
				}
			case s[3] == "true":
				target = "Aktion"
			default:
				target = "Formular"
			}
			effs[s[0]] = append(effs[s[0]], eff{target, s[4], dataOptionsDE(s[5])})
		}, formID); err != nil {
		return nil, err
	}
	for _, id := range order {
		var c []string
		for _, p := range slices.Sorted(maps.Keys(conds[id])) {
			x := conds[id][p]
			right := x.side[1]
			if strings.Contains(x.op, "NULL") {
				right = ""
			}
			s := strings.Repeat("(", x.open) + strings.TrimSpace(x.side[0]+" "+x.op+" "+right) + strings.Repeat(")", x.close)
			if len(c) > 0 {
				s = x.conn + " " + s
			}
			c = append(c, s)
		}
		var e []string
		for _, x := range effs[id] {
			t := x.target + " → " + stateDE(x.state)
			if x.data != "" {
				t += " · " + x.data
			}
			e = append(e, t)
		}
		name := desc[id]
		if name == "" {
			name = short8(id)
		}
		out.Zustaende = append(out.Zustaende, clip("„"+name+"“: wenn "+strings.Join(c, " ")+" ⇒ "+strings.Join(sortCompact(e), ", "), 400))
	}
	return effects, nil
}

// dataOptionsDE reads form_state_effect.new_data: 0 = not set (all allowed), -1 = none, else CREATE=4, UPDATE=2,
// DELETE=1 (www/comps/shared/generic.js 51-60). Only the browser applies it; server rights stay unchanged.
func dataOptionsDE(v string) string {
	n, _ := strconv.Atoi(v)
	switch n {
	case 0:
		return ""
	case -1:
		return "Daten: keine Aktionen (nur Oberfläche)"
	}
	var ops []string
	for _, o := range []struct {
		bit  int
		name string
	}{{4, "anlegen"}, {2, "ändern"}, {1, "löschen"}} {
		if n&o.bit != 0 {
			ops = append(ops, o.name)
		}
	}
	return "Daten: nur " + strings.Join(ops, "/") + " (nur Oberfläche)"
}

func sortCompact(l []string) []string {
	slices.Sort(l)
	return slices.Compact(l)
}
