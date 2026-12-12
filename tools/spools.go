package tools

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type SpoolArgs struct {
	Target
	AlterMinuten int `json:"alter_minuten,omitempty" jsonschema:"Einträge gelten als hängend, wenn älter als diese Minuten (Standard 30)"`
}

type SpoolEntry struct {
	Spool       string   `json:"spool"`
	Bedeutung   string   `json:"bedeutung"`
	Anzahl      int64    `json:"anzahl"`
	Haengend    *int64   `json:"haengend,omitempty"` // nil when the table has no timestamp
	Aeltester   string   `json:"aeltester,omitempty"`
	MaxVersuche *int64   `json:"maxVersuche,omitempty"`
	Deutung     []string `json:"deutung,omitempty"`
}

type SpoolOut struct {
	Instanz   string            `json:"instanz"`
	Grenze    string            `json:"grenze"`
	Spools    []SpoolEntry      `json:"spools"`
	Deutungen map[string]string `json:"deutungen,omitempty"`
}

const spoolDesc = `Je Warteschlange (Mail, REST, Dateien, Dokumente, Codes, DB-Sync): wartende und hängende Einträge, Versuche. Nur Metadaten.`

func (d *Deps) AddSpools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "spools_haengend", Title: "Hängende Warteschlangen", Description: spoolDesc,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "spools_haengend", d.spools))
}

// spoolQueries: count, stuck (older than $1 seconds), oldest (unix s), max attempts. NULL where not available.
var spoolQueries = []struct{ name, meaning, sql string }{
	{"mail_spool", "Mails (ausgehend und eingehend zur Verarbeitung)",
		`SELECT count(*), count(*) FILTER (WHERE date < $1), min(date), max(attempt_count)::int8 FROM instance.mail_spool`},
	{"rest_spool", "ausgehende REST-Aufrufe",
		`SELECT count(*), count(*) FILTER (WHERE date_added < $1), min(date_added), max(attempt_count)::int8 FROM instance.rest_spool`},
	{"file_spool", "Dateiexporte/-importe",
		`SELECT count(*), count(*) FILTER (WHERE date < $1), min(date), NULL::int8 FROM instance.file_spool`},
	{"doc_spool", "Dokumenterzeugung", `SELECT count(*), NULL::int8, NULL::int8, NULL::int8 FROM instance.doc_spool WHERE $1::int8 IS NOT NULL`},
	{"code_spool", "Barcode-/QR-Erzeugung", `SELECT count(*), NULL::int8, NULL::int8, NULL::int8 FROM instance.code_spool WHERE $1::int8 IS NOT NULL`},
	{"db_sync_send_spool", "DB-Synchronisation (zu senden)",
		`SELECT count(*), count(*) FILTER (WHERE date_milli < $1::int8 * 1000), min(date_milli) / 1000, NULL::int8 FROM instance_db_sync.send_spool`},
}

func (d *Deps) spools(ctx context.Context, _ *mcp.CallToolRequest, a SpoolArgs) (*mcp.CallToolResult, SpoolOut, error) {
	out := SpoolOut{Instanz: a.Instanz, Spools: []SpoolEntry{}}
	pool, _, err := d.Ready(ctx, a.Instanz, "betrieb")
	if err != nil {
		return nil, out, err
	}
	minutes := a.AlterMinuten
	if minutes < 1 {
		minutes = 30
	}
	limit := time.Now().Add(-time.Duration(minutes) * time.Minute)
	out.Grenze = limit.Format(time.DateTime)
	ex := d.explainer()
	for _, q := range spoolQueries {
		e := SpoolEntry{Spool: q.name, Bedeutung: q.meaning, Deutung: ex.keys("spool:" + q.name)}
		var oldest *int64
		if err := pool.QueryRow(ctx, q.sql, limit.Unix()).Scan(&e.Anzahl, &e.Haengend, &oldest, &e.MaxVersuche); err != nil {
			return nil, out, err
		}
		if oldest != nil {
			e.Aeltester = fmtUnix(*oldest)
		}
		out.Spools = append(out.Spools, e)
	}
	out.Deutungen = ex.result()
	return nil, out, nil
}
