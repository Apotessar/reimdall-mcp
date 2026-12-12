package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type InstanceArgs struct {
	Target
}

type Node struct {
	Name         string `json:"name"`
	Hostname     string `json:"hostname"`
	Master       bool   `json:"master"`
	Laeuft       bool   `json:"laeuft"`
	Gestartet    string `json:"gestartet"`
	LetzterCheck string `json:"letzterCheckIn"`
	SpeicherMB   int32  `json:"speicherMB"`
}

type StatusOut struct {
	Instanz          string            `json:"instanz"`
	Version          string            `json:"version"`
	Wartungsmodus    bool              `json:"wartungsmodus"`
	BuilderModus     bool              `json:"builderModus"`
	LizenzAktiv      bool              `json:"lizenzAktiv"`
	LizenzVerwendet  bool              `json:"lizenzVerwendet"`
	Versionsfreigabe GateResult        `json:"versionsfreigabe"`
	Zeitzone         string            `json:"zeitzone"` // all times are local time of the REI3 host
	Datenbank        string            `json:"datenbankGroesse,omitempty"`
	Sperren          string            `json:"wartendeSperren"`
	Knoten           []Node            `json:"knoten"`
	Deutung          []string          `json:"deutung,omitempty"`
	Deutungen        map[string]string `json:"deutungen,omitempty"`
}

const statusDesc = `Version, Wartungs- und Builder-Modus, Größe der Datenbank, Knoten und Versionsfreigabe der Instanz. Wartungs- und Builder-Modus sind normale Arbeitszustände. ` +
	`„gesperrt“ = Feature-Release unbekannt, die anderen Werkzeuge verweigern dann den Dienst.`

func (d *Deps) AddStatus(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "status_abrufen",
		Title:       "REI3-Status",
		Description: statusDesc,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "status_abrufen", d.status))
}

func (d *Deps) status(ctx context.Context, _ *mcp.CallToolRequest, a InstanceArgs) (*mcp.CallToolResult, StatusOut, error) {
	out := StatusOut{Instanz: a.Instanz, Zeitzone: time.Now().Format("MST (-07:00)")}
	e := d.explainer()
	if _, err := d.Cfg.Instance(a.Instanz); err != nil {
		return nil, out, err
	}
	st, err := d.FetchStatus(ctx, a.Instanz)
	if err != nil {
		return nil, out, fmt.Errorf("REI3 /status nicht erreichbar: %w", err)
	}
	out.Version, out.Wartungsmodus, out.BuilderModus = st.Version, st.MaintenanceMode, st.BuilderMode
	out.LizenzAktiv, out.LizenzVerwendet = st.LicenseActive, st.LicenseUsed
	if st.MaintenanceMode {
		out.Deutung = append(out.Deutung, e.keys("status:wartungsmodus")...)
	}
	if st.BuilderMode {
		out.Deutung = append(out.Deutung, e.keys("status:builder")...)
	}
	switch {
	case !st.LicenseUsed:
		out.Deutung = append(out.Deutung, e.keys("status:lizenz_ohne")...)
	case !st.LicenseActive:
		out.Deutung = append(out.Deutung, e.keys("status:lizenz_abgelaufen")...)
	}

	pool, err := d.Pool(ctx, a.Instanz, "betrieb")
	if err != nil {
		return nil, out, err
	}
	out.Versionsfreigabe = d.Gate(ctx, pool, st)

	if out.Datenbank, err = databaseSize(ctx, pool); err != nil {
		return nil, out, err
	}
	if out.Sperren, err = waitingLocks(ctx, pool); err != nil {
		return nil, out, err
	}
	// Node table is read only when the gate knows this feature release.
	if out.Versionsfreigabe.Verdict != Blocked {
		rows, err := pool.Query(ctx, `SELECT name, hostname, cluster_master, running, date_started, date_check_in, stat_memory
			FROM instance_cluster.node ORDER BY name`)
		if err != nil {
			return nil, out, err
		}
		out.Knoten, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Node, error) {
			var n Node
			var started, checkIn int64
			err := r.Scan(&n.Name, &n.Hostname, &n.Master, &n.Laeuft, &started, &checkIn, &n.SpeicherMB)
			n.Gestartet, n.LetzterCheck = fmtUnix(started), fmtUnix(checkIn)
			if n.Laeuft && checkIn > 0 && time.Since(time.Unix(checkIn, 0)) > 5*time.Minute {
				out.Deutung = append(out.Deutung, e.keys("status:knoten_still")...)
			}
			return n, err
		})
		if err != nil {
			return nil, out, err
		}
	}
	out.Deutungen = e.result()
	return nil, out, nil
}
