package tools

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Reference index: every element of the REI3 model (schema app) by its UUID,
// built generically from the catalog. Foreign keys with ON DELETE CASCADE mean "belongs to"
// (field -> form, filter -> query), all others "refers to" (column -> attribute); UUIDs in stored
// backend/frontend code are a third kind of edge, with line number. Rows without an own id
// (filter sides, rights, captions, field options …) are properties of the element they belong to.
// Only id, name and foreign key columns are read: no business data, no values.

type refEdge struct {
	from, to   string // element UUIDs
	table, col string // where the reference is stored (app table and column), "code" for code
	own        bool   // CASCADE: from belongs to to
	prop       bool   // stored in a property row of 'from' (table without own id)
	line       int    // code line (1-based) for code edges
	text       string // code line, clipped
}

type refIndex struct {
	table    map[string]string // uuid -> app table
	name     map[string]string // uuid -> name column (if any)
	module   map[string]string // uuid -> module UUID (direct module_id)
	owner    map[string]string // uuid -> owning element (first CASCADE FK, not module)
	in, out  map[string][]refEdge
	children map[string]map[string]int // owner uuid -> property/child table -> count
	codeOff  map[string]bool           // function whose stored code has other line numbers than PostgreSQL's
}

var reUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// refs returns the cached reference index of an instance (model cache, see fromModelCache).
func (d *Deps) refs(ctx context.Context, instance string) (*refIndex, error) {
	pool, _, err := d.Ready(ctx, instance, "review")
	if err != nil {
		return nil, err
	}
	return fromModelCache(d, d.refIdx, instance, func() (*refIndex, error) { return loadRefs(ctx, pool) })
}

type fkCol struct {
	col, target string
	cascade     bool
}

func loadRefs(ctx context.Context, pool *pgxpool.Pool) (*refIndex, error) {
	x := &refIndex{table: map[string]string{}, name: map[string]string{}, module: map[string]string{},
		owner: map[string]string{}, in: map[string][]refEdge{}, out: map[string][]refEdge{},
		children: map[string]map[string]int{}, codeOff: map[string]bool{}}

	// Catalog: single-column foreign keys per app table in column order, and which tables have id/name.
	fks := map[string][]fkCol{}
	hasID, hasName := map[string]bool{}, map[string]bool{}
	var tables []string
	if err := scanAll(ctx, pool, `
		SELECT c.relname, a.attname,
			COALESCE((SELECT t.relname::text || '|' || k.confdeltype::text FROM pg_constraint k JOIN pg_class t ON t.oid = k.confrelid
				WHERE k.conrelid = c.oid AND k.contype = 'f' AND k.conkey = ARRAY[a.attnum] LIMIT 1), '')
		FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE c.relnamespace = 'app'::regnamespace AND c.relkind = 'r'
		  AND has_column_privilege(c.oid, a.attnum, 'SELECT')
		ORDER BY c.relname, a.attnum`, func(s []string) {
		t, col := s[0], s[1]
		if len(tables) == 0 || tables[len(tables)-1] != t {
			tables = append(tables, t)
		}
		switch {
		case col == "id":
			hasID[t] = true
		case col == "name":
			hasName[t] = true
		case s[2] != "":
			target, rule, _ := strings.Cut(s[2], "|")
			fks[t] = append(fks[t], fkCol{col, target, rule == "c"})
		}
	}); err != nil {
		return nil, err
	}

	for _, t := range tables {
		cols := fks[t]
		if len(cols) == 0 && !hasID[t] {
			continue
		}
		sel := []string{"''", "''"} // id, name, then one column per foreign key
		if hasID[t] {
			sel[0] = "COALESCE(id::text, '')"
		}
		if hasName[t] {
			sel[1] = "COALESCE(name::text, '')"
		}
		for _, f := range cols {
			sel = append(sel, `COALESCE("`+f.col+`"::text, '')`)
		}
		if err := scanAll(ctx, pool, fmt.Sprintf(`SELECT %s FROM app.%q`, strings.Join(sel, ", "), t), func(s []string) {
			self := s[0]
			if self != "" {
				x.table[self] = t
				if s[1] != "" {
					x.name[self] = s[1]
				}
			}
			for i, f := range cols {
				v := s[2+i]
				if v == "" {
					continue
				}
				if f.col == "module_id" && self != "" {
					x.module[self] = v
					continue
				}
				if self == "" && f.cascade { // property row: it belongs to the first element it cascades from
					self = v
					if x.children[v] == nil {
						x.children[v] = map[string]int{}
					}
					x.children[v][t]++
					continue
				}
				if self == "" {
					continue
				}
				if f.cascade && x.owner[self] == "" && s[0] != "" {
					x.owner[self] = v
					if x.children[v] == nil {
						x.children[v] = map[string]int{}
					}
					x.children[v][t]++
					continue
				}
				e := refEdge{from: self, to: v, table: t, col: f.col, own: f.cascade, prop: s[0] == ""}
				x.out[self] = append(x.out[self], e)
				x.in[v] = append(x.in[v], e)
			}
		}); err != nil {
			return nil, fmt.Errorf("app.%s: %w", t, err)
		}
	}

	// UUIDs in stored code (backend: placeholders {module}.[relation].(attribute); frontend: call_backend, variables, fields …).
	for _, t := range []string{"pg_function", "js_function"} {
		if err := scanAll(ctx, pool, `SELECT id::text, COALESCE(code_function, '') FROM app.`+t, func(s []string) {
			seen := map[string]bool{}
			for i, l := range strings.Split(s[1], "\n") {
				for _, u := range reUUID.FindAllString(l, -1) {
					if u == s[0] || x.table[u] == "" || seen[u+fmt.Sprint(i)] {
						continue
					}
					seen[u+fmt.Sprint(i)] = true
					e := refEdge{from: s[0], to: u, table: "code", col: t, line: i + 1, text: strings.TrimSpace(l)}
					x.out[s[0]] = append(x.out[s[0]], e)
					x.in[u] = append(x.in[u], e)
				}
			}
		}); err != nil {
			return nil, err
		}
	}
	// Line numbers of funktion_zeigen come from PostgreSQL; flag functions where the stored code differs in length.
	_ = scanAll(ctx, pool, `SELECT f.id::text FROM app.pg_function f JOIN app.module m ON m.id = f.module_id
		JOIN pg_proc p ON p.proname = f.name AND p.pronamespace = to_regnamespace(m.name)::oid
		WHERE array_length(regexp_split_to_array(f.code_function, E'\n'), 1) <> array_length(regexp_split_to_array(p.prosrc, E'\n'), 1)`,
		func(s []string) { x.codeOff[s[0]] = true })
	return x, nil
}

// kindDE names an app table for people.
var kindDE = map[string]string{
	"module": "Modul", "relation": "Relation", "attribute": "Attribut", "pg_index": "Index", "pg_trigger": "Trigger", "preset": "Vorgabe",
	"pg_function": "Backend-Funktion", "pg_function_schedule": "Zeitplan", "js_function": "Frontend-Funktion", "form": "Formular", "field": "Feld",
	"column": "Spalte", "query": "Abfrage", "query_choice": "Filtersatz", "collection": "Sammlung", "collection_consumer": "Sammlungsnutzung",
	"api": "API", "role": "Rolle", "menu": "Menüeintrag", "menu_tab": "Menüreiter", "variable": "Variable", "search_bar": "Suchleiste",
	"doc": "PDF", "doc_page": "PDF-Seite", "doc_field": "PDF-Feld", "doc_column": "PDF-Spalte", "doc_state": "PDF-Zustand", "article": "Hilfeartikel",
	"widget": "Widget", "login_form": "Anmeldeformular", "client_event": "Client-Ereignis", "form_action": "Formularaktion", "form_state": "Zustandsregel",
	"tab": "Reiter", "icon": "Icon", "tag": "Tag", "field_map_layer_data": "Kartenebene", "relation_policy": "Richtlinie",
	// property rows (no own id)
	"query_filter": "Filter", "query_filter_side": "Filter", "query_order": "Sortierung", "query_join": "Join", "query_lookup": "Abgleich",
	"field_data": "Datenfeld", "field_calendar": "Kalender/Gantt", "field_kanban": "Kanban", "field_chart": "Diagramm", "field_list": "Liste",
	"field_data_relationship": "Beziehungsfeld", "field_data_relationship_preset": "Beziehungsfeld-Vorgabe", "field_button": "Schaltfläche",
	"field_container": "Container", "field_header": "Überschrift", "field_tabs": "Reiterfeld", "field_variable": "Variablenfeld",
	"pg_index_attribute": "Indexspalte", "pg_function_depends": "Abhängigkeit", "js_function_depends": "Abhängigkeit",
	"role_access": "Recht", "role_child": "Rollenvererbung", "caption": "Beschriftung", "column_argument": "Spaltenargument",
	"open_form": "Öffnen", "open_doc": "PDF öffnen", "relation_record_title": "Datensatztitel", "preset_value": "Vorgabewert",
	"module_depends": "Abhängigkeit", "module_start_form": "Startformular", "module_language": "Sprache", "form_function": "Formularereignis",
	"form_state_condition": "Zustandsbedingung", "form_state_condition_side": "Zustandsbedingung", "form_state_effect": "Zustandswirkung",
	"doc_field_data": "PDF-Feld", "doc_column_argument": "PDF-Spaltenargument", "doc_set": "PDF-Einstellung",
	"doc_state_condition": "PDF-Zustandsbedingung", "doc_state_condition_side": "PDF-Zustandsbedingung", "doc_state_effect": "PDF-Zustandswirkung",
	"article_form": "Hilfe am Formular", "article_help": "Modulhilfe", "tag_assign": "Tag-Zuordnung", "release": "Version", "release_log": "Versionseintrag",
}

func kind(t string) string {
	if k := kindDE[t]; k != "" {
		return k
	}
	return t
}

// moduleOf follows the owner chain to the module.
func (x *refIndex) moduleOf(id string) string {
	for i := 0; i < 12 && id != ""; i++ {
		if x.table[id] == "module" {
			return x.name[id]
		}
		if m := x.module[id]; m != "" {
			return x.name[m]
		}
		id = x.owner[id]
	}
	return ""
}

// anchor is the nearest named element of id (itself or an owner).
func (x *refIndex) anchor(id string) string {
	for i := 0; i < 12 && id != ""; i++ {
		if x.name[id] != "" {
			return id
		}
		id = x.owner[id]
	}
	return ""
}

// label names an element: "Formular lsw_tasks.task", unnamed ones by short id and anchor.
func (x *refIndex) label(id string) string {
	t := x.table[id]
	if t == "" {
		return "unbekannt " + short8(id)
	}
	if n := x.name[id]; n != "" {
		if t == "module" {
			return "Modul " + n
		}
		if m := x.moduleOf(id); m != "" {
			n = m + "." + n
		}
		if t == "attribute" && x.owner[id] != "" {
			n = x.moduleOf(id) + "." + x.name[x.owner[id]] + "." + x.name[id]
		} else if o := x.owner[id]; o != "" && x.name[o] != "" && x.table[o] != "module" {
			n += " (" + kind(x.table[o]) + " " + x.name[o] + ")" // e.g. frontend function of a form
		}
		return kind(t) + " " + n
	}
	s := kind(t) + " " + short8(id)
	if a := x.anchor(x.owner[id]); a != "" {
		s += " in " + x.label(a)
	}
	return s
}

// codeText replaces UUIDs in a code line by readable names, then clips at a rune boundary.
func (x *refIndex) codeText(s string) string {
	s = x.codeNames(s)
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + " …"
	}
	return s
}

func (x *refIndex) codeNames(s string) string {
	return reUUID.ReplaceAllStringFunc(s, func(u string) string {
		if n := x.name[u]; n != "" {
			return n
		}
		if x.table[u] != "" {
			return kind(x.table[u]) + " " + short8(u)
		}
		return u
	})
}

// resolve accepts a UUID, a UUID prefix (8+ characters), or modul.name / modul.relation.attribut.
func (x *refIndex) resolve(s string) ([]string, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if reUUID.MatchString(s) {
		if x.table[s] == "" {
			return nil, fmt.Errorf("UUID %s ist kein Element des REI3-Modells (Fachdaten werden nicht aufgelöst)", s)
		}
		return []string{s}, nil
	}
	var hits []string
	if len(s) >= 8 && strings.Trim(s, "0123456789abcdef-") == "" {
		for id := range x.table {
			if strings.HasPrefix(id, s) {
				hits = append(hits, id)
			}
		}
	} else {
		p := strings.Split(s, ".")
		for id, n := range x.name {
			if !strings.EqualFold(n, p[len(p)-1]) {
				continue
			}
			switch len(p) {
			case 1:
				hits = append(hits, id)
			case 2:
				if strings.EqualFold(x.moduleOf(id), p[0]) {
					hits = append(hits, id)
				}
			case 3:
				if x.table[id] == "attribute" && strings.EqualFold(x.name[x.owner[id]], p[1]) && strings.EqualFold(x.moduleOf(id), p[0]) {
					hits = append(hits, id)
				}
			}
		}
	}
	other := func(id string) bool { return x.table[id] != "attribute" }
	if slices.ContainsFunc(hits, other) { // modul.name means the element itself before attributes of that name
		hits = slices.DeleteFunc(hits, func(id string) bool { return !other(id) })
	}
	if len(hits) == 0 {
		return nil, fmt.Errorf("%q nicht gefunden (UUID, die ersten 8 Zeichen, modul.name oder modul.relation.attribut)", s)
	}
	slices.SortFunc(hits, func(a, b string) int { return strings.Compare(x.label(a), x.label(b)) })
	return hits, nil
}
