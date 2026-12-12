package tools

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// moduleAttributes lists every attribute of a module as "relation.attribut · …" in one call,
// so questions about attributes need no relation_zeigen per relation.
func moduleAttributes(ctx context.Context, pool *pgxpool.Pool, x *refIndex, mod string) (out []string, unused int, err error) {
	err = scanAll(ctx, pool, `
		SELECT r.name || '.' || a.name, a.content::text || CASE WHEN a.content_use::text <> 'default' THEN '/' || a.content_use::text ELSE '' END,
			a.nullable::text, COALESCE(a.def::text, ''), COALESCE(tm.name || '.' || t.name, ''), COALESCE(a.on_delete::text, ''), a.encrypted::text, a.id::text,
			COALESCE((SELECT string_agg(DISTINCT CASE WHEN i.no_duplicates THEN 'unique' WHEN i.attribute_id_dict IS NOT NULL OR i.method::text = 'GIN' THEN 'Volltext' ELSE 'Index' END
				|| CASE WHEN (SELECT count(*) FROM app.pg_index_attribute n WHERE n.pg_index_id = i.id) > 1 THEN ' (mehrspaltig)' ELSE '' END, ', ')
				FROM app.pg_index i JOIN app.pg_index_attribute ia ON ia.pg_index_id = i.id WHERE ia.attribute_id = a.id AND NOT i.primary_key AND NOT i.auto_fki), ''),
			(EXISTS (SELECT 1 FROM app.field_data fd WHERE a.id IN (fd.attribute_id, fd.attribute_id_alt))
				OR EXISTS (SELECT 1 FROM app.field_data_relationship fr WHERE fr.attribute_id_nm = a.id)
				OR EXISTS (SELECT 1 FROM app.field_calendar fc WHERE a.id IN (fc.attribute_id_date0, fc.attribute_id_date1, fc.attribute_id_color))
				OR EXISTS (SELECT 1 FROM app."column" c WHERE c.attribute_id = a.id AND c.field_id IS NOT NULL))::text
		FROM app.attribute a JOIN app.relation r ON r.id = a.relation_id JOIN app.module m ON m.id = r.module_id
		LEFT JOIN app.relation t ON t.id = a.relationship_id LEFT JOIN app.module tm ON tm.id = t.module_id
		WHERE m.name = $1 AND a.name <> 'id'`, func(s []string) {
		l := s[0] + " · " + s[1]
		if s[4] != "" {
			l += " → " + strings.TrimPrefix(s[4], mod+".") + " (beim Löschen " + s[5] + ")"
		}
		switch {
		case s[2] == "false" && s[3] == "":
			l += " · Pflicht ohne Standard"
		case s[2] == "false":
			l += " · Pflicht, Standard " + clip(s[3], 30)
		case s[3] != "":
			l += " · Standard " + clip(s[3], 30)
		}
		if s[6] == "true" {
			l += " · verschlüsselt"
		}
		if s[8] != "" {
			l += " · " + s[8]
		}
		used := slices.ContainsFunc(x.in[s[7]], func(e refEdge) bool { return e.table != "pg_index_attribute" })
		switch {
		case !used:
			unused++
			l += " · nirgends verwendet"
		case s[9] != "true":
			l += " · in keinem Formular"
		}
		out = append(out, l)
	}, mod)
	slices.Sort(out)
	return
}

var fieldKindDE = map[string]string{"data": "Eingabe", "list": "Liste", "button": "Schaltfläche", "calendar": "Kalender", "gantt": "Gantt",
	"chart": "Diagramm", "kanban": "Kanban", "map": "Karte", "tabs": "Reiter-Feld", "variable": "Variable"}

// formFields counts the fields of every form of a module by kind: "Felder: 12 Eingabe (3 Pflicht), 1 Kalender".
func formFields(ctx context.Context, pool *pgxpool.Pool, mod string) (map[string]string, error) {
	res := map[string]string{}
	err := scanAll(ctx, pool, `
		WITH x AS (
			SELECT fo.name AS form, CASE WHEN fc.gantt THEN 'gantt' ELSE f.content::text END AS kind,
				f.state::text = 'required' OR (f.state::text = 'default' AND NOT a.nullable AND a.def = '') AS req,
				COALESCE(ar.name || '.' || a.name, v.name, f.content::text) AS label, f.state::text = 'readonly' AS ro, COALESCE(fl.csv_export, false) AS csv_out, COALESCE(fl.csv_import, false) AS csv_in,
				f.content::text = 'button' AND b.js_function_id IS NULL
					AND NOT EXISTS (SELECT 1 FROM app.open_form o WHERE o.field_id = f.id) AND NOT EXISTS (SELECT 1 FROM app.open_doc o WHERE o.field_id = f.id) AS dead,
				f.content::text = 'button' AND b.js_function_id IS NULL AS nofn,
				(SELECT count(*) FROM app.tab t WHERE t.field_id = f.id) AS tabs, CASE WHEN f.content::text <> 'data' THEN qr.name END AS rel
			FROM app.field f JOIN app.form fo ON fo.id = f.form_id JOIN app.module m ON m.id = fo.module_id
			LEFT JOIN app.field_data fd ON fd.field_id = f.id LEFT JOIN app.attribute a ON a.id = fd.attribute_id LEFT JOIN app.relation ar ON ar.id = a.relation_id
			LEFT JOIN app.field_list fl ON fl.field_id = f.id LEFT JOIN app.field_calendar fc ON fc.field_id = f.id
			LEFT JOIN app.field_button b ON b.field_id = f.id LEFT JOIN app.query q ON q.field_id = f.id LEFT JOIN app.relation qr ON qr.id = q.relation_id
			LEFT JOIN app.field_variable fv ON fv.field_id = f.id LEFT JOIN app.variable v ON v.id = fv.variable_id
			WHERE m.name = $1 AND f.content::text NOT IN ('container', 'header'))
		SELECT form, kind, count(*)::text, concat_ws(', ', 'Relation ' || string_agg(DISTINCT rel, ' '),
			CASE WHEN count(*) FILTER (WHERE req) > 0 THEN count(*) FILTER (WHERE req) || ' Pflicht: '
				|| array_to_string((array_agg(DISTINCT label ORDER BY label) FILTER (WHERE req))[1:8], ' ') || CASE WHEN count(*) FILTER (WHERE req) > 8 THEN ' …' ELSE '' END END,
			CASE WHEN count(*) FILTER (WHERE ro) > 0 THEN count(*) FILTER (WHERE ro) || ' schreibgeschützt: '
				|| array_to_string((array_agg(DISTINCT label ORDER BY label) FILTER (WHERE ro))[1:5], ' ') || CASE WHEN count(*) FILTER (WHERE ro) > 5 THEN ' …' ELSE '' END END,
			CASE WHEN bool_or(csv_out) THEN 'CSV-Export' END, CASE WHEN bool_or(csv_in) THEN 'CSV-Import' END,
			CASE WHEN count(*) FILTER (WHERE nofn AND NOT dead) > 0 THEN count(*) FILTER (WHERE nofn AND NOT dead) || ' öffnet nur Formular/PDF' END,
			CASE WHEN count(*) FILTER (WHERE dead) > 0 THEN count(*) FILTER (WHERE dead) || ' ohne Funktion' END,
			CASE WHEN sum(tabs) > 0 THEN sum(tabs) || ' Reiter' END)
		FROM x GROUP BY form, kind ORDER BY form, count(*) DESC, kind`, func(s []string) {
		kind := fieldKindDE[s[1]]
		if kind == "" {
			kind = s[1]
		}
		l := s[2] + " " + kind
		if s[3] != "" {
			l += " (" + s[3] + ")"
		}
		if res[s[0]] != "" {
			l = res[s[0]] + ", " + l
		}
		res[s[0]] = l
	}, mod)
	return res, err
}

var (
	reComment   = regexp.MustCompile(`(?s)/\*.*?\*/|--[^\n]*`)
	reInstance  = regexp.MustCompile(`(?i)\binstance\.([a-z_0-9]+)\s*\(`)
	reExecute   = regexp.MustCompile(`(?i)\bEXECUTE\b`)
	reRaise     = regexp.MustCompile(`(?i)\bRAISE\s+(EXCEPTION\b|')|\babort_show_message\b`)
	reException = regexp.MustCompile(`(?i)\bEXCEPTION\s+WHEN\b`)
)

// codeTraits names what the code of a backend function uses beyond the model: REI3 functions (instance.*),
// dynamic SQL, exception blocks, and its length.
func codeTraits(body string) string {
	code := reComment.ReplaceAllString(body, "")
	var sys []string
	for _, m := range reInstance.FindAllStringSubmatch(code, -1) {
		sys = append(sys, strings.ToLower(m[1]))
	}
	s := fmt.Sprintf(" · %d Zeilen", strings.Count(strings.TrimSpace(body), "\n")+1)
	if len(sys) > 0 {
		s += " · instance: " + strings.Join(sortCompact(sys), ", ")
	}
	if reExecute.MatchString(code) {
		s += " · dynamisches SQL (EXECUTE)"
	}
	if reRaise.MatchString(code) {
		s += " · bricht mit Meldung ab (RAISE/abort_show_message)"
	}
	if reException.MatchString(code) {
		s += " · fängt Fehler ab (EXCEPTION)"
	}
	return s
}

var reApp = regexp.MustCompile(`\bapp\.([a-z_0-9]+)\s*\(`)

// jsTraits names the REI3 frontend functions (app.*) used by the code, without the calls the map resolves itself.
func jsTraits(body string) string {
	s := fmt.Sprintf(" · %d Zeilen", strings.Count(strings.TrimSpace(body), "\n")+1)
	var api []string
	for _, m := range reApp.FindAllStringSubmatch(body, -1) {
		if !strings.HasPrefix(m[1], "call_") {
			api = append(api, m[1])
		}
	}
	if len(api) > 0 {
		s += " · app: " + strings.Join(sortCompact(api), ", ")
	}
	return s
}

// relationIndexes lists the indexes of a module per relation, without primary keys and automatic foreign key indexes.
func relationIndexes(ctx context.Context, pool *pgxpool.Pool, mod string) (map[string][]string, error) {
	res := map[string][]string{}
	err := scanAll(ctx, pool, `
		SELECT r.name, i.method::text || '(' || string_agg(a.name, ', ' ORDER BY ia.position) || ')'
		FROM app.pg_index i JOIN app.relation r ON r.id = i.relation_id JOIN app.module m ON m.id = r.module_id
		JOIN app.pg_index_attribute ia ON ia.pg_index_id = i.id JOIN app.attribute a ON a.id = ia.attribute_id
		WHERE m.name = $1 AND NOT i.primary_key AND NOT i.auto_fki AND NOT i.no_duplicates GROUP BY r.name, i.id ORDER BY 1, 2`,
		func(s []string) { res[s[0]] = append(res[s[0]], s[1]) }, mod)
	return res, err
}

// definerFunctions lists the functions of a module that run with the rights of their owner in PostgreSQL.
func definerFunctions(ctx context.Context, pool *pgxpool.Pool, mod string) (names []string, err error) {
	err = scanAll(ctx, pool, `SELECT DISTINCT p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = $1 AND p.prosecdef ORDER BY 1`, func(s []string) { names = append(names, s[0]) }, mod)
	return
}

// moduleExtras lists the small element kinds of a module with their names for the overview.
func moduleExtras(ctx context.Context, pool *pgxpool.Pool, mod string) (map[string][]string, error) {
	res := map[string][]string{}
	err := scanAll(ctx, pool, `
		SELECT 'clientEreignisse', CASE WHEN e.event::text = 'onHotkey' THEN concat_ws('+', e.hotkey_modifier1::text, e.hotkey_modifier2::text, e.hotkey_char) ELSE e.event::text END
			|| ' → ' || COALESCE(p.name || ' (Backend)', j.name || ' (Frontend)', '?') FROM app.client_event e JOIN app.module m ON m.id = e.module_id
			LEFT JOIN app.pg_function p ON p.id = e.pg_function_id LEFT JOIN app.js_function j ON j.id = e.js_function_id WHERE m.name = $1
		UNION ALL SELECT 'widgets', w.name || COALESCE(' (Formular ' || f.name || ')', '') FROM app.widget w JOIN app.module m ON m.id = w.module_id LEFT JOIN app.form f ON f.id = w.form_id WHERE m.name = $1
		UNION ALL SELECT 'anmeldeformulare', l.name || ' → ' || f.name FROM app.login_form l JOIN app.module m ON m.id = l.module_id JOIN app.form f ON f.id = l.form_id WHERE m.name = $1
		ORDER BY 1, 2`, func(s []string) { res[s[0]] = append(res[s[0]], s[1]) }, mod)
	return res, err
}

// missingTexts lists the captions of a module that exist in some but not all languages of the module,
// and counts them per language.
func missingTexts(ctx context.Context, pool *pgxpool.Pool, x *refIndex, mod string) (list, langs []string, n map[string]int, err error) {
	n = map[string]int{}
	if err = scanAll(ctx, pool, `SELECT l.language_code FROM app.module_language l JOIN app.module m ON m.id = l.module_id WHERE m.name = $1
		ORDER BY l.language_code <> m.language_main, 1`, func(s []string) { langs = append(langs, s[0]) }, mod); err != nil {
		return
	}
	err = scanAll(ctx, pool, `
		SELECT COALESCE(module_id, attribute_id, form_id, field_id, column_id, role_id, menu_id, query_choice_id, pg_function_id, js_function_id, login_form_id, tab_id,
				article_id, widget_id, form_action_id, client_event_id, menu_tab_id, search_bar_id, doc_id, doc_column_id, doc_field_id, relation_id, field_map_layer_data_id)::text AS id,
			content::text, string_agg(language_code, ','), min(value)
		FROM app.caption WHERE value <> '' GROUP BY 1, 2`, func(s []string) {
		if x.moduleOf(s[0]) != mod {
			return
		}
		var miss []string
		for _, l := range langs {
			if !slices.Contains(strings.Split(s[2], ","), l) {
				miss = append(miss, l)
				n[l]++
			}
		}
		if len(miss) > 0 {
			list = append(list, fmt.Sprintf("%s · %s „%s“ · fehlt: %s", x.label(s[0]), s[1], clip(strings.Join(strings.Fields(s[3]), " "), 60), strings.Join(miss, ", ")))
		}
	})
	slices.Sort(list)
	return
}

// incomingRelationships lists the relationship attributes of other modules per relation of the module.
func incomingRelationships(ctx context.Context, pool *pgxpool.Pool, mod string) (res map[string][]string, n int, err error) {
	res = map[string][]string{}
	err = scanAll(ctx, pool, `
		SELECT t.name, sm.name || '.' || s.name || '.' || a.name FROM app.attribute a JOIN app.relation s ON s.id = a.relation_id JOIN app.module sm ON sm.id = s.module_id
		JOIN app.relation t ON t.id = a.relationship_id JOIN app.module tm ON tm.id = t.module_id WHERE tm.name = $1 AND sm.id <> tm.id ORDER BY 1, 2`,
		func(s []string) { res[s[0]] = append(res[s[0]], s[1]); n++ }, mod)
	return
}

// largestRelations names the largest relations of a module by disk space (with indexes and TOAST).
func largestRelations(ctx context.Context, pool *pgxpool.Pool, mod string, limit int) (out []string, err error) {
	err = scanAll(ctx, pool, `SELECT c.relname, pg_total_relation_size(c.oid) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind = 'r' AND n.nspname = $1 ORDER BY 2 DESC, 1 LIMIT $2`, func(s []string) {
		var size int64
		fmt.Sscan(s[1], &size)
		out = append(out, s[0]+" "+fmtBytes(size))
	}, mod, limit)
	return
}

// largestTables lists the largest tables of the database (with indexes and TOAST), REI3's own schemas included.
func largestTables(ctx context.Context, pool *pgxpool.Pool, limit int) ([]string, error) {
	var out []string
	err := scanAll(ctx, pool, `
		SELECT n.nspname || '.' || c.relname, pg_total_relation_size(c.oid), COALESCE(GREATEST(NULLIF(c.reltuples, -1)::bigint, s.n_live_tup), -1)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace LEFT JOIN pg_stat_all_tables s ON s.relid = c.oid
		WHERE c.relkind IN ('r', 'm') AND n.nspname NOT IN ('information_schema', 'pg_catalog', 'pg_toast') ORDER BY 2 DESC LIMIT $1`, func(s []string) {
		var size, n int64
		fmt.Sscan(s[1], &size)
		fmt.Sscan(s[2], &n)
		out = append(out, fmt.Sprintf("%s [%s, %s Zeilen]", s[0], fmtBytes(size), fmtRows(n)))
	}, limit)
	return out, err
}

func databaseSize(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var n int64
	err := pool.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&n)
	return fmtBytes(n), err
}

// schemaSizes returns the total table size per schema.
func schemaSizes(ctx context.Context, pool *pgxpool.Pool) (map[string]int64, error) {
	res := map[string]int64{}
	err := scanAll(ctx, pool, `SELECT n.nspname, sum(pg_total_relation_size(c.oid))::bigint FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'm') GROUP BY 1`, func(s []string) {
		var n int64
		fmt.Sscan(s[1], &n)
		res[s[0]] = n
	})
	return res, err
}

func fmtBytes(n int64) string {
	switch {
	case n < 1<<20:
		return fmt.Sprintf("%d kB", n>>10)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
}

// waitingLocks describes the sessions waiting for a lock in this database (pg_locks is readable by every role).
func waitingLocks(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var l []string
	err := scanAll(ctx, pool, `SELECT COALESCE(n.nspname || '.' || c.relname, l.locktype), l.mode, COALESCE(round(extract(epoch FROM now() - l.waitstart))::text, '?')
		FROM pg_locks l LEFT JOIN pg_class c ON c.oid = l.relation LEFT JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE NOT l.granted AND (l.database IS NULL OR l.database IN (0, (SELECT oid FROM pg_database WHERE datname = current_database()))) ORDER BY l.waitstart LIMIT 20`,
		func(s []string) { l = append(l, fmt.Sprintf("%s (%s, seit %s s)", s[0], s[1], s[2])) })
	if len(l) == 0 {
		return "keine", err
	}
	return fmt.Sprintf("%d: %s", len(l), strings.Join(l, ", ")), err
}
