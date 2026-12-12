package tools

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Target names the REI3 instance a tool works on. REImdall serves exactly one instance
// (config.CheckInstances), so the name is not a tool parameter: Audited fills it in.
type Target struct {
	Instanz string `json:"-"`
}

func (t *Target) setInstance(name string) { t.Instanz = name }

// inputSchema is the input schema of a tool with fixed value lists (enum) for some parameters,
// so models pick valid values instead of guessing (O4). Array parameters get the enum on their items.
func inputSchema[In any](enums map[string][]string) *jsonschema.Schema {
	s, err := jsonschema.For[In](nil)
	if err != nil {
		panic(err)
	}
	for name, vals := range enums {
		p := s.Properties[name]
		if p == nil {
			panic("inputSchema: no parameter " + name)
		}
		if p.Items != nil {
			p = p.Items
		}
		for _, v := range vals {
			p.Enum = append(p.Enum, v)
		}
	}
	return s
}

// Instance returns the name of the one configured REI3 instance.
func (d *Deps) Instance() string {
	if len(d.Cfg.Instances) == 0 {
		return ""
	}
	return d.Cfg.Instances[0].Name
}

type gateEntry struct {
	res GateResult
	at  time.Time
}

const gateTTL = time.Minute

// Ready returns a pool for the profile once the version gate allows access.
// A blocked instance yields an error, which the SDK turns into isError: true.
func (d *Deps) Ready(ctx context.Context, instance, profile string) (*pgxpool.Pool, GateResult, error) {
	if c, ok := callerFrom(ctx); !ok || !slices.Contains(c.Profiles, profile) {
		return nil, GateResult{}, fmt.Errorf("kein Zugriff auf Profil %s", profile)
	}
	return d.gatedPool(ctx, instance, profile)
}

// gatedPool is Ready without the caller check, for server-internal work such as the change watcher.
func (d *Deps) gatedPool(ctx context.Context, instance, profile string) (*pgxpool.Pool, GateResult, error) {
	if _, err := d.Cfg.Instance(instance); err != nil {
		return nil, GateResult{}, err
	}
	pool, err := d.Pool(ctx, instance, profile)
	if err != nil {
		return nil, GateResult{}, err
	}
	d.mu.Lock()
	e, ok := d.gates[instance]
	d.mu.Unlock()
	if !ok || time.Since(e.at) > gateTTL {
		st, err := d.FetchStatus(ctx, instance)
		if err != nil {
			return nil, GateResult{}, fmt.Errorf("REI3 /status nicht erreichbar: %w", err)
		}
		e = gateEntry{d.Gate(ctx, pool, st), time.Now()}
		d.mu.Lock()
		d.gates[instance] = e
		d.mu.Unlock()
	}
	if e.res.Verdict == Blocked {
		return nil, e.res, fmt.Errorf("Instanz %s gesperrt: %s (Version %s)", instance, e.res.Reason, e.res.Version)
	}
	return pool, e.res, nil
}

// scanAll runs a query and passes every row as strings to fn; NULL becomes "".
func scanAll(ctx context.Context, pool *pgxpool.Pool, sql string, fn func([]string), args ...any) error {
	rows, err := pool.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return err
		}
		s := make([]string, len(vals))
		for i, v := range vals {
			if v != nil { // NULL stays ""
				s[i] = fmt.Sprint(v)
			}
		}
		fn(s)
	}
	return rows.Err()
}

// checkModule returns an error naming all modules if mod does not exist, so a typo never reads as
// "nothing found".
func checkModule(ctx context.Context, pool *pgxpool.Pool, mod string) error {
	var mods []string
	if err := scanAll(ctx, pool, `SELECT name FROM app.module ORDER BY 1`, func(s []string) { mods = append(mods, s[0]) }); err != nil {
		return err
	}
	if slices.Contains(mods, mod) {
		return nil
	}
	if mod == "instance" || mod == "app" {
		return fmt.Errorf("%s ist kein Modul, sondern ein REI3-eigenes Schema: Funktionen zeigt funktion_zeigen modul=instance, Einstellungen sowie LDAP, OAuth und Mail-Konten (bereich=verbindungen) einstellungen_zeigen; Benutzer nur die Admin-Oberfläche", mod)
	}
	return fmt.Errorf("Modul %q nicht gefunden; Module: %s", mod, strings.Join(mods, ", "))
}

// dateMinute is time.DateTime without seconds (output and input of times).
const dateMinute = "2006-01-02 15:04"

// parseSince accepts "24h", "7d", "30m" or a date/time like "2026-12-09" / "2026-12-09 14:00".
func parseSince(s string, def time.Duration) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Now().Add(-def), nil
	}
	if n := len(s); n > 1 {
		if v, err := strconv.Atoi(s[:n-1]); err == nil {
			switch s[n-1] {
			case 'm':
				return time.Now().Add(-time.Duration(v) * time.Minute), nil
			case 'h':
				return time.Now().Add(-time.Duration(v) * time.Hour), nil
			case 'd':
				return time.Now().AddDate(0, 0, -v), nil
			}
		}
	}
	for _, layout := range []string{time.DateTime, dateMinute, time.DateOnly, time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("Zeitangabe %q nicht verstanden (Beispiele: 24h, 7d, 2026-12-09 14:00)", s)
}

func fmtUnix(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).Format(time.DateTime)
}

func fmtMilli(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Format(time.DateTime)
}

// short8 shortens a UUID to its first 8 hex digits (accepted again by objekt_zeigen/objekt_aufloesen).
func short8(id string) string {
	if len(id) >= 8 {
		return id[:8]
	}
	return id
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + " …[gekürzt]"
}
