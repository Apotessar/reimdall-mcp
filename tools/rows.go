package tools

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// rowEstimates returns the estimated row count per table of a module schema (V14). It reads only
// statistics from the catalog (the larger of pg_class.reltuples from the last ANALYZE and the running
// counter pg_stat_user_tables.n_live_tup, which is reset after a crash or stats reset) – never table data, so the review role needs no grant on module schemas.
func rowEstimates(ctx context.Context, pool *pgxpool.Pool, schema string) (map[string]int64, error) {
	rows, err := pool.Query(ctx, `
		SELECT c.relname, COALESCE(GREATEST(NULLIF(c.reltuples, -1)::bigint, s.n_live_tup), -1)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_stat_user_tables s ON s.relid = c.oid
		WHERE n.nspname = $1 AND c.relkind IN ('r', 'p')`, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	est := map[string]int64{}
	for rows.Next() {
		var name string
		var n int64
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		est[name] = n
	}
	return est, rows.Err()
}

// fmtRows renders an estimate compactly: "~0", "~840", "~12k", "~3.4M"; "?" if unknown.
func fmtRows(n int64) string {
	switch {
	case n < 0:
		return "?"
	case n < 1000:
		return fmt.Sprintf("~%d", n)
	case n < 10000:
		return fmt.Sprintf("~%.1fk", float64(n)/1000)
	case n < 1000000:
		return fmt.Sprintf("~%dk", n/1000)
	default:
		return fmt.Sprintf("~%.1fM", float64(n)/1e6)
	}
}

// lookupRows finds the estimate for a relation name (tables are named like the relation); -1 if unknown.
func lookupRows(est map[string]int64, name string) int64 {
	if n, ok := est[name]; ok {
		return n
	}
	return -1
}
