package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The application graph links backend functions, relations and triggers of all modules:
// function → function (call), function → relation (write found in the code),
// relation → function (trigger). It feeds modul_karte and aufrufweg (decision U23).

type gEdge struct {
	To   string // node key: "f:modul.funktion" or "r:modul.relation"
	Op   string // write: INSERT/UPDATE/DELETE; trigger: label
	Line int    // line in the caller's body (0 = unknown)
}

type gTrig struct {
	ID, Label, Func string // Func = node key
	Ops             []string
}

type gFunc struct {
	Mod, Name, Args, Ret string
	Trigger, Frontend    bool
	Sched                []string
	Calls, Writes        []gEdge
	body                 string
}

type gRel struct {
	Mod, Name string
	Attrs     int
	Unique    []string // "ind_d98fa6a4(name)"
	Trigs     []gTrig
}

type appGraph struct {
	F       map[string]*gFunc  // by "f:modul.funktion"
	R       map[string]*gRel   // by "r:modul.relation"
	J       map[string]*gJs    // frontend functions by "j:modul.funktion"
	O       map[string]*gForm  // forms by "o:modul.formular"
	V       map[string]*gVar   // variables by "v:modul[.formular].variable"
	C       map[string]*gColl  // collections by "c:modul.sammlung"
	A       map[string]*gApi   // APIs by "a:modul.api"
	callers map[string][]gEdge // reverse calls: callee -> callers (with line in caller)
	writers map[string][]gEdge // relation -> writing functions
	trigOn  map[string][]string
}

// graph returns the cached application graph of an instance (review profile).
func (d *Deps) graph(ctx context.Context, instance string) (*appGraph, error) {
	pool, _, err := d.Ready(ctx, instance, "review")
	if err != nil {
		return nil, err
	}
	return fromModelCache(d, d.graphs, instance, func() (*appGraph, error) { return loadGraph(ctx, pool) })
}

func loadGraph(ctx context.Context, pool *pgxpool.Pool) (*appGraph, error) {
	g := &appGraph{F: map[string]*gFunc{}, R: map[string]*gRel{}, J: map[string]*gJs{}, O: map[string]*gForm{}, V: map[string]*gVar{}, C: map[string]*gColl{}, A: map[string]*gApi{},
		callers: map[string][]gEdge{}, writers: map[string][]gEdge{}, trigOn: map[string][]string{}}
	fByID, rByID := map[string]string{}, map[string]string{}

	rows, err := pool.Query(ctx, `
		SELECT f.id::text, m.name, f.name, f.code_args, f.code_returns, f.is_trigger, f.is_frontend_exec, COALESCE(p.prosrc, '')
		FROM app.pg_function f JOIN app.module m ON m.id = f.module_id
		LEFT JOIN pg_proc p ON p.proname = f.name AND p.pronamespace = to_regnamespace(m.name)::oid`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		f := &gFunc{}
		if err := rows.Scan(&id, &f.Mod, &f.Name, &f.Args, &f.Ret, &f.Trigger, &f.Frontend, &f.body); err != nil {
			rows.Close()
			return nil, err
		}
		f.Args = strings.Join(strings.Fields(f.Args), " ")
		k := "f:" + f.Mod + "." + f.Name
		g.F[k], fByID[id] = f, k
	}
	rows.Close()

	rows, err = pool.Query(ctx, `SELECT r.id::text, m.name, r.name, (SELECT count(*) FROM app.attribute a WHERE a.relation_id = r.id)
		FROM app.relation r JOIN app.module m ON m.id = r.module_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		r := &gRel{}
		if err := rows.Scan(&id, &r.Mod, &r.Name, &r.Attrs); err != nil {
			rows.Close()
			return nil, err
		}
		k := "r:" + r.Mod + "." + r.Name
		g.R[k], rByID[id] = r, k
	}
	rows.Close()

	type pair struct{ a, b string }
	var calls []pair
	if err := scanAll(ctx, pool, `SELECT pg_function_id::text, pg_function_id_on::text FROM app.pg_function_depends WHERE pg_function_id_on IS NOT NULL`,
		func(s []string) { calls = append(calls, pair{s[0], s[1]}) }); err != nil {
		return nil, err
	}
	for _, c := range calls {
		from, to := fByID[c.a], fByID[c.b]
		if f := g.F[from]; f != nil && to != "" {
			e := gEdge{To: to, Line: callLine(f.body, strings.TrimPrefix(to, "f:"))}
			f.Calls = append(f.Calls, e)
			g.callers[to] = append(g.callers[to], gEdge{To: from, Line: e.Line})
		}
	}
	if err := scanAll(ctx, pool, `SELECT pg_function_id::text, CASE interval_type::text WHEN 'once' THEN 'einmalig'
		ELSE 'alle ' || interval_value || ' ' || interval_type::text END FROM app.pg_function_schedule`,
		func(s []string) {
			if f := g.F[fByID[s[0]]]; f != nil {
				f.Sched = append(f.Sched, s[1])
			}
		}); err != nil {
		return nil, err
	}
	if err := scanAll(ctx, pool, `
		SELECT i.relation_id::text, 'ind_' || left(i.id::text, 8) || '(' || string_agg(a.name, ', ' ORDER BY ia.position) || ')'
		FROM app.pg_index i JOIN app.pg_index_attribute ia ON ia.pg_index_id = i.id JOIN app.attribute a ON a.id = ia.attribute_id
		WHERE i.no_duplicates AND NOT i.primary_key GROUP BY i.relation_id, i.id ORDER BY 2`,
		func(s []string) {
			if r := g.R[rByID[s[0]]]; r != nil {
				r.Unique = append(r.Unique, s[1])
			}
		}); err != nil {
		return nil, err
	}
	if err := scanAll(ctx, pool, `
		SELECT 'trg_' || left(id::text, 8), relation_id::text, pg_function_id::text,
			fires::text || ' ' || concat_ws('/', CASE WHEN on_insert THEN 'I' END, CASE WHEN on_update THEN 'U' END, CASE WHEN on_delete THEN 'D' END)
			|| CASE WHEN per_row THEN ' je Zeile' ELSE ' je Anweisung' END || CASE WHEN is_deferred THEN ' verzögert' ELSE '' END,
			concat_ws(',', CASE WHEN on_insert THEN 'INSERT' END, CASE WHEN on_update THEN 'UPDATE' END, CASE WHEN on_delete THEN 'DELETE' END)
		FROM app.pg_trigger ORDER BY 1`,
		func(s []string) {
			rk, fk := rByID[s[1]], fByID[s[2]]
			if r := g.R[rk]; r != nil && fk != "" {
				r.Trigs = append(r.Trigs, gTrig{ID: s[0], Label: s[3], Func: fk, Ops: strings.Split(s[4], ",")})
				g.trigOn[fk] = append(g.trigOn[fk], rk)
			}
		}); err != nil {
		return nil, err
	}
	if err := loadFrontend(ctx, pool, g, fByID, rByID); err != nil {
		return nil, err
	}
	if err := loadApis(ctx, pool, g, fByID, rByID); err != nil {
		return nil, err
	}
	// Writes from the code (static text search, like funktion_zeigen).
	for k, f := range g.F {
		for _, m := range reWrite.FindAllStringSubmatchIndex(f.body, -1) {
			rk := "r:" + strings.ToLower(f.body[m[4]:m[5]]+"."+f.body[m[6]:m[7]])
			op := strings.ToUpper(strings.Fields(f.body[m[2]:m[3]])[0])
			line := strings.Count(f.body[:m[0]], "\n") + 1
			f.Writes = append(f.Writes, gEdge{To: rk, Op: op, Line: line})
			g.writers[rk] = append(g.writers[rk], gEdge{To: k, Op: op, Line: line})
		}
	}
	return g, nil
}

// callLine finds the first line of body calling modul.funktion (quoted or not); 0 if not found.
func callLine(body, target string) int {
	mod, fn, _ := strings.Cut(target, ".")
	lb := strings.ToLower(body)
	best := -1
	for _, p := range []string{`"` + mod + `"."` + fn + `"(`, mod + "." + fn + "(", `"` + mod + `".` + fn + "(", mod + `."` + fn + `"(`} {
		if i := strings.Index(lb, p); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 {
		return 0
	}
	return strings.Count(body[:best], "\n") + 1
}

// label renders a node with its key facts.
func (g *appGraph) label(k string) string {
	if f := g.F[k]; f != nil {
		s := f.Mod + "." + f.Name + "()"
		if tags := f.tags(); tags != "" {
			s += " [" + tags + "]"
		}
		return s
	}
	if r := g.R[k]; r != nil {
		s := r.Mod + "." + r.Name
		if len(r.Unique) > 0 {
			s += " [unique " + strings.Join(r.Unique, " ") + "]"
		}
		return s
	}
	if j := g.J[k]; j != nil {
		return j.label()
	}
	if v := g.V[k]; v != nil {
		s := "Variable " + v.Mod + "." + v.Name + " [" + v.Type
		if v.Form != "" {
			s += ", Formular " + v.Form
		} else {
			s += ", global"
		}
		if v.Def != "" {
			s += ", def=" + clip(v.Def, 30)
		}
		return s + "]"
	}
	if c := g.C[k]; c != nil {
		s := "Sammlung " + c.Mod + "." + c.Name
		if c.Rel != "" {
			s += " [Relation " + c.Rel[2:] + "]"
		}
		return s
	}
	if a := g.A[k]; a != nil {
		return a.label()
	}
	if strings.HasPrefix(k, "x:") {
		return k[2:]
	}
	if o := g.O[k]; o != nil {
		s := "Formular " + o.Mod + "." + o.Name
		if o.Rel != "" {
			s += " [Relation " + o.Rel + "]"
		}
		return s
	}
	return k[2:] + " (nicht im Modell)"
}

func (f *gFunc) tags() string {
	var t []string
	for _, s := range f.Sched {
		t = append(t, "zeitplan "+s)
	}
	if f.Frontend {
		t = append(t, "frontend-aufruf")
	}
	if f.Trigger {
		t = append(t, "trigger")
	}
	return strings.Join(t, ", ")
}

func note(op string) string {
	if op == "" {
		return ""
	}
	return " (" + op + ")"
}

func at(line int) string {
	if line > 0 {
		return fmt.Sprintf("Z.%d ", line)
	}
	return ""
}

// next returns the outgoing (forward) or incoming (backward) steps of a node as display text and target key.
// Forward from a relation reached by a write, only triggers firing on that operation are followed.
func (g *appGraph) next(k, op string, backward bool) (steps [][3]string) {
	add := func(text, to, nop string) { steps = append(steps, [3]string{text, to, nop}) }
	if !backward {
		if f := g.F[k]; f != nil {
			for _, w := range f.Writes {
				add(at(w.Line)+w.Op+" "+g.label(w.To), w.To, w.Op)
			}
			for _, c := range f.Calls {
				add(at(c.Line)+"ruft "+g.label(c.To), c.To, "")
			}
		}
		if r := g.R[k]; r != nil {
			for _, t := range r.Trigs {
				if op == "" || slices.Contains(t.Ops, op) {
					add("Trigger "+t.ID+" "+t.Label+" → "+g.label(t.Func), t.Func, "")
				}
			}
		}
		if j := g.J[k]; j != nil {
			for _, c := range j.Calls {
				verb := map[byte]string{'f': "call_backend ", 'j': "call_frontend ", 'o': "form_open ", 'v': "", 'c': ""}[c.To[0]]
				add(at(c.Line)+verb+g.label(c.To)+note(c.Op), c.To, "")
			}
		}
		if o := g.O[k]; o != nil {
			for _, c := range o.Calls {
				add(c.Op+" → "+g.label(c.To), c.To, "")
			}
			for i, w := range o.Writes {
				add(w.Op+" "+g.label(w.To)+" ("+o.WNote[i]+")", w.To, w.Op)
			}
		}
		if a := g.A[k]; a != nil {
			for i, w := range a.Writes {
				add(w.Op+" "+g.label(w.To)+" ("+a.WNote[i]+")", w.To, w.Op)
			}
			for _, r := range a.Reads {
				add(r.Op+" "+g.label(r.To), r.To, "READ")
			}
			for _, c := range a.Calls {
				add(c.Op+" → "+g.label(c.To), c.To, "")
			}
		}
		if c := g.C[k]; c != nil {
			for _, r := range c.Readers {
				add(strings.TrimSpace("gelesen von "+g.label(r.To)+" "+at(r.Line))+note(r.Op), r.To, "")
			}
		}
		if v := g.V[k]; v != nil {
			for _, r := range v.Readers {
				add(strings.TrimSpace("gelesen von "+g.label(r.To)+" "+at(r.Line))+note(r.Op), r.To, "")
			}
		}
		return
	}
	// Writers grouped per function; reached via a trigger, only writes firing it (op = trigger events).
	var order []string
	byFn := map[string][]string{}
	for _, w := range g.writers[k] {
		if op != "" && !slices.Contains(strings.Split(op, ","), w.Op) {
			continue
		}
		if _, ok := byFn[w.To]; !ok {
			order = append(order, w.To)
		}
		byFn[w.To] = append(byFn[w.To], strings.TrimSpace(at(w.Line)+w.Op))
	}
	for _, fk := range order {
		add("geschrieben von "+g.label(fk)+" "+strings.Join(byFn[fk], ", "), fk, "")
	}
	for _, c := range g.callers[k] {
		if c.To[0] == 'o' {
			add(c.Op+" in "+g.label(c.To), c.To, "")
			continue
		}
		verb := "aufgerufen von "
		switch {
		case k[0] == 'o':
			verb = "geöffnet (form_open) von "
		case k[0] == 'v':
			verb = "gesetzt von "
		case k[0] == 'c':
			verb = "aktualisiert von "
		}
		add(verb+g.label(c.To)+" "+strings.TrimSpace(at(c.Line))+note(c.Op), c.To, "")
	}
	for _, rk := range g.trigOn[k] {
		for _, t := range g.R[rk].Trigs {
			if t.Func == k {
				add("Trigger "+t.ID+" "+t.Label+" auf "+g.label(rk), rk, strings.Join(t.Ops, ","))
			}
		}
	}
	return
}

// key resolves user input (modul.funktion, modul.relation, ind_xxxxxxxx) to a node key.
func (g *appGraph) key(s string) (string, error) {
	s = strings.TrimSuffix(strings.TrimSpace(strings.ToLower(s)), "()")
	if strings.HasPrefix(s, "ind_") && len(s) >= 12 {
		for k, r := range g.R {
			for _, u := range r.Unique {
				if strings.HasPrefix(u, s[:12]) {
					return k, nil
				}
			}
		}
		return "", fmt.Errorf("Unique-Index %s nicht gefunden", s)
	}
	for p, pre := range map[string]string{"frontend:": "j:", "formular:": "o:", "variable:": "v:", "sammlung:": "c:", "api:": "a:"} {
		if rest, ok := strings.CutPrefix(s, p); ok {
			if _, ok := g.J[pre+rest]; ok {
				return pre + rest, nil
			}
			if _, ok := g.O[pre+rest]; ok {
				return pre + rest, nil
			}
			if _, ok := g.V[pre+rest]; ok {
				return pre + rest, nil
			}
			if _, ok := g.C[pre+rest]; ok {
				return pre + rest, nil
			}
			if _, ok := g.A[pre+rest]; ok {
				return pre + rest, nil
			}
			return "", fmt.Errorf("%q nicht gefunden", s)
		}
	}
	for _, pre := range []string{"f:", "r:", "j:", "o:"} {
		k := pre + s
		if g.F[k] != nil || g.R[k] != nil || g.J[k] != nil || g.O[k] != nil {
			return k, nil
		}
	}
	var near []string
	_, name, _ := strings.Cut(s, ".")
	for k := range g.F {
		if name != "" && strings.HasSuffix(k, "."+name) {
			near = append(near, strings.TrimPrefix(k, "f:"))
		}
	}
	slices.Sort(near)
	for k := range g.J {
		if name != "" && strings.HasSuffix(k, "."+name) {
			near = append(near, "frontend:"+k[2:])
		}
	}
	slices.Sort(near)
	if !strings.Contains(s, ".") && g.isModule(s) {
		return "", fmt.Errorf("%q ist ein Modul; aufrufweg braucht ein Element (modul.funktion, modul.relation …). Welche Module es nutzen: modul_karte ohne modul (nutzt/genutzt von)", s)
	}
	return "", fmt.Errorf("%q ist weder modul.funktion, modul.relation, ind_…, frontend:modul.funktion noch formular:modul.formular; gleichnamig: %s", s, strings.Join(near, ", "))
}

// isModule tells whether name is a module with at least one function, relation, frontend function or form.
func (g *appGraph) isModule(name string) bool {
	for _, f := range g.F {
		if f.Mod == name {
			return true
		}
	}
	for _, r := range g.R {
		if r.Mod == name {
			return true
		}
	}
	for _, j := range g.J {
		if j.Mod == name {
			return true
		}
	}
	for _, o := range g.O {
		if o.Mod == name {
			return true
		}
	}
	return false
}
