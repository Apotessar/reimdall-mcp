package tools

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type DriftArgs struct {
	Target
	Modul string `json:"modul,omitempty" jsonschema:"Modul; leer = alle Module (nur Zusammenfassung je Modul)"`
}

type DriftOut struct {
	Instanz    string            `json:"instanz"`
	Modul      string            `json:"modul,omitempty"`
	Geprueft   string            `json:"geprueft"`
	Abweichung []string          `json:"abweichungen"`
	JeModul    map[string]string `json:"jeModul,omitempty"`
	Hinweis    string            `json:"hinweis"`
}

const driftDesc = `Abgleich Modell (app.*) gegen PostgreSQL eines Moduls: Tabellen, Spalten, Fremdschlüssel, Indexe, Funktionen (Code identisch?), Trigger, ` +
	`von Hand angelegte Objekte; dazu Frontend-Funktionen mit Verweisen ohne Ziel oder falscher Argumentzahl. Ohne modul: Zahl der Abweichungen je Modul.`

func (d *Deps) AddDrift(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "modell_abgleich", Title: "Modell gegen Datenbank abgleichen", Description: driftDesc,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "modell_abgleich", d.drift))
}

func (d *Deps) drift(ctx context.Context, _ *mcp.CallToolRequest, a DriftArgs) (*mcp.CallToolResult, DriftOut, error) {
	out := DriftOut{Instanz: a.Instanz, Modul: a.Modul,
		Hinweis: "REI3 legt alle Objekte selbst an (pk_/sq_/fk_/ind_/trg_<id>, keys_<relation-id> bei Verschlüsselung, <attribut-id>_record bei Dateien; " +
			"schema/database.go). Abweichung heißt: die Datenbank entspricht nicht dem, was REI3 laut Modell erzeugt hätte. Der nächste Import/Speichern im Builder " +
			"überschreibt Funktionen und Trigger wieder; von Hand angelegte Objekte bleiben, bis jemand sie löscht. Nichts davon automatisch korrigieren."}
	pool, _, err := d.Ready(ctx, a.Instanz, "review")
	if err != nil {
		return nil, out, err
	}
	var mods []string
	if a.Modul != "" {
		if err := checkModule(ctx, pool, a.Modul); err != nil {
			return nil, out, err
		}
		mods = []string{a.Modul}
	} else if err := scanAll(ctx, pool, `SELECT name FROM app.module ORDER BY 1`, func(s []string) { mods = append(mods, s[0]) }); err != nil {
		return nil, out, err
	}
	names, err := loadNames(ctx, pool)
	if err != nil {
		return nil, out, err
	}
	g, err := d.graph(ctx, a.Instanz)
	if err != nil {
		return nil, out, err
	}
	for _, m := range mods {
		f, n, err := driftModule(ctx, pool, m, names)
		if err != nil {
			return nil, out, err
		}
		f = append(f, frontendDrift(g, m)...)
		if a.Modul != "" {
			out.Abweichung = f
			out.Geprueft = n
		} else if len(f) > 0 {
			if out.JeModul == nil {
				out.JeModul = map[string]string{}
			}
			out.JeModul[m] = fmt.Sprintf("%d Abweichung(en), z. B. %s", len(f), f[0])
		}
	}
	if a.Modul == "" {
		out.Geprueft = fmt.Sprintf("%d Module", len(mods))
		if len(out.JeModul) == 0 {
			out.Abweichung = []string{"keine"}
		}
	} else if len(out.Abweichung) == 0 {
		out.Abweichung = []string{"keine"}
	}
	return nil, out, nil
}

// names resolves the ID placeholders REI3 uses in function code (pgFunction.go processDependentIds_tx).
type names struct{ mod, fnc, rel, atr map[string]string }

func loadNames(ctx context.Context, pool *pgxpool.Pool) (names, error) {
	n := names{map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}}
	for _, q := range []struct {
		sql string
		m   map[string]string
	}{
		{`SELECT id::text, name FROM app.module`, n.mod},
		{`SELECT id::text, name FROM app.pg_function`, n.fnc},
		{`SELECT id::text, name FROM app.relation`, n.rel},
		{`SELECT id::text, name FROM app.attribute`, n.atr},
	} {
		if err := scanAll(ctx, pool, q.sql, func(s []string) { q.m[s[0]] = s[1] }); err != nil {
			return n, err
		}
	}
	return n, nil
}

var (
	rePhMod = regexp.MustCompile(`\{([a-z0-9\-]{36})\}`)
	rePhFnc = regexp.MustCompile(`\[([a-z0-9\-]{36})\]\(`)
	rePhRel = regexp.MustCompile(`\[([a-z0-9\-]{36})\]`)
	rePhAtr = regexp.MustCompile(`\(([a-z0-9\-]{36})\)`)
)

// resolveCode reproduces REI3's placeholder replacement (same order as pgFunction.go) and keeps the part between the
// $BODY$ quotes; PostgreSQL does not store comments before them.
func resolveCode(code string, n names) string {
	rep := func(re *regexp.Regexp, m map[string]string, format string) {
		code = re.ReplaceAllStringFunc(code, func(ph string) string {
			if name, ok := m[re.FindStringSubmatch(ph)[1]]; ok {
				return fmt.Sprintf(format, name)
			}
			return ph
		})
	}
	rep(rePhMod, n.mod, `"%s"`)
	rep(rePhFnc, n.fnc, `"%s"(`)
	rep(rePhRel, n.rel, `"%s"`)
	rep(rePhAtr, n.atr, `"%s"`)
	if _, body, ok := strings.Cut(code, "$BODY$"); ok {
		code = body
		if i := strings.LastIndex(body, "$BODY$"); i >= 0 {
			code = body[:i]
		}
	}
	return code
}

func normCode(s string) string { return strings.Join(strings.Fields(s), " ") }

// firstDiffLine returns the first differing line number (1-based, like PL/pgSQL "line N") or 0.
func firstDiffLine(a, b string) int {
	la, lb := strings.Split(strings.TrimRight(a, "\n "), "\n"), strings.Split(strings.TrimRight(b, "\n "), "\n")
	for i := 0; i < len(la) || i < len(lb); i++ {
		if i >= len(la) || i >= len(lb) || strings.TrimSpace(la[i]) != strings.TrimSpace(lb[i]) {
			return i + 1
		}
	}
	return 0
}

var fkAction = map[string]string{"a": "NO ACTION", "r": "RESTRICT", "c": "CASCADE", "n": "SET NULL", "d": "SET DEFAULT"}

func driftModule(ctx context.Context, pool *pgxpool.Pool, mod string, n names) ([]string, string, error) {
	var f []string
	add := func(format string, args ...any) { f = append(f, fmt.Sprintf(format, args...)) }
	cnt := map[string]int{}

	// tables
	modelRel := map[string]bool{}
	if err := scanAll(ctx, pool, `
		SELECT r.name, r.id::text, EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace ns ON ns.oid = c.relnamespace WHERE ns.nspname = m.name AND c.relname = r.name)::text
		FROM app.relation r JOIN app.module m ON m.id = r.module_id WHERE m.name = $1`,
		func(s []string) {
			cnt["Tabellen"]++
			modelRel[s[0]] = true
			if s[2] != "true" {
				add("Tabelle fehlt: %s.%s (Relation im Modell)", mod, s[0])
			}
		}, mod); err != nil {
		return nil, "", err
	}
	if err := scanAll(ctx, pool, `
		SELECT c.relname FROM pg_class c JOIN pg_namespace ns ON ns.oid = c.relnamespace
		WHERE ns.nspname = $1 AND c.relkind IN ('r','p','v','m') ORDER BY 1`,
		func(s []string) {
			if modelRel[s[0]] || strings.HasPrefix(s[0], "keys_") || strings.HasSuffix(s[0], "_record") {
				return
			}
			add("Tabelle/Sicht ohne Modell: %s.%s (von Hand angelegt?)", mod, s[0])
		}, mod); err != nil {
		return nil, "", err
	}

	// columns: type and NOT NULL
	modelCol := map[string]bool{}
	if err := scanAll(ctx, pool, `
		SELECT r.name, a.name, a.content, COALESCE(a.length,0)::text, COALESCE(a.length_fract,0)::text, a.nullable::text, a.encrypted::text,
			COALESCE(format_type(pa.atttypid, pa.atttypmod), ''), COALESCE(pa.attnotnull::text, ''),
			COALESCE((SELECT format_type(pk.atttypid, pk.atttypmod) FROM app.relation tr JOIN app.module tm ON tm.id = tr.module_id
				JOIN pg_namespace tns ON tns.nspname = tm.name JOIN pg_class tc ON tc.relnamespace = tns.oid AND tc.relname = tr.name
				JOIN pg_attribute pk ON pk.attrelid = tc.oid AND pk.attname = 'id'
				WHERE tr.id = a.relationship_id), '')
		FROM app.attribute a JOIN app.relation r ON r.id = a.relation_id JOIN app.module m ON m.id = r.module_id
		LEFT JOIN pg_namespace ns ON ns.nspname = m.name LEFT JOIN pg_class c ON c.relnamespace = ns.oid AND c.relname = r.name
		LEFT JOIN pg_attribute pa ON pa.attrelid = c.oid AND pa.attname = a.name AND NOT pa.attisdropped
		WHERE m.name = $1 AND a.content <> 'files' ORDER BY 1, 2`,
		func(s []string) {
			cnt["Spalten"]++
			rel, atr, content, typ := s[0], s[1], s[2], s[7]
			modelCol[rel+"."+atr] = true
			if !modelRel[rel] {
				return
			}
			if typ == "" {
				add("Spalte fehlt: %s.%s.%s (Attribut im Modell)", mod, rel, atr)
				return
			}
			want := content
			switch content {
			case "varchar":
				want = "character varying(" + s[3] + ")"
			case "numeric":
				if s[3] != "0" {
					want = "numeric(" + s[3] + ")"
					if s[4] != "0" {
						want = "numeric(" + s[3] + "," + s[4] + ")"
					}
				}
			case "1:1", "n:1":
				want = s[9]
			}
			if s[6] != "true" && want != "" && typ != want {
				add("Spaltentyp: %s.%s.%s ist %s, Modell erwartet %s", mod, rel, atr, typ, want)
			}
			if (s[5] == "false") != (s[8] == "true") {
				add("NOT NULL: %s.%s.%s Modell nullable=%s, Datenbank NOT NULL=%s", mod, rel, atr, s[5], s[8])
			}
		}, mod); err != nil {
		return nil, "", err
	}
	if err := scanAll(ctx, pool, `
		SELECT c.relname, pa.attname FROM pg_attribute pa JOIN pg_class c ON c.oid = pa.attrelid JOIN pg_namespace ns ON ns.oid = c.relnamespace
		WHERE ns.nspname = $1 AND c.relkind = 'r' AND pa.attnum > 0 AND NOT pa.attisdropped ORDER BY 1, 2`,
		func(s []string) {
			if modelRel[s[0]] && !modelCol[s[0]+"."+s[1]] {
				add("Spalte ohne Modell: %s.%s.%s", mod, s[0], s[1])
			}
		}, mod); err != nil {
		return nil, "", err
	}

	// foreign keys
	if err := scanAll(ctx, pool, `
		SELECT r.name, a.name, COALESCE(a.on_delete::text,''), COALESCE(a.on_update::text,''),
			COALESCE(co.confdeltype::text,''), COALESCE(co.confupdtype::text,'')
		FROM app.attribute a JOIN app.relation r ON r.id = a.relation_id JOIN app.module m ON m.id = r.module_id
		LEFT JOIN pg_constraint co ON co.conname = 'fk_' || a.id::text AND co.contype = 'f'
		WHERE m.name = $1 AND a.content IN ('1:1','n:1') ORDER BY 1, 2`,
		func(s []string) {
			cnt["Fremdschlüssel"]++
			if s[4] == "" {
				add("Fremdschlüssel fehlt: %s.%s.%s (fk_<attribut-id>)", mod, s[0], s[1])
				return
			}
			if s[2] != "" && fkAction[s[4]] != strings.ToUpper(s[2]) {
				add("ON DELETE: %s.%s.%s Modell %s, Datenbank %s", mod, s[0], s[1], s[2], fkAction[s[4]])
			}
			if s[3] != "" && fkAction[s[5]] != strings.ToUpper(s[3]) {
				add("ON UPDATE: %s.%s.%s Modell %s, Datenbank %s", mod, s[0], s[1], s[3], fkAction[s[5]])
			}
		}, mod); err != nil {
		return nil, "", err
	}

	// indexes
	if err := scanAll(ctx, pool, `
		SELECT r.name, left(i.id::text, 8), i.no_duplicates::text, COALESCE(pi.indisunique::text, ''),
			COALESCE((SELECT string_agg(at.name, ',' ORDER BY ia.position) FROM app.pg_index_attribute ia JOIN app.attribute at ON at.id = ia.attribute_id WHERE ia.pg_index_id = i.id), '')
		FROM app.pg_index i JOIN app.relation r ON r.id = i.relation_id JOIN app.module m ON m.id = r.module_id
		LEFT JOIN pg_class ic ON ic.relname = 'ind_' || i.id::text AND ic.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = m.name)
		LEFT JOIN pg_index pi ON pi.indexrelid = ic.oid
		WHERE m.name = $1 AND NOT i.primary_key ORDER BY 1, 2`,
		func(s []string) {
			cnt["Indexe"]++
			if s[3] == "" {
				add("Index fehlt: ind_%s auf %s.%s(%s)", s[1], mod, s[0], s[4])
			} else if s[2] != s[3] {
				add("Index ind_%s auf %s.%s(%s): Modell eindeutig=%s, Datenbank eindeutig=%s", s[1], mod, s[0], s[4], s[2], s[3])
			}
		}, mod); err != nil {
		return nil, "", err
	}
	if err := scanAll(ctx, pool, `
		SELECT t.relname, ic.relname, pg_get_indexdef(ic.oid)
		FROM pg_index pi JOIN pg_class ic ON ic.oid = pi.indexrelid JOIN pg_class t ON t.oid = pi.indrelid
		JOIN pg_namespace ns ON ns.oid = t.relnamespace
		WHERE ns.nspname = $1 AND ic.relname NOT LIKE 'ind\_%' AND ic.relname NOT LIKE 'pk\_%'
		AND t.relname NOT LIKE 'keys\_%' AND t.relname NOT LIKE '%\_record' ORDER BY 1, 2`,
		func(s []string) {
			add("Index ohne Modell: %s auf %s.%s – %s", s[1], mod, s[0], s[2])
		}, mod); err != nil {
		return nil, "", err
	}

	// functions: existence and code
	modelFnc := map[string]bool{}
	if err := scanAll(ctx, pool, `
		SELECT f.name, f.code_function, COALESCE((SELECT string_agg(p.prosrc, E'\n----\n') FROM pg_proc p
			WHERE p.pronamespace = (SELECT oid FROM pg_namespace WHERE nspname = m.name) AND p.proname = f.name), ''),
			(SELECT count(*) FROM pg_proc p WHERE p.pronamespace = (SELECT oid FROM pg_namespace WHERE nspname = m.name) AND p.proname = f.name)::text
		FROM app.pg_function f JOIN app.module m ON m.id = f.module_id WHERE m.name = $1 ORDER BY 1`,
		func(s []string) {
			cnt["Funktionen"]++
			modelFnc[s[0]] = true
			switch {
			case s[3] == "0":
				add("Funktion fehlt: %s.%s", mod, s[0])
			case s[3] != "1":
				add("Funktion %s.%s existiert %s-mal (Überladung ohne Modell)", mod, s[0], s[3])
			default:
				model := resolveCode(s[1], n)
				if normCode(model) != normCode(s[2]) {
					add("Code weicht ab: %s.%s ab Zeile %d (Datenbank ≠ Modell; funktion_zeigen zeigt den Datenbank-Stand)", mod, s[0], firstDiffLine(model, s[2]))
				}
			}
		}, mod); err != nil {
		return nil, "", err
	}
	if err := scanAll(ctx, pool, `
		SELECT p.proname FROM pg_proc p JOIN pg_namespace ns ON ns.oid = p.pronamespace WHERE ns.nspname = $1 ORDER BY 1`,
		func(s []string) {
			if !modelFnc[s[0]] {
				add("Funktion ohne Modell: %s.%s (von Hand angelegt?)", mod, s[0])
			}
		}, mod); err != nil {
		return nil, "", err
	}

	// triggers on the module's tables and module triggers on other tables
	modelTrg := map[string]bool{}
	if err := scanAll(ctx, pool, `
		SELECT t.id::text, rm.name || '.' || r.name, fm.name || '.' || f.name,
			COALESCE(tc.relname, ''), COALESCE(tns.nspname, ''), COALESCE(pf.proname, ''), COALESCE(pfn.nspname, ''), COALESCE(pt.tgenabled::text, '')
		FROM app.pg_trigger t JOIN app.module m ON m.id = t.module_id
		JOIN app.relation r ON r.id = t.relation_id JOIN app.module rm ON rm.id = r.module_id
		JOIN app.pg_function f ON f.id = t.pg_function_id JOIN app.module fm ON fm.id = f.module_id
		LEFT JOIN pg_trigger pt ON pt.tgname = 'trg_' || t.id::text AND NOT pt.tgisinternal
		LEFT JOIN pg_class tc ON tc.oid = pt.tgrelid LEFT JOIN pg_namespace tns ON tns.oid = tc.relnamespace
		LEFT JOIN pg_proc pf ON pf.oid = pt.tgfoid LEFT JOIN pg_namespace pfn ON pfn.oid = pf.pronamespace
		WHERE m.name = $1 ORDER BY 2, 3`,
		func(s []string) {
			cnt["Trigger"]++
			modelTrg["trg_"+s[0]] = true
			name := "trg_" + s[0][:8]
			switch {
			case s[7] == "":
				add("Trigger fehlt: %s auf %s → %s", name, s[1], s[2])
			case s[4]+"."+s[3] != s[1]:
				add("Trigger %s liegt auf %s.%s, Modell: %s", name, s[4], s[3], s[1])
			case s[6]+"."+s[5] != s[2]:
				add("Trigger %s ruft %s.%s, Modell: %s", name, s[6], s[5], s[2])
			case s[7] == "D":
				add("Trigger %s auf %s ist deaktiviert (ALTER TABLE … DISABLE TRIGGER)", name, s[1])
			}
		}, mod); err != nil {
		return nil, "", err
	}
	if err := scanAll(ctx, pool, `
		SELECT pt.tgname, c.relname, pfn.nspname || '.' || pf.proname, pt.tgenabled::text
		FROM pg_trigger pt JOIN pg_class c ON c.oid = pt.tgrelid JOIN pg_namespace ns ON ns.oid = c.relnamespace
		JOIN pg_proc pf ON pf.oid = pt.tgfoid JOIN pg_namespace pfn ON pfn.oid = pf.pronamespace
		WHERE ns.nspname = $1 AND NOT pt.tgisinternal
		AND NOT EXISTS (SELECT 1 FROM app.pg_trigger t WHERE 'trg_' || t.id::text = pt.tgname) ORDER BY 2, 1`,
		func(s []string) {
			tg := s[0]
			if modelTrg[tg] || strings.HasSuffix(tg, "_record") || strings.Contains(tg, "_db_sync_") {
				return
			}
			add("Trigger ohne Modell: %s auf %s.%s → %s", tg, mod, s[1], s[2])
		}, mod); err != nil {
		return nil, "", err
	}

	var parts []string
	for _, k := range []string{"Tabellen", "Spalten", "Fremdschlüssel", "Indexe", "Funktionen", "Trigger"} {
		parts = append(parts, fmt.Sprintf("%d %s", cnt[k], k))
	}
	return f, strings.Join(parts, ", "), nil
}

// frontendDrift reports frontend functions of a module with references to missing objects or call_backend calls whose
// argument count does not fit the backend signature (REI3 builds SELECT f($1..$n) from the passed arguments,
// spooler/spooler.go 38-44).
func frontendDrift(g *appGraph, mod string) []string {
	var out []string
	for k, j := range g.J {
		if j.Mod != mod {
			continue
		}
		for _, x := range j.Dangling {
			out = append(out, "Frontend-Funktion "+k[2:]+": Verweis ohne Ziel "+x)
		}
		for _, c := range j.Calls {
			if strings.Contains(c.Op, "PASST NICHT") {
				out = append(out, fmt.Sprintf("Frontend-Funktion %s: %scall_backend %s (%s)", k[2:], at(c.Line), c.To[2:], c.Op))
			}
		}
	}
	slices.Sort(out)
	return out
}
