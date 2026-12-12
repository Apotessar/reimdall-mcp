package tools

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type QueryArgs struct {
	Target
	Modul    string `json:"modul" jsonschema:"Modul, dessen Formulare, Sammlungen, APIs und Suchleisten gezeigt werden, z. B. lsw_tickets"`
	Formular string `json:"formular,omitempty" jsonschema:"Nur dieses Formular, diese Sammlung, API oder Suchleiste (Name)"`
	Relation string `json:"relation,omitempty" jsonschema:"Nur Abfragen, die diese Relation nutzen (Quelle oder Join), z. B. lsw_tickets.ticket; aus der Meldung FROM \"modul\".\"relation\" AS \"_r0\""`
	Nur      string `json:"nur,omitempty" jsonschema:"gruppiert = nur Abfragen mit Gruppierung oder Aggregation (Fehler 42803); unterabfragen = nur Abfragen mit Unterabfrage in Spalte oder Filter (Übersicht); benutzer = nur Abfragen, deren Filter den angemeldeten Benutzer oder seine Rolle auswertet"`
}

type QueryOut struct {
	Instanz  string   `json:"instanz"`
	Modul    string   `json:"modul"`
	Treffer  int      `json:"treffer"`
	Abfragen []string `json:"abfragen"`
	Hinweis  string   `json:"hinweis"`
}

const queryDesc = `Abfragen eines Moduls (Listen, Kalender, Auswahlfelder, Sammlungen, APIs, Suchleisten) wie REI3 sie in SQL umsetzt: ` +
	`Quelle _r0, Joins _rN, Spalten _eN, Filter, Gruppierung, Aggregation, Sortierung – Aliase wie im SQL von Ladefehlern. ` +
	`Ohne Filter eine Übersicht (Joins, Spalten, Filter, Unterabfragen je Abfrage); Details mit formular, relation oder nur=gruppiert (Fehler 42803).`

func (d *Deps) AddQuery(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "abfrage_zeigen", Title: "Abfragen von Listen und Feldern", Description: queryDesc,
		InputSchema: inputSchema[QueryArgs](map[string][]string{"nur": {"gruppiert", "unterabfragen", "benutzer"}}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "abfrage_zeigen", d.queries))
}

type qInfo struct {
	id, rel, place string
	limit          int
	joins          []string
	joinIdx        []int          // relation index per join line
	idx            map[int]string // relation index -> modul.relation
	cols           []qCol
	orders         []string
	filters        int
	filterText     []string // "_r0.kunde = Variable filter_kunde"; fixed values never shown
	choices        []string // filter choices ("Filtersätze") in order; the first is the default (www/comps/list.js 845)
	lookups        map[int]string
	grouped        bool
	subCols        int // columns with a sub query
	subFilters     int // sub queries in filters
}

type qCol struct {
	pos               int
	expr              string
	agg, scalar       string
	group, dist, hide bool
	sub               string // sub query id
}

// queryBudget is the most detail text per call; above it abfrage_zeigen falls back to the overview.
const queryBudget = 12000

var reFromR0 = regexp.MustCompile(`FROM "(\w+)"\."(\w+)" AS "_r0"`)

func (d *Deps) queries(ctx context.Context, _ *mcp.CallToolRequest, a QueryArgs) (*mcp.CallToolResult, QueryOut, error) {
	out := QueryOut{Instanz: a.Instanz, Modul: a.Modul,
		Hinweis: `_eN = Spalten der Desktop-Standardauswahl; verborgene und mobil ausgeblendete fehlen im SQL, eigene Spaltenwahl des Benutzers verschiebt die Nummern. ` +
			`Feste Filterwerte werden nie gezeigt.`}
	pool, _, err := d.Ready(ctx, a.Instanz, "review")
	if err != nil {
		return nil, out, err
	}
	// Queries owned by the module: via list/field form, collection, API, or a column of those (sub query).
	rows, err := pool.Query(ctx, `
		WITH owner AS (
			SELECT q.id, q.relation_id, COALESCE(q.fixed_limit, 0) AS lim, q.column_id,
				COALESCE(fo.module_id, cfo.module_id, co.module_id, cco.module_id, ap.module_id, cap.module_id, sb.module_id, csb.module_id) AS module_id,
				CASE
					WHEN q.field_id IS NOT NULL THEN 'Formular ' || fo.name || ' · Feld ' || left(q.field_id::text, 8) || ' (' || f.content::text || ')'
					WHEN q.collection_id IS NOT NULL THEN 'Sammlung ' || co.name
					WHEN q.api_id IS NOT NULL THEN 'API ' || ap.name
					WHEN q.search_bar_id IS NOT NULL THEN 'Suchleiste ' || sb.name
					WHEN q.column_id IS NOT NULL THEN 'Unterabfrage in Spalte ' || left(q.column_id::text, 8)
					WHEN q.form_id IS NOT NULL THEN 'Formular ' || qf.name || ' (Datensatz)'
					ELSE 'sonstige'
				END AS place,
				COALESCE(fo.name, cfo.name, qf.name, co.name, cco.name, ap.name, cap.name, sb.name, csb.name, '') AS form
			FROM app.query q
			LEFT JOIN app.field f ON f.id = q.field_id
			LEFT JOIN app.form fo ON fo.id = f.form_id
			LEFT JOIN app.form qf ON qf.id = q.form_id
			LEFT JOIN app.collection co ON co.id = q.collection_id
			LEFT JOIN app.api ap ON ap.id = q.api_id
			LEFT JOIN app.column c ON c.id = q.column_id
			LEFT JOIN app.field cf ON cf.id = c.field_id
			LEFT JOIN app.form cfo ON cfo.id = cf.form_id
			LEFT JOIN app.collection cco ON cco.id = c.collection_id
			LEFT JOIN app.api cap ON cap.id = c.api_id
			LEFT JOIN app.search_bar sb ON sb.id = q.search_bar_id
			LEFT JOIN app.search_bar csb ON csb.id = c.search_bar_id
		)
		SELECT o.id::text, rm.name || '.' || r.name, o.lim, o.place, o.form, COALESCE(o.column_id::text, '')
		FROM owner o JOIN app.relation r ON r.id = o.relation_id JOIN app.module rm ON rm.id = r.module_id
		JOIN app.module m ON m.id = o.module_id
		WHERE m.name = $1 AND ($2 = '' OR o.form = regexp_replace($2, '^(API|Sammlung|Suchleiste|Formular) ', ''))
		ORDER BY o.place`, a.Modul, a.Formular)
	if err != nil {
		return nil, out, err
	}
	qs := map[string]*qInfo{}
	var order []string
	subOf := map[string]string{} // column id -> sub query id
	for rows.Next() {
		var q qInfo
		var form, col string
		if err := rows.Scan(&q.id, &q.rel, &q.limit, &q.place, &form, &col); err != nil {
			rows.Close()
			return nil, out, err
		}
		q.idx, q.lookups = map[int]string{0: q.rel}, map[int]string{}
		qs[q.id] = &q
		order = append(order, q.id)
		if col != "" {
			subOf[col] = q.id
		}
	}
	rows.Close()
	if len(qs) == 0 {
		if a.Formular == "" {
			return nil, out, fmt.Errorf("keine Abfragen für Modul %q gefunden (Modulnamen zeigt modul_karte ohne modul)", a.Modul)
		}
		// Name the owners that have queries, so the next call hits (2.16: many calls guessed names).
		var names []string
		_ = scanAll(ctx, pool, `SELECT DISTINCT n FROM (
			SELECT fo.name AS n FROM app.query q JOIN app.field f ON f.id = q.field_id JOIN app.form fo ON fo.id = f.form_id JOIN app.module m ON m.id = fo.module_id WHERE m.name = $1
			UNION SELECT 'Sammlung ' || c.name FROM app.collection c JOIN app.module m ON m.id = c.module_id WHERE m.name = $1
			UNION SELECT 'API ' || a.name FROM app.api a JOIN app.module m ON m.id = a.module_id WHERE m.name = $1
			UNION SELECT 'Suchleiste ' || s.name FROM app.search_bar s JOIN app.module m ON m.id = s.module_id WHERE m.name = $1) x
			WHERE n ILIKE '%' || $2 || '%' OR $2 ILIKE '%' || n || '%' ORDER BY 1 LIMIT 15`, func(r []string) { names = append(names, r[0]) }, a.Modul, a.Formular)
		hint := "Formulare mit Listen/Feldern, Sammlungen und APIs zeigt modul_karte teil=formulare|sammlungen|apis"
		if len(names) > 0 {
			hint = "ähnlich: " + strings.Join(names, ", ")
		}
		return nil, out, fmt.Errorf("keine Abfrage für %q in Modul %q (Formulare ohne Liste/Feld haben keine Abfrage); %s", a.Formular, a.Modul, hint)
	}
	ids := slices.Collect(func(y func(string) bool) {
		for k := range qs {
			if !y(k) {
				return
			}
		}
	})

	// Joins (index order), so that column indexes can be named.
	if err := scanAll(ctx, pool, `
		SELECT j.query_id::text, j.index, j.index_from, m.name || '.' || r.name, ar.name || '.' || a.name, j.connector::text
		FROM app.query_join j JOIN app.relation r ON r.id = j.relation_id JOIN app.module m ON m.id = r.module_id
		JOIN app.attribute a ON a.id = j.attribute_id JOIN app.relation ar ON ar.id = a.relation_id
		WHERE j.query_id::text = ANY($1) AND j.index_from >= 0 ORDER BY j.query_id, j.position`,
		func(s []string) {
			q := qs[s[0]]
			var i int
			fmt.Sscan(s[1], &i)
			q.idx[i] = s[3]
			q.joins = append(q.joins, fmt.Sprintf("_r%s = %s über %s von _r%s (%s)", s[1], s[3], s[4], s[2], s[5]))
			q.joinIdx = append(q.joinIdx, i)
		}, ids); err != nil {
		return nil, out, err
	}
	// Columns of the owner (field/collection/API) or, for sub queries, the column itself.
	if err := scanAll(ctx, pool, `
		SELECT q.id::text, c.id::text, c.position, c.index, COALESCE(a.name, ''), COALESCE(c.aggregator::text, ''), c.group_by, c.distincted,
			c.hidden, COALESCE(c.scalar_function::text, ''), c.content::text, (q.column_id = c.id)
		FROM app.query q JOIN app.column c ON (c.field_id = q.field_id OR c.collection_id = q.collection_id OR c.api_id = q.api_id OR c.search_bar_id = q.search_bar_id OR c.id = q.column_id)
		LEFT JOIN app.attribute a ON a.id = c.attribute_id
		WHERE q.id::text = ANY($1) ORDER BY q.id, c.position`,
		func(s []string) {
			q := qs[s[0]]
			var c qCol
			var idx int
			fmt.Sscan(s[2], &c.pos)
			fmt.Sscan(s[3], &idx)
			c.agg, c.group, c.dist, c.hide, c.scalar = s[5], s[6] == "true", s[7] == "true", s[8] == "true", s[9]
			switch {
			case s[11] == "true": // sub query: its single expression is the column's attribute
				c.expr = fmt.Sprintf("_r%d.%s", idx, s[4])
			case s[10] == "query":
				c.expr = "Unterabfrage"
				q.subCols++
				c.sub = subOf[s[1]]
			case s[10] == "fnc_pg":
				c.expr = "Funktion"
			case s[10] == "fnc_scalar":
				c.expr = "Skalarfunktion " + c.scalar
			default:
				c.expr = fmt.Sprintf("_r%d.%s", idx, s[4])
			}
			if s[11] == "true" { // sub query: its single expression
				c.agg, c.group, c.sub = "", false, ""
			}
			// Sub query aggregators are computed inside the sub query (data_sql.go 54-61) and need no outer GROUP BY.
			if c.group || (c.agg != "" && c.sub == "" && s[10] != "query") {
				q.grouped = true
			}
			if c.agg != "" && s[10] == "query" {
				c.agg += " in Unterabfrage"
			}
			q.cols = append(q.cols, c)
		}, ids); err != nil {
		return nil, out, err
	}
	if err := scanAll(ctx, pool, `
		SELECT o.query_id::text, o.index, COALESCE(a.name, ''), o.ascending FROM app.query_order o LEFT JOIN app.attribute a ON a.id = o.attribute_id
		WHERE o.query_id::text = ANY($1) ORDER BY o.query_id, o.position`,
		func(s []string) {
			dir := "aufsteigend"
			if s[3] != "true" {
				dir = "absteigend"
			}
			qs[s[0]].orders = append(qs[s[0]].orders, "_r"+s[1]+"."+s[2]+" "+dir)
		}, ids); err != nil {
		return nil, out, err
	}
	// Lookups: unique index used to find existing records (CSV import, API POST); index 0 included.
	if err := scanAll(ctx, pool, `
		SELECT l.query_id::text, l.index, 'ind_' || left(l.pg_index_id::text, 8) || ' (' ||
			COALESCE((SELECT string_agg(a.name, ', ' ORDER BY ia.position) FROM app.pg_index_attribute ia
				JOIN app.attribute a ON a.id = ia.attribute_id WHERE ia.pg_index_id = l.pg_index_id), '') || ')'
		FROM app.query_lookup l WHERE l.query_id::text = ANY($1)`,
		func(s []string) {
			var i int
			fmt.Sscan(s[1], &i)
			qs[s[0]].lookups[i] = s[2]
		}, ids); err != nil {
		return nil, out, err
	}
	if err := scanAll(ctx, pool, `SELECT query_id::text, name FROM app.query_choice WHERE query_id::text = ANY($1) ORDER BY query_id, position`,
		func(s []string) { qs[s[0]].choices = append(qs[s[0]].choices, s[1]) }, ids); err != nil {
		return nil, out, err
	}
	if err := scanAll(ctx, pool, `SELECT query_id::text, count(*) FROM app.query_filter WHERE query_id::text = ANY($1) GROUP BY 1`,
		func(s []string) { fmt.Sscan(s[1], &qs[s[0]].filters) }, ids); err != nil {
		return nil, out, err
	}

	if err := scanAll(ctx, pool, `SELECT query_filter_query_id::text, count(*) FROM app.query WHERE query_filter_query_id::text = ANY($1) GROUP BY 1`,
		func(s []string) { fmt.Sscan(s[1], &qs[s[0]].subFilters) }, ids); err != nil {
		return nil, out, err
	}

	// Filter conditions: attribute, operator and the source of the other side; fixed values stay hidden (value is not granted).
	if err := scanAll(ctx, pool, `
		WITH side AS (
			SELECT s.query_id, s.query_filter_index AS idx, s.query_filter_position AS pos, s.side,
				CASE s.content::text
					WHEN 'attribute' THEN '_r' || s.attribute_index || '.' || COALESCE(a.name, '?')
					WHEN 'variable' THEN 'Variable ' || COALESCE(v.name, '?')
					WHEN 'value' THEN '<fester Wert>'
					WHEN 'collection' THEN 'Sammlung ' || COALESCE(c.name, '?')
					WHEN 'field' THEN 'Feld ' || left(s.field_id::text, 8)
					WHEN 'login' THEN 'angemeldeter Benutzer'
					WHEN 'role' THEN 'Rolle ' || COALESCE(r.name, '?')
					WHEN 'preset' THEN 'Vorgabe ' || COALESCE((SELECT p.name FROM app.preset p WHERE p.id = s.preset_id), left(s.preset_id::text, 8))
					WHEN 'subQuery' THEN 'Unterabfrage'
					ELSE s.content::text END
				|| COALESCE(' [' || s.query_aggregator::text || ']', '')
				|| CASE WHEN s.now_offset IS NOT NULL AND s.now_offset <> 0 THEN ' (' || s.now_offset || ' s)' ELSE '' END AS t
			FROM app.query_filter_side s
			LEFT JOIN app.attribute a ON a.id = s.attribute_id LEFT JOIN app.variable v ON v.id = s.variable_id
			LEFT JOIN app.collection c ON c.id = s.collection_id LEFT JOIN app.role r ON r.id = s.role_id
			WHERE s.query_id::text = ANY($1))
		SELECT f.query_id::text,
			CASE WHEN f.index > 0 THEN '(Index ' || f.index || ') ' ELSE '' END
			|| COALESCE('[Filtersatz ' || ch.name || '] ', '')
			|| CASE WHEN f.position > 0 THEN f.connector::text || ' ' ELSE '' END
			|| COALESCE((SELECT t FROM side WHERE side.query_id = f.query_id AND side.idx = f.index AND side.pos = f.position AND side.side = 0), '?')
			|| ' ' || f.operator::text || ' '
			|| COALESCE((SELECT t FROM side WHERE side.query_id = f.query_id AND side.idx = f.index AND side.pos = f.position AND side.side = 1), '')
		FROM app.query_filter f LEFT JOIN app.query_choice ch ON ch.id = f.query_choice_id
		WHERE f.query_id::text = ANY($1) ORDER BY f.query_id, f.index, ch.position NULLS FIRST, f.position`,
		func(s []string) { qs[s[0]].filterText = append(qs[s[0]].filterText, strings.TrimSpace(s[1])) }, ids); err != nil {
		return nil, out, err
	}

	rel := strings.ToLower(a.Relation)
	if m := reFromR0.FindStringSubmatch(a.Relation); m != nil {
		rel = strings.ToLower(m[1] + "." + m[2])
	}
	isSub := map[string]bool{}
	for _, id := range subOf {
		isSub[id] = true
	}
	var render func(q *qInfo, ind string) string
	render = func(q *qInfo, ind string) string {
		var b strings.Builder
		fmt.Fprintf(&b, "%s · Quelle _r0 = %s", q.place, q.rel)
		if q.limit > 0 {
			fmt.Fprintf(&b, " · Limit %d", q.limit)
		}
		if q.filters > 0 {
			fmt.Fprintf(&b, " · %d Filter", q.filters)
		}
		if l := q.lookups[0]; l != "" {
			fmt.Fprintf(&b, "\n%s  Abgleich _r0 über %s", ind, l)
		}
		for i, j := range q.joins {
			if l := q.lookups[q.joinIdx[i]]; l != "" {
				j += " · Abgleich über " + l
			}
			fmt.Fprintf(&b, "\n%s  Join %s", ind, j)
		}
		if len(q.choices) > 0 {
			fmt.Fprintf(&b, "\n%s  Filtersätze %s (erster aktiv, bis der Benutzer wählt – REI3 merkt sich die Wahl je Benutzer und Feld; wählbar erst ab 2); Filter ohne [Filtersatz] gelten immer", ind, strings.Join(q.choices, " | "))
		}
		for _, f := range q.filterText {
			fmt.Fprintf(&b, "\n%s  Filter %s", ind, f)
		}
		e := 0
		for _, c := range q.cols {
			s := c.expr
			if c.agg != "" {
				s += " [" + c.agg + "]"
			}
			if c.group {
				s += " [gruppiert]"
			}
			if c.dist {
				s += " [distinct]"
			}
			alias := fmt.Sprintf("_e%d", e)
			if c.hide {
				alias = "verborgen"
			} else {
				e++
			}
			fmt.Fprintf(&b, "\n%s  %s %s", ind, alias, s)
			if sq := qs[c.sub]; sq != nil {
				fmt.Fprintf(&b, "\n%s    %s", ind, render(sq, ind+"    "))
			}
		}
		if len(q.orders) > 0 {
			fmt.Fprintf(&b, "\n%s  Sortierung %s", ind, strings.Join(q.orders, ", "))
		}
		return b.String()
	}
	overview := func(q *qInfo) string {
		line := q.place + " · Quelle " + q.rel
		if len(q.joins) > 0 {
			line += fmt.Sprintf(" · %d Joins", len(q.joins))
		}
		line += fmt.Sprintf(" · %d Spalten", len(q.cols))
		if q.filters > 0 {
			line += fmt.Sprintf(" · %d Filter", q.filters)
		}
		if q.subCols > 0 {
			line += fmt.Sprintf(" · %d Unterabfrage(n) in Spalten", q.subCols)
		}
		if q.subFilters > 0 {
			line += fmt.Sprintf(" · %d Unterabfrage(n) in Filtern", q.subFilters)
		}
		if len(q.choices) > 0 {
			line += fmt.Sprintf(" · %d Filtersätze", len(q.choices))
		}
		if q.grouped {
			line += " · gruppiert/aggregiert"
		}
		return line
	}
	var hits []*qInfo
	for _, id := range order {
		q := qs[id]
		if isSub[id] {
			continue // shown under its column
		}
		if a.Nur == "gruppiert" && !q.grouped && !anySub(q, qs, func(s *qInfo) bool { return s.grouped }) {
			continue
		}
		if a.Nur == "unterabfragen" && q.subCols+q.subFilters == 0 {
			continue
		}
		if a.Nur == "benutzer" && !slices.ContainsFunc(q.filterText, func(f string) bool {
			return strings.Contains(f, "angemeldeter Benutzer") || strings.Contains(f, "Rolle ")
		}) {
			continue
		}
		if rel != "" && !usesRelation(q, qs, rel) {
			continue
		}
		hits = append(hits, q)
	}
	full := a.Formular != "" || rel != "" || a.Nur == "gruppiert" || a.Nur == "benutzer"
	if full {
		size := 0
		for _, q := range hits {
			out.Abfragen = append(out.Abfragen, render(q, ""))
			size += len(out.Abfragen[len(out.Abfragen)-1])
		}
		// Too much for one answer (O1): overview instead, narrowed further by form.
		if size > queryBudget && len(hits) > 1 {
			out.Abfragen = nil
			full = false
			out.Hinweis = fmt.Sprintf("%d Abfragen sind für Details zu viel (%d Zeichen): nur Übersicht; für Details weiter eingrenzen (formular und relation kombinieren). ", len(hits), size) + out.Hinweis
		}
	} else {
		out.Hinweis = "Ohne formular, relation oder nur: nur Übersicht je Abfrage; Details mit einem dieser Filter. " + out.Hinweis
	}
	if !full {
		for _, q := range hits {
			out.Abfragen = append(out.Abfragen, overview(q))
		}
	}
	if a.Nur == "benutzer" {
		out.Hinweis = "Weitere Stellen mit Benutzerbezug: modul_karte teil=funktionen suche=login, teil=frontend suche=get_login, Richtlinien in rollenmatrix, Zustandsregeln in formular_zeigen. " + out.Hinweis
	}
	out.Treffer = len(out.Abfragen)
	return nil, out, nil
}

func anySub(q *qInfo, qs map[string]*qInfo, f func(*qInfo) bool) bool {
	for _, c := range q.cols {
		if s := qs[c.sub]; s != nil && (f(s) || anySub(s, qs, f)) {
			return true
		}
	}
	return false
}

func usesRelation(q *qInfo, qs map[string]*qInfo, rel string) bool {
	for _, r := range q.idx {
		if r == rel {
			return true
		}
	}
	return anySub(q, qs, func(s *qInfo) bool { return usesRelation(s, qs, rel) })
}
