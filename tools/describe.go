package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Documentation helpers: the builder title/description of an object (app.caption) and the model objects
// behind bare UUIDs in code (e.g. form paths in mail links).

// captionText returns the captions of one object per content type, e.g. {"pgFunctionTitle": "de_de: …"};
// col is the caption column (pg_function_id, js_function_id, …). Missing types map to "(leer)".
func captionText(ctx context.Context, pool *pgxpool.Pool, col, id string, contents ...string) (map[string]string, error) {
	out := map[string]string{}
	for _, c := range contents {
		out[c] = "(leer)"
	}
	per := map[string][]string{}
	err := scanAll(ctx, pool, `SELECT content::text, language_code, value FROM app.caption
		WHERE `+col+` = $1::uuid AND content::text = ANY($2) AND value <> '' ORDER BY 1, 2`,
		func(s []string) { per[s[0]] = append(per[s[0]], s[1]+": "+clip(s[2], 1500)) }, id, contents)
	for c, v := range per {
		out[c] = strings.Join(v, " | ")
	}
	return out, err
}

// uuidRefs lists the bare UUIDs in code with line numbers and the model object they name.
func uuidRefs(ctx context.Context, pool *pgxpool.Pool, code string) ([]string, error) {
	lines := map[string][]int{}
	var order []string
	for i, l := range strings.Split(code, "\n") {
		for _, id := range reUUID.FindAllString(strings.ToLower(l), -1) {
			if _, ok := lines[id]; !ok {
				order = append(order, id)
			}
			if !slices.Contains(lines[id], i+1) {
				lines[id] = append(lines[id], i+1)
			}
		}
	}
	if len(order) == 0 {
		return nil, nil
	}
	names, err := entityNamesIDs(ctx, pool, order)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range order {
		var ls []string
		for _, n := range lines[id] {
			ls = append(ls, fmt.Sprint(n))
		}
		n, ok := names[id]
		if !ok {
			n = "kein Objekt im Modell (gelöscht, Datensatz-ID oder fremd)"
		}
		out = append(out, fmt.Sprintf("%s (Z.%s) = %s", id[:8], strings.Join(ls, ", "), n))
	}
	return out, nil
}
