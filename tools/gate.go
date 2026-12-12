package tools

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Gate verdicts (concept REImdall.md 7.4, specification §9).
const (
	Approved = "freigegeben"
	Warning  = "warnung"
	Blocked  = "gesperrt"
)

type GateResult struct {
	Verdict        string `json:"urteil"`
	Reason         string `json:"grund"`
	Version        string `json:"version"`
	FeatureRelease string `json:"featureRelease,omitempty"`
	MaxTested      string `json:"maxGetestet,omitempty"`
}

// Gate identifies the feature release by catalog fingerprint and compares the
// version from /status with the package limits.
func (d *Deps) Gate(ctx context.Context, pool *pgxpool.Pool, st *Status) GateResult {
	r := GateResult{Verdict: Blocked, Version: st.Version}
	for fr, p := range d.Packages {
		ok := true
		for _, f := range p.Fingerprint {
			var exists bool
			schema, rel, _ := strings.Cut(f.Name, ".")
			err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname = $1 AND c.relname = $2)`, schema, rel).Scan(&exists)
			if err != nil { // a wrong password must not read as "no matching package"
				r.Reason = "Datenbank nicht abfragbar (Dienst, Adresse, Rolle oder Passwort in config.json prüfen)"
				var pe *pgconn.PgError
				if errors.As(err, &pe) {
					r.Reason += ", SQLSTATE " + pe.Code
				}
				return r
			}
			if exists != f.Expect {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		r.FeatureRelease, r.MaxTested = fr, p.Rei3.MaxTested
		v := short(st.Version)
		switch {
		case !strings.HasPrefix(v+".", fr+"."):
			r.Reason = fmt.Sprintf("Datenbank zeigt %s, /status meldet %s", fr, st.Version)
		case less(v, p.Rei3.MinVersion):
			r.Reason = "älter als " + p.Rei3.MinVersion
		case less(p.Rei3.MaxTested, v):
			r.Verdict, r.Reason = Warning, fmt.Sprintf("neuerer Minor-Stand als getestet (%s)", p.Rei3.MaxTested)
		default:
			r.Verdict, r.Reason = Approved, "getestet"
		}
		return r
	}
	r.Reason = "kein Versionspaket passt zum Datenbankkatalog (neues oder zu altes Feature-Release)"
	return r
}

// short turns "3.13.5.7244" into "3.13.5".
func short(v string) string {
	p := strings.Split(v, ".")
	if len(p) > 3 {
		p = p[:3]
	}
	return strings.Join(p, ".")
}

// less compares dotted numeric versions.
func less(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x < y
		}
	}
	return len(pa) < len(pb)
}
