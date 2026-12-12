package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// APIs: "a:modul.api" nodes, an entry point like a frontend function. REI3 handles
// GET/POST/DELETE per API (handler/api/api.go): GET reads the query, POST imports one record set via the
// query joins (data/data_import/data_import.go 252-257: new record only with apply_create → INSERT,
// existing record found by lookup only with apply_update → UPDATE), DELETE deletes the joins with
// apply_delete (handler/api/api_delete.go 78-84). Column functions (pg_function_id_call) are called on GET.

type gApi struct {
	Mod, Name, Info string   // Info: version, methods, limits
	Writes, Reads   []gEdge  // Writes.Op = INSERT/UPDATE/DELETE (trigger filter), Reads.Op = display note
	WNote           []string // per write: method and join index
	Calls           []gEdge  // column functions
	Roles           []string // roles with direct access (any access value allows all methods, handler/api/api.go 151)
}

func (a *gApi) label() string {
	r := "keine Rolle"
	if len(a.Roles) > 0 {
		r = "Rollen " + strings.Join(a.Roles, ", ")
	}
	return "API " + a.Mod + "." + a.Name + " [" + a.Info + "; " + r + "]"
}

func loadApis(ctx context.Context, pool *pgxpool.Pool, g *appGraph, fByID, rByID map[string]string) error {
	aByID := map[string]string{}
	methods := map[string][3]bool{}
	if err := scanAll(ctx, pool, `
		SELECT a.id::text, m.name, a.name, a.version::text, a.has_get::text, a.has_post::text, a.has_delete::text,
			a.limit_def::text, a.limit_max::text
		FROM app.api a JOIN app.module m ON m.id = a.module_id`,
		func(s []string) {
			k := "a:" + s[1] + "." + s[2]
			var ms []string
			for i, n := range []string{"GET", "POST", "DELETE"} {
				if s[4+i] == "true" {
					ms = append(ms, n)
				}
			}
			methods[k] = [3]bool{s[4] == "true", s[5] == "true", s[6] == "true"}
			g.A[k], aByID[s[0]] = &gApi{Mod: s[1], Name: s[2],
				Info: fmt.Sprintf("v%s, %s, Limit %s/max %s", s[3], strings.Join(ms, "/"), s[7], s[8])}, k
		}); err != nil {
		return err
	}
	if err := scanAll(ctx, pool, `
		SELECT q.api_id::text, j.index::text, j.relation_id::text, j.apply_create::text, j.apply_update::text, j.apply_delete::text
		FROM app.query_join j JOIN app.query q ON q.id = j.query_id WHERE q.api_id IS NOT NULL ORDER BY j.index`,
		func(s []string) {
			ak, rk := aByID[s[0]], rByID[s[2]]
			a := g.A[ak]
			if a == nil || rk == "" {
				return
			}
			m := methods[ak]
			join := "Join " + s[1]
			if m[0] {
				a.Reads = append(a.Reads, gEdge{To: rk, Op: "GET liest, " + join})
			}
			add := func(op, how string) {
				a.Writes, a.WNote = append(a.Writes, gEdge{To: rk, Op: op}), append(a.WNote, how)
				g.writers[rk] = append(g.writers[rk], gEdge{To: ak, Op: op})
			}
			if m[1] && s[3] != "true" && s[4] != "true" {
				a.Reads = append(a.Reads, gEdge{To: rk, Op: "POST verweist nur (kein Anlegen/Ändern), " + join})
			}
			if m[1] && s[3] == "true" {
				add("INSERT", "POST, "+join)
			}
			if m[1] && s[4] == "true" {
				add("UPDATE", "POST, "+join)
			}
			if m[2] && s[5] == "true" {
				add("DELETE", "DELETE, "+join)
			}
		}); err != nil {
		return err
	}
	if err := scanAll(ctx, pool, `
		SELECT ra.api_id::text, rm.name, ro.name FROM app.role_access ra JOIN app.role ro ON ro.id = ra.role_id
		JOIN app.module rm ON rm.id = ro.module_id WHERE ra.api_id IS NOT NULL ORDER BY 2, 3`,
		func(s []string) {
			if a := g.A[aByID[s[0]]]; a != nil {
				r := s[2]
				if s[1] != a.Mod {
					r = s[1] + "." + r
				}
				a.Roles = append(a.Roles, r)
			}
		}); err != nil {
		return err
	}
	return scanAll(ctx, pool, `
		SELECT c.api_id::text, c.pg_function_id_call::text FROM app."column" c
		WHERE c.api_id IS NOT NULL AND c.pg_function_id_call IS NOT NULL`,
		func(s []string) {
			ak, fk := aByID[s[0]], fByID[s[1]]
			if a := g.A[ak]; a != nil && fk != "" {
				a.Calls = append(a.Calls, gEdge{To: fk, Op: "Spaltenfunktion, GET"})
				g.callers[fk] = append(g.callers[fk], gEdge{To: ak, Op: "Spaltenfunktion"})
			}
		})
}
