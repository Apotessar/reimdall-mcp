package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Special fields: calendar/Gantt, Kanban, chart, map. Labels for the field tree and verifiable breaks.
//   - Calendar/Gantt only read (www/comps/calendar.js, gantt.js: data get only). Dates come from attributes at a
//     relation index of the field query; ICS publishes the base filters with a fixed login token and that login's
//     rights; filters on field values or variables are not available there (handler/ics_download/ics_download.go
//     62-78, 111-114), global limits icsDaysPre/icsDaysPost (121-128).
//   - Kanban writes when a card is dragged: the axis relationship attribute(s) and the sort attribute of the card
//     relation (www/comps/kanban.js 755-799); dragging/clicking needs U on join 0 and an open form (kanban.js 181, 510).
//   - Chart: ECharts option JSON; dataset rows are the visible columns in order (chart.js 159-177,
//     shared/column.js 27-32), series[].encode refers to those column positions.

// relAt returns SQL for the relation id at relation index idx of query q.
func relAt(q, idx string) string {
	return "COALESCE((SELECT j.relation_id FROM app.query_join j WHERE j.query_id = " + q + ".id AND j.index = " + idx + "), " +
		"CASE WHEN " + idx + " = 0 THEN " + q + ".relation_id END)"
}

func specialFields(ctx context.Context, pool *pgxpool.Pool, formID string) (map[string]string, []string, error) {
	labels := map[string]string{}
	var issues []string
	// Calendar / Gantt.
	if err := scanAll(ctx, pool, `
		SELECT c.field_id::text, left(c.field_id::text, 8), c.gantt::text, c.ics::text, c.days::text, c.date_range0::text, c.date_range1::text,
			c.index_date0::text, COALESCE(a0.name, '?'), COALESCE(a0.content_use::text, ''), COALESCE(a0.relation_id = `+relAt("q", "c.index_date0")+`, false)::text,
			c.index_date1::text, COALESCE(a1.name, '?'), COALESCE(a1.content_use::text, ''), COALESCE(a1.relation_id = `+relAt("q", "c.index_date1")+`, false)::text,
			COALESCE('_r' || c.index_color || '.' || ac.name, ''), COALESCE(r.name, '?')
		FROM app.field_calendar c JOIN app.field f ON f.id = c.field_id
		JOIN app.query q ON q.field_id = f.id LEFT JOIN app.relation r ON r.id = q.relation_id
		LEFT JOIN app.attribute a0 ON a0.id = c.attribute_id_date0 LEFT JOIN app.attribute a1 ON a1.id = c.attribute_id_date1
		LEFT JOIN app.attribute ac ON ac.id = c.attribute_id_color
		WHERE f.form_id = $1::uuid`,
		func(s []string) {
			kind := "Kalender"
			if s[2] == "true" {
				kind = "Gantt"
			}
			l := fmt.Sprintf("%s %s %s [Beginn _r%s.%s, Ende _r%s.%s", kind, s[1], s[16], s[7], s[8], s[11], s[12])
			if s[15] != "" {
				l += ", Farbe " + s[15]
			}
			if s[3] == "true" {
				l += fmt.Sprintf(", ICS-Veröffentlichung (−%s s/+%s s)", s[5], s[6])
			}
			labels[s[0]] = l + "]"
			for i, n := range []int{7, 11} {
				what := []string{"Beginn", "Ende"}[i]
				if s[n+3] != "true" {
					issues = append(issues, fmt.Sprintf("%s %s: %s-Attribut %s gehört nicht zur Relation an Index %s der Abfrage – der Kalender bleibt leer oder lädt nicht", kind, s[1], what, s[n+1], s[n]))
				}
				if u := s[n+2]; u != "date" && u != "datetime" {
					issues = append(issues, fmt.Sprintf("%s %s: %s-Attribut %s ist kein Datum (Verwendung %q)", kind, s[1], what, s[n+1], u))
				}
			}
			if s[3] == "true" {
				issues = append(issues, fmt.Sprintf("%s %s ist als ICS veröffentlicht: Abruf über eine feste Token-URL ohne Anmeldung, mit den Rechten des Benutzers, der das Token erzeugt hat; Filter auf Feldwerte oder Variablen wirken dort nicht", kind, s[1]))
			}
		}, formID); err != nil {
		return nil, nil, err
	}
	// Kanban.
	if err := scanAll(ctx, pool, `
		SELECT k.field_id::text, left(k.field_id::text, 8), k.relation_index_data::text,
			COALESCE((SELECT m.name || '.' || r.name FROM app.relation r JOIN app.module m ON m.id = r.module_id WHERE r.id = `+relAt("q", "k.relation_index_data")+`), '?'),
			k.relation_index_axis_x::text, COALESCE((SELECT m.name || '.' || r.name FROM app.relation r JOIN app.module m ON m.id = r.module_id WHERE r.id = `+relAt("q", "k.relation_index_axis_x")+`), '?'),
			COALESCE(k.relation_index_axis_y::text, ''), COALESCE((SELECT m.name || '.' || r.name FROM app.relation r JOIN app.module m ON m.id = r.module_id WHERE r.id = `+relAt("q", "k.relation_index_axis_y")+`), ''),
			COALESCE(sa.name, ''), COALESCE(sa.relation_id = `+relAt("q", "k.relation_index_data")+`, true)::text
		FROM app.field_kanban k JOIN app.field f ON f.id = k.field_id JOIN app.query q ON q.field_id = f.id
		LEFT JOIN app.attribute sa ON sa.id = k.attribute_id_sort
		WHERE f.form_id = $1::uuid`,
		func(s []string) {
			l := fmt.Sprintf("Kanban %s [Karten _r%s %s, Spalten _r%s %s", s[1], s[2], s[3], s[4], s[5])
			if s[6] != "" {
				l += fmt.Sprintf(", Zeilen _r%s %s", s[6], s[7])
			}
			if s[8] != "" {
				l += ", Sortierung " + s[8]
			}
			labels[s[0]] = l + "; Ziehen schreibt]"
			if s[9] != "true" {
				issues = append(issues, fmt.Sprintf("Kanban %s: Sortierattribut %s gehört nicht zur Kartenrelation %s", s[1], s[8], s[3]))
			}
		}, formID); err != nil {
		return nil, nil, err
	}
	// Chart: series encode against visible columns.
	cols := map[string][]string{}
	if err := scanAll(ctx, pool, `
		SELECT c.field_id::text, COALESCE('_r' || c.index || '.' || a.name, c.content::text) || COALESCE(' [' || c.aggregator::text || ']', '')
		FROM app."column" c JOIN app.field f ON f.id = c.field_id LEFT JOIN app.attribute a ON a.id = c.attribute_id
		WHERE f.form_id = $1::uuid AND f.content = 'chart' AND NOT c.hidden ORDER BY c.position`,
		func(s []string) { cols[s[0]] = append(cols[s[0]], s[1]) }, formID); err != nil {
		return nil, nil, err
	}
	if err := scanAll(ctx, pool, `
		SELECT c.field_id::text, left(c.field_id::text, 8), c.chart_option FROM app.field_chart c JOIN app.field f ON f.id = c.field_id
		WHERE f.form_id = $1::uuid`,
		func(s []string) {
			l, iss := chartSummary(s[1], s[2], cols[s[0]])
			labels[s[0]], issues = l, append(issues, iss...)
		}, formID); err != nil {
		return nil, nil, err
	}
	// Map layers.
	if err := scanAll(ctx, pool, `
		SELECT ml.field_id::text, left(ml.field_id::text, 8), string_agg(COALESCE(m.name || '.' || r.name || '.' || a.name, '?'), ', ' ORDER BY ml.position)
		FROM app.field_map_layer_data ml JOIN app.field f ON f.id = ml.field_id
		LEFT JOIN app.attribute a ON a.id = ml.attribute_id_data LEFT JOIN app.relation r ON r.id = a.relation_id LEFT JOIN app.module m ON m.id = r.module_id
		WHERE f.form_id = $1::uuid GROUP BY 1, 2`,
		func(s []string) { labels[s[0]] = "Karte " + s[1] + " [Ebenen " + s[2] + "]" }, formID); err != nil {
		return nil, nil, err
	}
	return labels, issues, nil
}

// chartSummary describes the series of an ECharts option and checks encode positions against the visible columns.
func chartSummary(id, option string, cols []string) (string, []string) {
	var o struct {
		Series []struct {
			Type   string         `json:"type"`
			Encode map[string]any `json:"encode"`
		} `json:"series"`
	}
	if err := json.Unmarshal([]byte(option), &o); err != nil {
		return "Diagramm " + id + " [Optionen kein gültiges JSON]", []string{"Diagramm " + id + ": Optionen sind kein gültiges JSON – das Diagramm wird nicht gezeigt"}
	}
	var series, issues []string
	col := func(v float64) string {
		i := int(v)
		if i < 0 {
			return "–"
		}
		if i >= len(cols) {
			issues = append(issues, fmt.Sprintf("Diagramm %s: encode verweist auf Spalte %d, sichtbar sind nur %d – die Serie bleibt leer", id, i, len(cols)))
			return fmt.Sprintf("Spalte %d fehlt", i)
		}
		return cols[i]
	}
	for _, s := range o.Series {
		var parts []string
		for _, k := range []string{"x", "y", "itemName", "value", "tooltip"} {
			switch v := s.Encode[k].(type) {
			case float64:
				parts = append(parts, k+"="+col(v))
			case []any:
				var ps []string
				for _, e := range v {
					if f, ok := e.(float64); ok {
						ps = append(ps, col(f))
					}
				}
				parts = append(parts, k+"="+strings.Join(ps, "+"))
			}
		}
		series = append(series, s.Type+"("+strings.Join(parts, " ")+")")
	}
	if len(series) == 0 {
		series = []string{"keine Serie"}
	}
	return "Diagramm " + id + " [" + strings.Join(series, "; ") + "]", issues
}

// Data fields with a relationship: options that decide what is saved (types_schema.go FieldDataRelationship):
// auto selection of records, outside-in (1:n shown from the other side), n:m via a second attribute, default records
// from presets. Returned as tree detail per field id.
func relFieldDetails(ctx context.Context, pool *pgxpool.Pool, formID string) (map[string]string, error) {
	out := map[string]string{}
	err := scanAll(ctx, pool, `
		SELECT r.field_id::text, concat_ws(', ',
			CASE WHEN r.attribute_id_nm IS NOT NULL THEN 'n:m über ' || COALESCE(nm.name, '?') END,
			CASE WHEN r.outside_in THEN 'von außen (1:n, Gegenseite)' END,
			CASE WHEN r.auto_select > 0 THEN 'wählt automatisch die ersten ' || r.auto_select
				WHEN r.auto_select < 0 THEN 'wählt automatisch die letzten ' || -r.auto_select END,
			CASE WHEN r.filter_quick THEN 'Schnellfilter' END,
			(SELECT 'vorbelegt mit Vorgabe ' || string_agg(p.name, ', ' ORDER BY p.name) FROM app.field_data_relationship_preset rp
				JOIN app.preset p ON p.id = rp.preset_id WHERE rp.field_id = r.field_id))
		FROM app.field_data_relationship r JOIN app.field f ON f.id = r.field_id
		LEFT JOIN app.attribute nm ON nm.id = r.attribute_id_nm
		WHERE f.form_id = $1::uuid`,
		func(s []string) {
			if s[1] != "" {
				out[s[0]] = s[1]
			}
		}, formID)
	return out, err
}
