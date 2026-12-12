package tools

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type ResolveArgs struct {
	Target
	Text string `json:"text" jsonschema:"Bezeichner oder ganze Fehlermeldung mit ind_/fk_/pk_/trg_-Namen (auch kurz wie ind_d98fa6a4) oder UUIDs (höchstens 10 werden aufgelöst)"`
}

type Resolved struct {
	Bezeichner  string   `json:"bezeichner"`
	Art         string   `json:"art"` // unique_index | index | fremdschluessel | primaerschluessel | trigger | modul | funktion | modell | rei3_system | regel | leere_id | unbekannt | mehrdeutig
	Modul       string   `json:"modul,omitempty"`
	Tabelle     string   `json:"tabelle,omitempty"`
	Spalten     []string `json:"spalten,omitempty"`
	VerweistAuf string   `json:"verweistAuf,omitempty"` // foreign key target modul.tabelle
	Name        string   `json:"name,omitempty"`        // module or function name
	Definition  string   `json:"definition,omitempty"`
	Deutung     []string `json:"deutung,omitempty"`
}

type ResolveOut struct {
	Instanz   string            `json:"instanz"`
	Objekte   []Resolved        `json:"objekte"`
	Hinweis   string            `json:"hinweis"`
	Deutungen map[string]string `json:"deutungen,omitempty"`
}

const resolveDesc = `Löst Bezeichner aus Fehlermeldungen auf: ind_/fk_/pk_/trg_<uuid> (auch kurz wie ind_d98fa6a4), jede andere Regel aus constraint "…"/index "…" (auch auf REI3-eigenen Tabellen, z. B. beim Speichern im Builder) und UUIDs → Modul, Relation, Spalten, Definition. ` +
	`UUIDs beliebiger Modell-Elemente (Formular, Feld, Attribut, Abfrage …) werden benannt; Details dazu: objekt_zeigen. ` +
	`Ganze Meldungen dürfen übergeben werden.`

func (d *Deps) AddResolve(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "objekt_aufloesen", Title: "REI3-Bezeichner auflösen", Description: resolveDesc,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "objekt_aufloesen", d.resolve))
}

var reREI3Ident = regexp.MustCompile(`(?i)\b(?:(ind|fk|pk|trg)_)?([0-9a-f]{8}(?:-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})?)\b`)

const nilUUID = "00000000-0000-0000-0000-000000000000"

func (d *Deps) resolve(ctx context.Context, _ *mcp.CallToolRequest, a ResolveArgs) (*mcp.CallToolResult, ResolveOut, error) {
	out := ResolveOut{Instanz: a.Instanz, Objekte: []Resolved{},
		Hinweis: "Namen stammen aus dem PostgreSQL-Katalog und dem REI3-Modell; Daten werden nicht gelesen."}
	pool, _, err := d.Ready(ctx, a.Instanz, "betrieb")
	if err != nil {
		return nil, out, err
	}
	seen := map[string]bool{}
	ex := d.explainer()
	var idx *refIndex // model index, loaded on first unknown UUID if the caller may read the model
	idxTried := false
	for _, m := range reREI3Ident.FindAllStringSubmatch(a.Text, -1) {
		ident := strings.ToLower(m[0])
		if (m[1] == "" && len(m[2]) == 8) || seen[ident] || len(out.Objekte) >= 10 { // short form needs a prefix
			continue
		}
		seen[ident] = true
		r, err := resolveOne(ctx, pool, strings.ToLower(m[1]), strings.ToLower(m[2]))
		if err != nil {
			return nil, out, err
		}
		if r.Art == "unbekannt" && m[1] == "" && len(m[2]) == 36 {
			if !idxTried {
				idxTried = true
				if c, ok := callerFrom(ctx); ok && slices.Contains(c.Profiles, "review") {
					if idx, err = d.refs(ctx, a.Instanz); err != nil {
						return nil, out, err
					}
				}
			}
			modelName(idx, strings.ToLower(m[2]), &r)
		}
		r.Bezeichner, r.Deutung = m[0], ex.keys("art:"+r.Art)
		out.Objekte = append(out.Objekte, r)
	}
	for _, name := range constraintNames(a.Text) {
		if seen[strings.ToLower(name)] || len(out.Objekte) >= 10 {
			continue
		}
		seen[strings.ToLower(name)] = true
		r, err := resolveNamed(ctx, pool, name)
		if err != nil {
			return nil, out, err
		}
		r.Bezeichner, r.Deutung = name, ex.keys("art:"+r.Art)
		out.Objekte = append(out.Objekte, r)
	}
	if len(out.Objekte) == 0 {
		out.Hinweis = "Kein ind_/fk_/pk_-Name, kein constraint \"…\"/index \"…\" und keine UUID im Text gefunden."
	}
	out.Deutungen = ex.result()
	return nil, out, nil
}

// reNamedConstraint finds constraint and index names quoted in PostgreSQL messages
// (duplicate key … constraint "x", violates foreign key constraint "x", index "x").
var reREI3Name = regexp.MustCompile(`(?i)^(ind|fk|pk|trg)_[0-9a-f]{8}`)

var reNamedConstraint = regexp.MustCompile(`(?i)\b(?:constraint|index)\s+"([^"]+)"`)

// constraintNames returns the quoted names that are not REI3 model names (those go through resolveOne).
func constraintNames(msg string) []string {
	var res []string
	for _, m := range reNamedConstraint.FindAllStringSubmatch(msg, 10) {
		if !reREI3Name.MatchString(m[1]) {
			res = append(res, m[1])
		}
	}
	return res
}

// rei3Schema tells REI3's own schemas (model, operation) from module schemas.
func rei3Schema(s string) bool { return s == "app" || strings.HasPrefix(s, "instance") }

// resolveNamed looks up any constraint or index by name in the catalog. On a REI3 table (schema app =
// Builder model, instance* = operation) the error comes from the Builder or the admin UI, not from
// application data; in a module schema a name REI3 did not give points to an object made by hand.
func resolveNamed(ctx context.Context, pool *pgxpool.Pool, name string) (Resolved, error) {
	r := Resolved{Art: "unbekannt"}
	rows, err := pool.Query(ctx, `
		SELECT n.nspname, c.relname, pg_get_constraintdef(con.oid),
			ARRAY(SELECT a.attname::text FROM unnest(con.conkey) WITH ORDINALITY k(n, o) JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = k.n ORDER BY k.o)
		FROM pg_constraint con JOIN pg_class c ON c.oid = con.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace WHERE con.conname = $1
		UNION ALL
		SELECT n.nspname, t.relname, pg_get_indexdef(i.indexrelid),
			ARRAY(SELECT a.attname::text FROM unnest(i.indkey) WITH ORDINALITY k(n, o) JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.n ORDER BY k.o)
		FROM pg_index i JOIN pg_class ic ON ic.oid = i.indexrelid JOIN pg_class t ON t.oid = i.indrelid JOIN pg_namespace n ON n.oid = ic.relnamespace
		WHERE ic.relname = $1 AND NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conindid = i.indexrelid)
		LIMIT 2`, name)
	if err != nil {
		return r, err
	}
	type hit struct {
		schema, table, def string
		cols               []string
	}
	hits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (hit, error) {
		var h hit
		return h, row.Scan(&h.schema, &h.table, &h.def, &h.cols)
	})
	switch {
	case err != nil:
		return r, err
	case len(hits) > 1:
		r.Art = "mehrdeutig"
		return r, nil
	case len(hits) == 0:
		return r, nil
	}
	h := hits[0]
	r.Modul, r.Tabelle, r.Spalten, r.Definition = h.schema, h.table, h.cols, h.def
	r.Art = "regel"
	if rei3Schema(h.schema) {
		r.Art = "rei3_system"
	}
	return r, nil
}

// modelName names a bare UUID through the reference index (any model element, never data rows).
func modelName(x *refIndex, id string, r *Resolved) {
	if x == nil {
		r.Definition = "Nicht im PostgreSQL-Katalog. Modell-Elemente benennt objekt_zeigen (Profil review)."
		return
	}
	t := x.table[id]
	if t == "" {
		r.Definition = "Weder im PostgreSQL-Katalog noch im REI3-Modell – vermutlich ein Datensatz (Fachdaten werden nicht aufgelöst)."
		return
	}
	r.Art, r.Name, r.Modul, r.Tabelle = "modell", x.label(id), x.moduleOf(id), "app."+t
	r.Definition = "Details: objekt_zeigen id=" + short8(id)
}

// resolveOne looks up one identifier; REI3 names constraints after model IDs (schema/database.go).
func resolveOne(ctx context.Context, pool *pgxpool.Pool, prefix, id string) (Resolved, error) {
	r := Resolved{Art: "unbekannt"}
	if len(id) == 8 { // short form: expand via the catalog (names are readable for every role)
		if prefix == "" {
			return r, nil
		}
		rows, err := pool.Query(ctx, `
			SELECT relname FROM pg_class WHERE relname LIKE $1 UNION SELECT conname FROM pg_constraint WHERE conname LIKE $1
			UNION SELECT tgname FROM pg_trigger WHERE tgname LIKE $1 LIMIT 2`, prefix+"_"+id+"%")
		if err != nil {
			return r, err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return r, err
		}
		if len(names) != 1 {
			if len(names) > 1 {
				r.Art = "mehrdeutig"
			}
			return r, nil
		}
		id = strings.TrimPrefix(names[0], prefix+"_")
	}
	if prefix == "trg" {
		err := pool.QueryRow(ctx, `
			SELECT n.nspname, c.relname, pn.nspname || '.' || p.proname, pg_get_triggerdef(t.oid)
			FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_proc p ON p.oid = t.tgfoid JOIN pg_namespace pn ON pn.oid = p.pronamespace
			WHERE t.tgname = 'trg_' || $1`, id).Scan(&r.Modul, &r.Tabelle, &r.Name, &r.Definition)
		if err == nil {
			r.Art = "trigger"
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return r, err
		}
		return r, nil
	}
	if id == nilUUID {
		r.Art = "leere_id"
		r.Definition = "Die Null-UUID verweist auf kein Objekt; der Aufrufer (meist der Client) hat keine ID mitgegeben."
		return r, nil
	}
	// Indexes (ind_<index-id>) via pg_index.
	if prefix == "" || prefix == "ind" {
		err := pool.QueryRow(ctx, `
			SELECT n.nspname, t.relname, i.indisunique, pg_get_indexdef(c.oid),
			       ARRAY(SELECT a.attname FROM unnest(i.indkey) k JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k)
			FROM pg_class c JOIN pg_index i ON i.indexrelid = c.oid
			JOIN pg_class t ON t.oid = i.indrelid JOIN pg_namespace n ON n.oid = t.relnamespace
			WHERE c.relname = 'ind_' || $1`, id).Scan(&r.Modul, &r.Tabelle, new(bool), &r.Definition, &r.Spalten)
		if err == nil {
			r.Art = "unique_index"
			if !strings.Contains(r.Definition, "UNIQUE") {
				r.Art = "index"
			}
			return r, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return r, err
		}
	}
	// Constraints: fk_<attribute-id>, pk_<relation-id>; a bare UUID may be either.
	if prefix != "ind" {
		var contype string
		err := pool.QueryRow(ctx, `
			SELECT con.contype::text, n.nspname, t.relname, pg_get_constraintdef(con.oid),
			       COALESCE(rn.nspname || '.' || rt.relname, ''),
			       ARRAY(SELECT a.attname FROM unnest(con.conkey) k JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k)
			FROM pg_constraint con
			JOIN pg_class t ON t.oid = con.conrelid JOIN pg_namespace n ON n.oid = t.relnamespace
			LEFT JOIN pg_class rt ON rt.oid = con.confrelid LEFT JOIN pg_namespace rn ON rn.oid = rt.relnamespace
			WHERE con.conname IN ('fk_' || $1, 'pk_' || $1) AND ($2 = '' OR con.conname = $2 || '_' || $1)
			ORDER BY con.contype LIMIT 1`, id, prefix).Scan(&contype, &r.Modul, &r.Tabelle, &r.Definition, &r.VerweistAuf, &r.Spalten)
		if err == nil {
			r.Art = map[string]string{"f": "fremdschluessel", "p": "primaerschluessel"}[contype]
			return r, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return r, err
		}
	}
	if prefix != "" {
		return r, nil
	}
	// Bare UUID: module or backend function (granted columns of app.*).
	err := pool.QueryRow(ctx, `
		SELECT 'modul', name, name FROM app.module WHERE id = $1::uuid
		UNION ALL
		SELECT 'funktion', f.name, m.name FROM app.pg_function f JOIN app.module m ON m.id = f.module_id WHERE f.id = $1::uuid
		LIMIT 1`, id).Scan(&r.Art, &r.Name, &r.Modul)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return r, err
	}
	return r, nil
}
