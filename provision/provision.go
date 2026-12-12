// Package provision creates and verifies REImdall's read-only PostgreSQL roles
// (concept REImdall.md 5.3a). plan only prints SQL; apply/rotate/remove are run by
// the DBA on the database server as "postgres"; check is run as the read role itself.
//
// Per profile: one group role "reimdall_<profile>" (NOLOGIN) carrying the column grants
// from the version package, and two login roles "_1"/"_2" for blue/green rotation.
package provision

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"reimdall/versionpkg"
)

const (
	ValidDays       = 90
	connectionLimit = 5
)

func Group(profile string) string        { return "reimdall_" + profile }
func Login(profile string, n int) string { return fmt.Sprintf("reimdall_%s_%d", profile, n) }

// Credential is a freshly set password; it is shown once and never stored by REImdall.
type Credential struct {
	Role, Password string
	ValidUntil     time.Time
}

func ident(s string) string { return pgx.Identifier{s}.Sanitize() }

func qualified(table string) string {
	return pgx.Identifier(strings.SplitN(table, ".", 2)).Sanitize()
}

func literal(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Plan returns the idempotent SQL that apply executes. It contains no passwords.
func Plan(p *versionpkg.Package, profiles []string) []string {
	var sql []string
	attrs := "NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS"
	createIfMissing := func(role, opts string) string {
		return fmt.Sprintf("DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = %s) THEN CREATE ROLE %s %s; END IF; END $$",
			literal(role), ident(role), opts)
	}
	for _, prof := range profiles {
		g := Group(prof)
		sql = append(sql, "-- profile "+prof, createIfMissing(g, "NOLOGIN NOINHERIT "+attrs))
		for n := 1; n <= 2; n++ {
			l := Login(prof, n)
			sql = append(sql,
				createIfMissing(l, fmt.Sprintf("NOLOGIN INHERIT %s CONNECTION LIMIT %d", attrs, connectionLimit)),
				fmt.Sprintf("GRANT %s TO %s", ident(g), ident(l)),
				fmt.Sprintf("ALTER ROLE %s SET default_transaction_read_only = on", ident(l)),
				fmt.Sprintf("ALTER ROLE %s SET statement_timeout = '30s'", ident(l)),
				fmt.Sprintf("ALTER ROLE %s SET lock_timeout = '2s'", ident(l)),
				fmt.Sprintf("ALTER ROLE %s SET idle_in_transaction_session_timeout = '60s'", ident(l)),
				fmt.Sprintf("ALTER ROLE %s SET search_path = ''", ident(l)))
		}
		// Revoke everything in every schema first: the allow-list is the only source of access.
		sql = append(sql, fmt.Sprintf(`DO $$ DECLARE s text; BEGIN
  FOR s IN SELECT nspname FROM pg_namespace WHERE nspname NOT IN ('pg_catalog','information_schema') AND nspname NOT LIKE 'pg_toast%%' AND nspname NOT LIKE 'pg_temp%%' LOOP
    EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA %%I FROM %%I', s, %[1]s);
    EXECUTE format('REVOKE ALL ON SCHEMA %%I FROM %%I', s, %[1]s);
  END LOOP;
  EXECUTE format('GRANT CONNECT ON DATABASE %%I TO %%I', current_database(), %[1]s);
END $$`, literal(g)))
		schemas := map[string]bool{}
		for _, t := range p.Tables(prof) {
			schemas[strings.SplitN(t, ".", 2)[0]] = true
		}
		for _, s := range slices.Sorted(maps.Keys(schemas)) {
			sql = append(sql, fmt.Sprintf("GRANT USAGE ON SCHEMA %s TO %s", ident(s), ident(g)))
		}
		for _, t := range p.Tables(prof) {
			cols := make([]string, 0, len(p.Inventory[prof][t]))
			for _, c := range p.Inventory[prof][t] {
				cols = append(cols, ident(c))
			}
			sql = append(sql, fmt.Sprintf("GRANT SELECT (%s) ON %s TO %s", strings.Join(cols, ", "), qualified(t), ident(g)))
		}
	}
	return sql
}

// Apply executes the plan in one transaction and activates login role 1 of every
// profile that has no active login yet. Returned credentials must be put into config.json.
func Apply(ctx context.Context, conn *pgx.Conn, p *versionpkg.Package, profiles []string) ([]Credential, error) {
	var creds []Credential
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		for _, s := range Plan(p, profiles) {
			if strings.HasPrefix(s, "--") {
				continue
			}
			if _, err := tx.Exec(ctx, s); err != nil {
				return fmt.Errorf("%w\nSQL: %s", err, s)
			}
		}
		for _, prof := range profiles {
			active, err := activeLogins(ctx, tx, prof)
			if err != nil {
				return err
			}
			if len(active) == 0 {
				c, err := enable(ctx, tx, Login(prof, 1))
				if err != nil {
					return err
				}
				creds = append(creds, c)
			}
		}
		return nil
	})
	return creds, err
}

// Rotate step 1 (finish=false): give the inactive login role a new password and enable it.
// Rotate step 2 (finish=true, after config.json points to the new role): disable the old one.
// Open sessions of the old role are not terminated, so the switch causes no disconnect.
func Rotate(ctx context.Context, conn *pgx.Conn, profile string, finish bool) ([]Credential, error) {
	var creds []Credential
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		active, err := activeLogins(ctx, tx, profile)
		if err != nil {
			return err
		}
		switch {
		case !finish && len(active) == 1:
			other := Login(profile, 1)
			if active[0] == other {
				other = Login(profile, 2)
			}
			c, err := enable(ctx, tx, other)
			creds = append(creds, c)
			return err
		case finish && len(active) == 2:
			// The role with the earlier expiry is the old one.
			var old string
			if err := tx.QueryRow(ctx, `SELECT rolname FROM pg_roles WHERE rolname = ANY($1) ORDER BY rolvaliduntil NULLS FIRST LIMIT 1`, active).Scan(&old); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, fmt.Sprintf("ALTER ROLE %s NOLOGIN PASSWORD NULL", ident(old)))
			return err
		default:
			return fmt.Errorf("profile %s: %d active login roles; rotate expects 1, rotate -finish expects 2", profile, len(active))
		}
	})
	return creds, err
}

// Remove drops all REImdall roles of the given profiles from the cluster.
func Remove(ctx context.Context, conn *pgx.Conn, profiles []string) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		for _, prof := range profiles {
			for _, r := range []string{Login(prof, 1), Login(prof, 2), Group(prof)} {
				var exists bool
				if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", r).Scan(&exists); err != nil {
					return err
				}
				if !exists {
					continue
				}
				for _, s := range []string{"DROP OWNED BY " + ident(r), "DROP ROLE " + ident(r)} {
					if _, err := tx.Exec(ctx, s); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

func activeLogins(ctx context.Context, tx pgx.Tx, profile string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT rolname FROM pg_roles WHERE rolname = ANY($1) AND rolcanlogin ORDER BY rolname`,
		[]string{Login(profile, 1), Login(profile, 2)})
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func enable(ctx context.Context, tx pgx.Tx, role string) (Credential, error) {
	pw, verifier, err := NewPassword()
	if err != nil {
		return Credential{}, err
	}
	until := time.Now().AddDate(0, 0, ValidDays).UTC()
	// Only the SCRAM verifier reaches the server, so no plain text can end up in its log.
	_, err = tx.Exec(ctx, fmt.Sprintf("ALTER ROLE %s LOGIN PASSWORD %s VALID UNTIL %s",
		ident(role), literal(verifier), literal(until.Format(time.RFC3339))))
	return Credential{Role: role, Password: pw, ValidUntil: until}, err
}

// NewPassword returns a random password (32 bytes) and its SCRAM-SHA-256 verifier
// in PostgreSQL's format: SCRAM-SHA-256$<iter>:<salt>$<StoredKey>:<ServerKey>.
func NewPassword() (password, verifier string, err error) {
	raw := make([]byte, 32)
	salt := make([]byte, 16)
	if _, err = rand.Read(raw); err != nil {
		return
	}
	if _, err = rand.Read(salt); err != nil {
		return
	}
	password = base64.RawURLEncoding.EncodeToString(raw)
	verifier, err = ScramVerifier(password, salt, 4096)
	return
}

func ScramVerifier(password string, salt []byte, iter int) (string, error) {
	salted, err := pbkdf2.Key(sha256.New, password, salt, iter, sha256.Size)
	if err != nil {
		return "", err
	}
	mac := func(key []byte, msg string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	stored := sha256.Sum256(mac(salted, "Client Key"))
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", iter, b64(salt), b64(stored[:]), b64(mac(salted, "Server Key"))), nil
}

// Finding is one deviation reported by Check.
type Finding struct {
	Kind, Object, Detail string
}

// Check runs as the read role itself and verifies the effective rights:
// every allow-listed column is readable, nothing else in any schema is,
// every denied object fails with "permission denied", and the session is read-only.
func Check(ctx context.Context, conn *pgx.Conn, p *versionpkg.Package, profile string) ([]Finding, error) {
	var out []Finding
	add := func(kind, obj, detail string) { out = append(out, Finding{kind, obj, detail}) }

	var ro string
	if err := conn.QueryRow(ctx, "SHOW default_transaction_read_only").Scan(&ro); err != nil {
		return nil, err
	}
	if ro != "on" {
		add("not-read-only", "session", "default_transaction_read_only = "+ro)
	}

	allowed := map[string]bool{}
	for t, cols := range p.Inventory[profile] {
		for _, c := range cols {
			allowed[t+"."+c] = true
		}
	}

	// Effective column privileges across all non-system schemas (pg_catalog is readable by everyone).
	rows, err := conn.Query(ctx, `
		SELECT n.nspname || '.' || c.relname || '.' || a.attname,
		       has_column_privilege(c.oid, a.attnum, 'SELECT')
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE c.relkind IN ('r','p','v','m','f')
		  AND n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_toast%'`)
	if err != nil {
		return nil, err
	}
	// For review every column of the REI3 model (schema app) is granted or explicitly denied,
	// so a new REI3 table or column shows up here instead of silently staying unreadable.
	denied := map[string]bool{}
	for _, d := range p.DenyList {
		if d.DeniedFor(profile) {
			denied[d.Object] = true
		}
	}
	modelComplete := profile == "review"
	seen := map[string]bool{}
	for rows.Next() {
		var col string
		var can bool
		if err := rows.Scan(&col, &can); err != nil {
			return nil, err
		}
		seen[col] = true
		switch {
		case can && !allowed[col]:
			add("unexpected-grant", col, "readable but not in inventory")
		case !can && allowed[col]:
			add("missing-grant", col, "in inventory but not readable")
		case modelComplete && !can && strings.HasPrefix(col, "app.") && !denied[col] && !denied[col[:strings.LastIndexByte(col, '.')]]:
			add("model-unlisted", col, "REI3 model column neither in inventory nor in denyList")
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for col := range allowed {
		if !seen[col] {
			add("missing-object", col, "in inventory but not in database")
		}
	}

	// Negative tests: reading a denied object must fail with SQLSTATE 42501.
	for _, d := range p.DenyList {
		if !d.DeniedFor(profile) {
			continue // e.g. konfig reads instance.config (U28)
		}
		target := "*"
		if d.Column() != "" {
			target = ident(d.Column())
		}
		_, err := conn.Exec(ctx, fmt.Sprintf("SELECT %s FROM %s LIMIT 0", target, qualified(d.Table())))
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			add("deny-readable", d.Object, fmt.Sprintf("expected permission denied, got %v", err))
		}
	}

	var until *time.Time
	if err := conn.QueryRow(ctx, "SELECT rolvaliduntil FROM pg_roles WHERE rolname = current_user").Scan(&until); err != nil {
		return nil, err
	}
	if until == nil {
		add("no-expiry", "role", "VALID UNTIL not set")
	} else if time.Until(*until) < 14*24*time.Hour {
		add("expires-soon", "role", "valid until "+until.Format(time.DateOnly))
	}
	return out, nil
}
