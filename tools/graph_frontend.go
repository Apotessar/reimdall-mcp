package tools

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Frontend part of the application graph: frontend functions (JavaScript, "j:" nodes) and forms
// ("o:" nodes). Edges: form → frontend function (events, actions, buttons, field changes),
// frontend function → backend function (app.call_backend), → frontend function (app.call_frontend),
// → form (app.form_open). REI3 stores the targets as UUID literals in the code
// (schema/jsFunction/jsFunction.go 98-119).

type gJs struct {
	Mod, Name, Form, Args, Ret string
	ID                         string
	Calls                      []gEdge // to "f:", "j:" or "o:"; Op = argument note
	Dangling                   []string
	Sources                    []string // non-graph triggers: client events, module login
	body                       string
}

type gForm struct {
	Mod, Name, Rel string
	Calls          []gEdge  // to "j:"; Op = event label
	Menus          []string // menu entries opening the form: "modul: Titel (Rollen …)"
	Writes         []gEdge  // data writes (save, delete, list CSV import/bulk), Op = INSERT/UPDATE/DELETE
	WNote          []string // per write: how
}

type jsCall struct {
	Line int
	Kind string // backend, frontend, form
	ID   string
	N    int // number of arguments after the target; -1 = unknown (spread)
}

var reJsCall = regexp.MustCompile(`\.(call_backend|call_frontend|form_open)\(\s*'([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})'`)

// jsCalls finds REI3 calls in frontend code and counts the arguments passed after the target.
func jsCalls(body string) []jsCall {
	var out []jsCall
	for _, m := range reJsCall.FindAllStringSubmatchIndex(body, -1) {
		c := jsCall{Line: strings.Count(body[:m[0]], "\n") + 1, ID: body[m[4]:m[5]]}
		switch body[m[2]:m[3]] {
		case "call_backend":
			c.Kind = "backend"
		case "call_frontend":
			c.Kind = "frontend"
		default:
			c.Kind = "form"
		}
		c.N = countArgs(body[m[1]:])
		out = append(out, c)
	}
	return out
}

// countArgs counts top-level arguments in s, which starts right after the first argument and ends at
// the closing parenthesis of the call. Strings, template literals, comments and nesting are skipped.
func countArgs(s string) int {
	depth, n := 0, 0
	seenValue := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < len(s) && s[j] != c {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			i, seenValue = j, true
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			if e := strings.Index(s[i+2:], "*/"); e >= 0 {
				i += e + 3
			}
		case c == '(' || c == '[' || c == '{':
			depth++
			seenValue = true
		case c == ')' || c == ']' || c == '}':
			if depth == 0 {
				if seenValue {
					n++
				}
				return n
			}
			depth--
		case c == ',' && depth == 0:
			if seenValue {
				n++
			}
			seenValue = false
		case c == '.' && depth == 0 && strings.HasPrefix(s[i:], "..."):
			return -1
		case c > ' ':
			seenValue = true
		}
	}
	return -1
}

// pgArity counts the arguments of a backend signature (code_args) and how many have a DEFAULT.
func pgArity(args string) (total, withDefault int, variadic bool) {
	if strings.TrimSpace(args) == "" {
		return 0, 0, false
	}
	depth, start := 0, 0
	parts := []string{}
	for i, c := range args {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, args[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, args[start:])
	for _, p := range parts {
		lp := strings.ToLower(p)
		if strings.HasPrefix(strings.TrimSpace(lp), "out ") {
			continue
		}
		total++
		if strings.Contains(lp, " default ") || strings.Contains(lp, "=") {
			withDefault++
		}
		if strings.HasPrefix(strings.TrimSpace(lp), "variadic ") {
			variadic = true
		}
	}
	return
}

// argNote compares passed arguments with a backend signature.
func argNote(n int, f *gFunc) string {
	if f == nil {
		return ""
	}
	total, def, variadic := pgArity(f.Args)
	sig := fmt.Sprintf("Signatur %d", total)
	if def > 0 {
		sig += fmt.Sprintf(", davon %d mit DEFAULT", def)
	}
	switch {
	case n < 0:
		return "Argumente nicht zählbar (Spread) · " + sig
	case variadic:
		return fmt.Sprintf("übergibt %d · %s (VARIADIC)", n, sig)
	case n > total || n < total-def:
		return fmt.Sprintf("übergibt %d · %s · PASST NICHT", n, sig)
	}
	return fmt.Sprintf("übergibt %d · %s", n, sig)
}

func loadFrontend(ctx context.Context, pool *pgxpool.Pool, g *appGraph, fByID, rByID map[string]string) error {
	jByID, oByID := map[string]string{}, map[string]string{}
	if err := scanAll(ctx, pool, `
		SELECT f.id::text, m.name, f.name, COALESCE(r.name, '')
		FROM app.form f JOIN app.module m ON m.id = f.module_id
		LEFT JOIN app.query q ON q.form_id = f.id LEFT JOIN app.relation r ON r.id = q.relation_id`,
		func(s []string) {
			k := "o:" + s[1] + "." + s[2]
			g.O[k], oByID[s[0]] = &gForm{Mod: s[1], Name: s[2], Rel: s[3]}, k
		}); err != nil {
		return err
	}
	var js []*gJs
	if err := scanAll(ctx, pool, `
		SELECT j.id::text, m.name, j.name, COALESCE(fo.name, ''), j.code_args, j.code_returns, j.code_function
		FROM app.js_function j JOIN app.module m ON m.id = j.module_id LEFT JOIN app.form fo ON fo.id = j.form_id`,
		func(s []string) {
			js = append(js, &gJs{ID: s[0], Mod: s[1], Name: s[2], Form: s[3], Args: strings.Join(strings.Fields(s[4]), " "), Ret: s[5], body: s[6]})
		}); err != nil {
		return err
	}
	// Keys: "j:modul.funktion"; form-bound functions with a name used more than once get "j:modul.formular.funktion".
	count := map[string]int{}
	for _, j := range js {
		count[j.Mod+"."+j.Name]++
	}
	for _, j := range js {
		k := "j:" + j.Mod + "." + j.Name
		if count[j.Mod+"."+j.Name] > 1 && j.Form != "" {
			k = "j:" + j.Mod + "." + j.Form + "." + j.Name
		}
		g.J[k], jByID[j.ID] = j, k
	}
	// All referable ids, to report references without target.
	known := map[string]bool{}
	for _, m := range []map[string]string{fByID, rByID, jByID, oByID} {
		for id := range m {
			known[id] = true
		}
	}
	if err := scanAll(ctx, pool, `SELECT id::text FROM app.field UNION ALL SELECT id::text FROM app.role
		UNION ALL SELECT id::text FROM app.variable UNION ALL SELECT id::text FROM app.collection
		UNION ALL SELECT id::text FROM app."column" UNION ALL SELECT id::text FROM app.attribute
		UNION ALL SELECT id::text FROM app.module UNION ALL SELECT id::text FROM app.preset`,
		func(s []string) { known[s[0]] = true }); err != nil {
		return err
	}
	for jk, j := range g.J {
		for _, c := range jsCalls(j.body) {
			var to, note string
			switch c.Kind {
			case "backend":
				to = fByID[c.ID]
				note = argNote(c.N, g.F[to])
			case "frontend":
				to = jByID[c.ID]
				if t := g.J[to]; t != nil {
					note = fmt.Sprintf("übergibt %d · erwartet (%s)", max(c.N, 0), t.Args)
				}
			case "form":
				to = oByID[c.ID]
			}
			if to == "" {
				continue
			}
			j.Calls = append(j.Calls, gEdge{To: to, Op: note, Line: c.Line})
			g.callers[to] = append(g.callers[to], gEdge{To: jk, Op: note, Line: c.Line})
		}
		for i, l := range strings.Split(j.body, "\n") {
			for _, m := range reUUIDLit.FindAllStringSubmatch(l, -1) {
				if !known[m[1]] {
					j.Dangling = append(j.Dangling, fmt.Sprintf("Z.%d %s", i+1, m[1]))
				}
			}
		}
	}
	// Search bars open forms (open_form.search_bar_id).
	if err := scanAll(ctx, pool, `
		SELECT o.form_id_open::text, sm.name || '.' || sb.name FROM app.open_form o
		JOIN app.search_bar sb ON sb.id = o.search_bar_id JOIN app.module sm ON sm.id = sb.module_id`,
		func(s []string) {
			if ok := oByID[s[0]]; ok != "" {
				g.callers[ok] = append(g.callers[ok], gEdge{To: "x:Suchleiste " + s[1], Op: "Treffer öffnet"})
			}
		}); err != nil {
		return err
	}
	// Menu entries opening a form (title from the captions, roles with menu access).
	if err := scanAll(ctx, pool, `
		SELECT mn.form_id::text, mm.name || ': ' || COALESCE((SELECT c.value FROM app.caption c WHERE c.menu_id = mn.id AND c.content::text = 'menuTitle'
				ORDER BY c.language_code LIMIT 1), left(mn.id::text, 8))
			|| COALESCE(' (Rollen ' || (SELECT string_agg(DISTINCT ro.name, ', ') FROM app.role_access ra JOIN app.role ro ON ro.id = ra.role_id
				WHERE ra.menu_id = mn.id AND ra.access > 0) || ')', ' (keine Rolle)')
		FROM app.menu mn JOIN app.menu_tab mt ON mt.id = mn.menu_tab_id JOIN app.module mm ON mm.id = mt.module_id
		WHERE mn.form_id IS NOT NULL`,
		func(s []string) {
			if f := g.O[oByID[s[0]]]; f != nil {
				f.Menus = append(f.Menus, s[1])
			}
		}); err != nil {
		return err
	}
	if err := loadFormWrites(ctx, pool, g, oByID, rByID); err != nil {
		return err
	}
	if err := loadVariables(ctx, pool, g, jByID, oByID); err != nil {
		return err
	}
	if err := loadCollections(ctx, pool, g, jByID, oByID); err != nil {
		return err
	}
	// Form → frontend function.
	link := func(formID, jsID, label string) {
		ok, jk := oByID[formID], jByID[jsID]
		if f := g.O[ok]; f != nil && jk != "" {
			f.Calls = append(f.Calls, gEdge{To: jk, Op: label})
			g.callers[jk] = append(g.callers[jk], gEdge{To: ok, Op: label})
		}
	}
	return scanAll(ctx, pool, `
		SELECT ff.form_id::text, ff.js_function_id::text, CASE WHEN ff.event_before THEN 'vor ' ELSE 'nach ' END || ff.event::text
		FROM app.form_function ff
		UNION ALL SELECT fa.form_id::text, fa.js_function_id::text, 'Aktion' || COALESCE(' „' || (SELECT string_agg(c.value, ' / ' ORDER BY c.language_code)
				FROM app.caption c WHERE c.form_action_id = fa.id AND c.content::text = 'formActionTitle') || '“', '')
			FROM app.form_action fa WHERE fa.js_function_id IS NOT NULL
		UNION ALL SELECT f.form_id::text, b.js_function_id::text, 'Schaltfläche' || COALESCE(' „' || (SELECT string_agg(c.value, ' / ' ORDER BY c.language_code)
				FROM app.caption c WHERE c.field_id = f.id AND c.content::text = 'fieldTitle') || '“', '')
			FROM app.field_button b JOIN app.field f ON f.id = b.field_id
			WHERE b.js_function_id IS NOT NULL
		UNION ALL SELECT f.form_id::text, fd.js_function_id::text, 'Feldänderung ' || COALESCE(r.name || '.' || a.name, '')
			FROM app.field_data fd JOIN app.field f ON f.id = fd.field_id LEFT JOIN app.attribute a ON a.id = fd.attribute_id
			LEFT JOIN app.relation r ON r.id = a.relation_id WHERE fd.js_function_id IS NOT NULL
		UNION ALL SELECT '', e.js_function_id::text, 'Client-Event ' || e.event::text FROM app.client_event e WHERE e.js_function_id IS NOT NULL
		UNION ALL SELECT '', m.js_function_id_on_login::text, 'Login des Moduls' FROM app.module m WHERE m.js_function_id_on_login IS NOT NULL`,
		func(s []string) {
			if s[0] == "" {
				if j := g.J[jByID[s[1]]]; j != nil {
					j.Sources = append(j.Sources, s[2])
				}
				return
			}
			link(s[0], s[1], s[2])
		})
}

// jsLabel renders a frontend function node.
func (j *gJs) label() string {
	s := j.Mod + "." + j.Name + "(" + j.Args + ") [frontend"
	if j.Form != "" {
		s += ", Formular " + j.Form
	}
	if len(j.Sources) > 0 {
		s += ", " + strings.Join(slices.Compact(slices.Sorted(slices.Values(j.Sources))), ", ")
	}
	return s + "]"
}

// Variables: "v:" nodes. Setters (frontend functions via app.set_variable, variable input fields)
// point to the variable, the variable points to its readers (app.get_variable, query filters, form state
// conditions). Values live only in the browser (www/comps/shared/variable.js); they reach the backend only as
// call_backend arguments or as filter values of queries.

type gVar struct {
	Mod, Name, Form, Type, Def string
	Readers                    []gEdge // to "j:" or "o:"; Op = how it is read
}

var reJsVar = regexp.MustCompile(`\.(get|set)_variable\(\s*'([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})'`)

func loadVariables(ctx context.Context, pool *pgxpool.Pool, g *appGraph, jByID, oByID map[string]string) error {
	vByID := map[string]string{}
	if err := scanAll(ctx, pool, `
		SELECT v.id::text, m.name, v.name, COALESCE(f.name, ''), v.content::text || COALESCE(' ' || v.content_use::text, ''), COALESCE(v.def, '')
		FROM app.variable v JOIN app.module m ON m.id = v.module_id LEFT JOIN app.form f ON f.id = v.form_id`,
		func(s []string) {
			k := "v:" + s[1] + "." + s[2]
			if s[3] != "" {
				k = "v:" + s[1] + "." + s[3] + "." + s[2]
			}
			g.V[k], vByID[s[0]] = &gVar{Mod: s[1], Name: s[2], Form: s[3], Type: strings.TrimSuffix(s[4], " default"), Def: s[5]}, k
		}); err != nil {
		return err
	}
	for jk, j := range g.J {
		for _, m := range reJsVar.FindAllStringSubmatchIndex(j.body, -1) {
			vk := vByID[j.body[m[4]:m[5]]]
			v := g.V[vk]
			if v == nil {
				continue
			}
			line := strings.Count(j.body[:m[0]], "\n") + 1
			if j.body[m[2]:m[3]] == "set" {
				j.Calls = append(j.Calls, gEdge{To: vk, Op: "set_variable", Line: line})
				g.callers[vk] = append(g.callers[vk], gEdge{To: jk, Op: "set_variable", Line: line})
				continue
			}
			op := "get_variable"
			if slices.ContainsFunc(j.Calls, func(e gEdge) bool { return e.To[0] == 'f' }) {
				op += ", Funktion ruft call_backend"
			}
			v.Readers = append(v.Readers, gEdge{To: jk, Op: op, Line: line})
		}
	}
	return scanAll(ctx, pool, `
		SELECT fv.variable_id::text, f.form_id::text, 'setzt', 'Variablenfeld' FROM app.field_variable fv JOIN app.field f ON f.id = fv.field_id
		UNION ALL SELECT fv.variable_id::text, f.form_id::text, 'liest', 'Variablenfeld (Anzeige)' FROM app.field_variable fv JOIN app.field f ON f.id = fv.field_id
		UNION ALL SELECT cs.variable_id::text, s.form_id::text, 'liest', 'Zustandsregel „' || COALESCE(s.description, '') || '“'
			FROM app.form_state_condition_side cs JOIN app.form_state s ON s.id = cs.form_state_id WHERE cs.variable_id IS NOT NULL
		UNION ALL SELECT qs.variable_id::text, COALESCE(q.form_id, fl.form_id, cf.form_id)::text, 'liest',
			'Filter ' || CASE WHEN q.field_id IS NOT NULL THEN 'Liste ' || COALESCE(lr.name, '')
				WHEN q.form_id IS NOT NULL THEN 'Formular-Abfrage'
				WHEN q.collection_id IS NOT NULL THEN 'Sammlung ' || COALESCE(co.name, '')
				WHEN q.search_bar_id IS NOT NULL THEN 'Suchleiste ' || COALESCE(sb.name, '')
				WHEN q.api_id IS NOT NULL THEN 'API ' || COALESCE(ap.name, '')
				WHEN q.column_id IS NOT NULL THEN 'Unterabfrage einer Spalte'
				WHEN q.query_filter_query_id IS NOT NULL THEN 'Unterabfrage in einem Filter'
				ELSE 'Abfrage' END
			FROM app.query_filter_side qs JOIN app.query q ON q.id = qs.query_id
			LEFT JOIN app.field fl ON fl.id = q.field_id LEFT JOIN app.relation lr ON lr.id = q.relation_id
			LEFT JOIN app.collection co ON co.id = q.collection_id LEFT JOIN app.search_bar sb ON sb.id = q.search_bar_id
			LEFT JOIN app.api ap ON ap.id = q.api_id
			LEFT JOIN app."column" c ON c.id = q.column_id LEFT JOIN app.field cf ON cf.id = c.field_id
			WHERE qs.variable_id IS NOT NULL`,
		func(s []string) {
			vk, ok := vByID[s[0]], oByID[s[1]]
			v := g.V[vk]
			if v == nil {
				return
			}
			if ok == "" {
				if !slices.ContainsFunc(v.Readers, func(e gEdge) bool { return e.To == "x:"+s[3] }) {
					v.Readers = append(v.Readers, gEdge{To: "x:" + s[3]})
				}
				return
			}
			if slices.ContainsFunc(v.Readers, func(e gEdge) bool { return e.To == ok && e.Op == s[3] }) {
				return
			}
			if s[2] == "setzt" {
				g.callers[vk] = append(g.callers[vk], gEdge{To: ok, Op: s[3]})
				return
			}
			v.Readers = append(v.Readers, gEdge{To: ok, Op: s[3]})
		})
}

// Collections: "c:" nodes. A collection is a query cached per user in the browser; it is loaded at
// login and on 'reauthorized' and reloaded only by app.collection_update (frontend) or
// instance.update_collection (backend, cluster event; www/comps/app.js 538-563, 785-790). Edges: updaters
// (frontend/backend functions) → collection → readers (consumers, collection_read, state conditions, filters).

type gColl struct {
	Mod, Name, Rel string // Rel = "r:modul.relation" of the collection query
	Readers        []gEdge
	ID             string
	Roles          int // roles with read access; 0 = never loaded in the browser (collection.js 162)
}

var (
	reJsColl = regexp.MustCompile(`\.collection_(read|update)\(\s*'([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})'`)
	rePgColl = regexp.MustCompile(`(?i)update_collection\(\s*'([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})'`)
)

func loadCollections(ctx context.Context, pool *pgxpool.Pool, g *appGraph, jByID, oByID map[string]string) error {
	cByID := map[string]string{}
	if err := scanAll(ctx, pool, `
		SELECT co.id::text, m.name, co.name, COALESCE('r:' || rm.name || '.' || r.name, ''),
			(SELECT count(*) FROM app.role_access ra WHERE ra.collection_id = co.id AND ra.access > 0)::text
		FROM app.collection co JOIN app.module m ON m.id = co.module_id
		LEFT JOIN app.query q ON q.collection_id = co.id LEFT JOIN app.relation r ON r.id = q.relation_id LEFT JOIN app.module rm ON rm.id = r.module_id`,
		func(s []string) {
			k := "c:" + s[1] + "." + s[2]
			g.C[k], cByID[s[0]] = &gColl{ID: s[0], Mod: s[1], Name: s[2], Rel: s[3], Roles: func() int { n, _ := strconv.Atoi(s[4]); return n }()}, k
		}); err != nil {
		return err
	}
	addReader := func(ck, to, op string, line int) {
		c := g.C[ck]
		if c == nil || slices.ContainsFunc(c.Readers, func(e gEdge) bool { return e.To == to && e.Op == op && e.Line == line }) {
			return
		}
		c.Readers = append(c.Readers, gEdge{To: to, Op: op, Line: line})
	}
	for jk, j := range g.J {
		for _, m := range reJsColl.FindAllStringSubmatchIndex(j.body, -1) {
			ck := cByID[j.body[m[4]:m[5]]]
			if ck == "" {
				continue
			}
			line := strings.Count(j.body[:m[0]], "\n") + 1
			if j.body[m[2]:m[3]] == "update" {
				j.Calls = append(j.Calls, gEdge{To: ck, Op: "collection_update", Line: line})
				g.callers[ck] = append(g.callers[ck], gEdge{To: jk, Op: "collection_update", Line: line})
			} else {
				addReader(ck, jk, "collection_read", line)
			}
		}
	}
	for fk, f := range g.F {
		for _, m := range rePgColl.FindAllStringSubmatchIndex(f.body, -1) {
			if ck := cByID[f.body[m[2]:m[3]]]; ck != "" {
				line := strings.Count(f.body[:m[0]], "\n") + 1
				f.Calls = append(f.Calls, gEdge{To: ck, Line: line})
				g.callers[ck] = append(g.callers[ck], gEdge{To: fk, Op: "update_collection", Line: line})
			}
		}
	}
	return scanAll(ctx, pool, `
		SELECT cc.collection_id::text, COALESCE(f.form_id::text, mn.form_id::text, ''), CASE cc.content::text WHEN 'headerDisplay' THEN 'Kopfbereich (headerDisplay)'
			WHEN 'menuDisplay' THEN 'Menüzähler (menuDisplay)' WHEN 'widgetDisplay' THEN 'Widget (widgetDisplay)' ELSE cc.content::text END
		FROM app.collection_consumer cc LEFT JOIN app.field f ON f.id = cc.field_id LEFT JOIN app.menu mn ON mn.id = cc.menu_id
		UNION ALL SELECT cs.collection_id::text, s.form_id::text, 'Zustandsregel' FROM app.form_state_condition_side cs
			JOIN app.form_state s ON s.id = cs.form_state_id WHERE cs.collection_id IS NOT NULL
		UNION ALL SELECT qs.collection_id::text, COALESCE(q.form_id, fl.form_id)::text, 'Abfragefilter' FROM app.query_filter_side qs
			JOIN app.query q ON q.id = qs.query_id LEFT JOIN app.field fl ON fl.id = q.field_id WHERE qs.collection_id IS NOT NULL`,
		func(s []string) {
			ck := cByID[s[0]]
			if ok := oByID[s[1]]; ok != "" {
				addReader(ck, ok, s[2], 0)
			} else {
				addReader(ck, "x:"+s[2], "", 0)
			}
		})
}

// staleWriters lists functions writing the collection's relation (directly, per code) that never call
// update_collection for it and are not covered by a refreshing trigger – users keep the old cached values
// until the next login or reload.
func (g *appGraph) staleWriters(ck string) []string {
	c := g.C[ck]
	if c == nil || c.Rel == "" {
		return nil
	}
	upd := map[string]bool{}
	for _, e := range g.callers[ck] {
		upd[e.To] = true
	}
	// A trigger on the relation that refreshes the collection covers every write with its events.
	covered := map[string]bool{}
	if r := g.R[c.Rel]; r != nil {
		for _, t := range r.Trigs {
			if upd[t.Func] {
				for _, op := range t.Ops {
					covered[op] = true
				}
			}
		}
	}
	// A backend function whose callers all are frontend functions refreshing the collection is covered, too.
	viaFrontend := func(f string) bool {
		cs := g.callers[f]
		return len(cs) > 0 && !slices.ContainsFunc(cs, func(e gEdge) bool { return !upd[e.To] })
	}
	// A form is covered when one of its own frontend functions (events, actions) refreshes the collection.
	viaForm := func(k string) bool {
		o := g.O[k]
		return o != nil && slices.ContainsFunc(o.Calls, func(e gEdge) bool { return upd[e.To] })
	}
	var out []string
	for _, w := range g.writers[c.Rel] {
		if !upd[w.To] && !covered[w.Op] && !viaFrontend(w.To) && !viaForm(w.To) {
			name := w.To[2:]
			if w.To[0] == 'o' {
				name = "Formular " + name
			}
			out = append(out, name+" "+strings.TrimSpace(at(w.Line)+w.Op))
		}
	}
	return sortCompact(out)
}
