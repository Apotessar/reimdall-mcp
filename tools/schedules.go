package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type ScheduleArgs struct {
	Target
	Toleranz float64 `json:"toleranz,omitempty" jsonschema:"Überfällig, wenn der letzte Erfolg älter als Intervall x Toleranz ist (Standard 2, mindestens 1)"`
	Alle     bool    `json:"alle,omitempty" jsonschema:"true: alle Zeitpläne und System-Tasks mit letztem Lauf unter zeitplaene, nicht nur die auffälligen"`
	Modul    string  `json:"modul,omitempty" jsonschema:"Nur Zeitpläne dieses Moduls (ohne System-Tasks)"`
}

type ScheduleEntry struct {
	Art            string   `json:"art"` // modul | system
	Name           string   `json:"name"`
	Modul          string   `json:"modul,omitempty"`
	Knoten         string   `json:"knoten,omitempty"` // per-node system tasks
	Intervall      string   `json:"intervall"`
	LetzterVersuch string   `json:"letzterVersuch,omitempty"`
	LetzterErfolg  string   `json:"letzterErfolg,omitempty"`
	Befund         string   `json:"befund"` // scheitert | ueberfaellig | nie_gelaufen | ok
	Deutung        []string `json:"deutung,omitempty"`
}

type ScheduleOut struct {
	Instanz    string            `json:"instanz"`
	Geprueft   int               `json:"geprueft"`
	Auffaellig []ScheduleEntry   `json:"auffaellig"`
	Zeitplaene []ScheduleEntry   `json:"zeitplaene,omitempty"` // with alle: every schedule
	Hinweis    string            `json:"hinweis"`
	Deutungen  map[string]string `json:"deutungen,omitempty"`
}

const scheduleDesc = `Zeitgesteuerte Funktionen und System-Tasks, die scheitern, überfällig sind oder nie erfolgreich liefen; ` +
	`mit alle=true alle mit letztem Versuch und Erfolg, mit modul nur die eines Moduls. ` +
	`Ursache meist im Log: log_suche mit kontext=scheduler und text=<Name>.`

func (d *Deps) AddSchedules(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "zeitplaene_ueberfaellig", Title: "Überfällige Zeitpläne", Description: scheduleDesc,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "zeitplaene_ueberfaellig", d.schedules))
}

var intervalSeconds = map[string]int64{
	"seconds": 1, "minutes": 60, "hours": 3600, "days": 86400, "weeks": 7 * 86400, "months": 31 * 86400, "years": 366 * 86400,
}

func (d *Deps) schedules(ctx context.Context, _ *mcp.CallToolRequest, a ScheduleArgs) (*mcp.CallToolResult, ScheduleOut, error) {
	out := ScheduleOut{Instanz: a.Instanz, Auffaellig: []ScheduleEntry{},
		Hinweis: "Einmalige Zeitpläne gelten nur als auffällig, wenn sie scheitern. Ein nie gelaufener System-Task zählt ab Start des Knotens."}
	pool, _, err := d.Ready(ctx, a.Instanz, "betrieb")
	if err != nil {
		return nil, out, err
	}
	if a.Modul != "" {
		if err := checkModule(ctx, pool, a.Modul); err != nil {
			return nil, out, err
		}
	}
	tol := a.Toleranz
	if tol < 1 {
		tol = 2
	}
	// Module schedules and cluster-master tasks keep their state in instance.schedule;
	// other system tasks per node in instance_cluster.node_schedule (scheduler.go).
	// embedded_only tasks only run with the embedded database and are skipped.
	// A system task that never ran counts from when the node loaded its schedules (scheduler/scheduler.go 332-336), hence date_started.
	rows, err := pool.Query(ctx, `
		SELECT 'modul', f.name, m.name, '', ps.interval_type::text, ps.interval_value::int8,
		       s.date_attempt, s.date_success, 0::int8
		FROM instance.schedule s
		JOIN app.pg_function_schedule ps ON ps.id = s.pg_function_schedule_id
		JOIN app.pg_function f ON f.id = ps.pg_function_id
		JOIN app.module m ON m.id = f.module_id
		UNION ALL
		SELECT 'system', t.name, '', '', 'seconds', t.interval_seconds::int8, s.date_attempt, s.date_success,
		       COALESCE((SELECT max(date_started) FROM instance_cluster.node WHERE cluster_master AND running), 0)
		FROM instance.task t JOIN instance.schedule s ON s.task_name = t.name
		WHERE t.active AND NOT t.embedded_only AND t.cluster_master_only
		UNION ALL
		SELECT 'system', t.name, '', n.name, 'seconds', t.interval_seconds::int8,
		       COALESCE(ns.date_attempt, 0), COALESCE(ns.date_success, 0), n.date_started
		FROM instance.task t JOIN instance.schedule s ON s.task_name = t.name
		CROSS JOIN instance_cluster.node n
		LEFT JOIN instance_cluster.node_schedule ns ON ns.schedule_id = s.id AND ns.node_id = n.id
		WHERE t.active AND NOT t.embedded_only AND NOT t.cluster_master_only AND n.running
		ORDER BY 1, 3, 2, 4`)
	if err != nil {
		return nil, out, err
	}
	defer rows.Close()
	now := time.Now().Unix()
	for rows.Next() {
		var e ScheduleEntry
		var unit string
		var value, attempt, success, started int64
		if err := rows.Scan(&e.Art, &e.Name, &e.Modul, &e.Knoten, &unit, &value, &attempt, &success, &started); err != nil {
			return nil, out, err
		}
		if a.Modul != "" && e.Modul != a.Modul {
			continue
		}
		out.Geprueft++
		e.LetzterVersuch, e.LetzterErfolg = fmtUnix(attempt), fmtUnix(success)
		interval := value * intervalSeconds[unit]
		e.Intervall = humanInterval(unit, value, interval)
		due := func(since int64) bool { return interval > 0 && float64(now-since) > float64(interval)*tol }
		switch {
		case attempt > success:
			e.Befund = "scheitert"
		case unit == "once":
			e.Befund = "ok"
		case success == 0 && attempt == 0 && (started == 0 || due(started)):
			e.Befund = "nie_gelaufen"
		case success > 0 && due(success):
			e.Befund = "ueberfaellig"
		default:
			e.Befund = "ok"
		}
		if a.Alle {
			out.Zeitplaene = append(out.Zeitplaene, e)
		}
		if e.Befund != "ok" {
			out.Auffaellig = append(out.Auffaellig, e)
		}
	}
	ex := d.explainer()
	for i, e := range out.Auffaellig {
		b := "befund:" + e.Befund
		if e.Befund == "scheitert" && e.Intervall == "einmalig" {
			b = "befund:scheitert_einmalig"
		}
		out.Auffaellig[i].Deutung = ex.keys(b, "task:"+e.Name)
	}
	out.Deutungen = ex.result()
	return nil, out, rows.Err()
}

func humanInterval(unit string, value, seconds int64) string {
	switch {
	case unit == "once":
		return "einmalig"
	case unit != "seconds":
		return fmt.Sprintf("%d %s", value, unit)
	case seconds%86400 == 0:
		return fmt.Sprintf("%d Tag(e)", seconds/86400)
	case seconds%3600 == 0:
		return fmt.Sprintf("%d Stunde(n)", seconds/3600)
	case seconds%60 == 0:
		return fmt.Sprintf("%d Minute(n)", seconds/60)
	}
	return fmt.Sprintf("%d Sekunde(n)", seconds)
}
