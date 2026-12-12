package tools

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Data writes started from a form. REI3 writes per query join and its options:
//   - saving a form: new record only with apply_create, existing only with apply_update (www/comps/form.js 1784, 1857-1858);
//     deleting the record deletes the joins with apply_delete (form.js 1578-1586)
//   - list: delete selected rows per join with apply_delete (www/comps/list.js 1409-1423); bulk edit needs
//     apply_update on join 0 and an open_form of context bulk (list.js 816)
//   - CSV import of a list: all lines in one transaction with the user's rights, abort on the first failing line
//     (handler/csv_upload/csv_upload.go 173-227); records are matched by the query lookups (unique index) and
//     written like an API POST (data/data_import/data_import.go 252-257).
//   - Kanban: dragging writes the card relation (www/comps/kanban.js 181, 510, 755-799).
func loadFormWrites(ctx context.Context, pool *pgxpool.Pool, g *appGraph, oByID, rByID map[string]string) error {
	add := func(ok, rk, op, how string) {
		o := g.O[ok]
		if o == nil || rk == "" {
			return
		}
		o.Writes, o.WNote = append(o.Writes, gEdge{To: rk, Op: op}), append(o.WNote, how)
		g.writers[rk] = append(g.writers[rk], gEdge{To: ok, Op: op})
	}
	// Form record query.
	if err := scanAll(ctx, pool, `
		SELECT q.form_id::text, j.index::text, j.relation_id::text, j.apply_create::text, j.apply_update::text, j.apply_delete::text
		FROM app.query_join j JOIN app.query q ON q.id = j.query_id WHERE q.form_id IS NOT NULL ORDER BY j.index`,
		func(s []string) {
			ok, rk, join := oByID[s[0]], rByID[s[2]], "Join "+s[1]
			if s[3] == "true" {
				add(ok, rk, "INSERT", "Speichern neu, "+join)
			}
			if s[4] == "true" {
				add(ok, rk, "UPDATE", "Speichern, "+join)
			}
			if s[5] == "true" {
				add(ok, rk, "DELETE", "Löschen, "+join)
			}
		}); err != nil {
		return err
	}
	// Kanban: dragging a card updates its axis attribute(s) and sort attribute (needs U on join 0 and an open form).
	if err := scanAll(ctx, pool, `
		SELECT f.form_id::text, left(f.id::text, 8), (`+relAt("q", "k.relation_index_data")+`)::text
		FROM app.field_kanban k JOIN app.field f ON f.id = k.field_id JOIN app.query q ON q.field_id = f.id
		JOIN app.query_join j ON j.query_id = q.id AND j.index = 0 AND j.apply_update
		WHERE EXISTS (SELECT 1 FROM app.open_form o WHERE o.field_id = f.id)`,
		func(s []string) {
			add(oByID[s[0]], rByID[s[2]], "UPDATE", "Kanban "+s[1]+" Karte ziehen: Achse der gezogenen Karte, Sortierung aller Karten der Zielspalte")
		}); err != nil {
		return err
	}
	// List fields: delete, bulk edit, CSV import.
	return scanAll(ctx, pool, `
		SELECT f.form_id::text, left(f.id::text, 8), j.index::text, j.relation_id::text,
			j.apply_create::text, j.apply_update::text, j.apply_delete::text, l.csv_import::text,
			COALESCE((SELECT string_agg(m.name || '.' || fo.name, ', ') FROM app.open_form o
				JOIN app.form fo ON fo.id = o.form_id_open JOIN app.module m ON m.id = fo.module_id
				WHERE o.field_id = f.id AND o.context = 'bulk'), ''),
			COALESCE((SELECT 'Abgleich über ind_' || left(lk.pg_index_id::text, 8) FROM app.query_lookup lk
				WHERE lk.query_id = q.id AND lk.index = j.index), 'ohne Abgleich: immer neu')
		FROM app.field f JOIN app.field_list l ON l.field_id = f.id
		JOIN app.query q ON q.field_id = f.id JOIN app.query_join j ON j.query_id = q.id
		ORDER BY f.id, j.index`,
		func(s []string) {
			ok, rk, list, join := oByID[s[0]], rByID[s[3]], "Liste "+s[1], "Join "+s[2]
			if s[6] == "true" {
				add(ok, rk, "DELETE", list+" löschen, "+join)
			}
			if s[8] != "" && s[2] == "0" && s[5] == "true" {
				add(ok, rk, "UPDATE", fmt.Sprintf("%s Massenbearbeitung über %s, %s", list, s[8], join))
			}
			if s[7] == "true" {
				csv := fmt.Sprintf("%s CSV-Import, %s, %s, eine Transaktion", list, join, s[9])
				if s[4] == "true" {
					add(ok, rk, "INSERT", csv)
				}
				if s[5] == "true" && s[9] != "ohne Abgleich: immer neu" {
					add(ok, rk, "UPDATE", csv)
				}
			}
		})
}
