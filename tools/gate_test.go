package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"reimdall/versionpkg"
)

// An unreachable database blocks with its own reason, not "no matching package".
func TestGateDatabaseError(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://x:x@127.0.0.1:1/x?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	pkgs, err := versionpkg.LoadDir("../packages")
	if err != nil {
		t.Fatal(err)
	}
	r := (&Deps{Packages: pkgs}).Gate(context.Background(), pool, &Status{Version: "3.13.5.1"})
	if r.Verdict != Blocked || !strings.Contains(r.Reason, "Datenbank nicht abfragbar") {
		t.Fatalf("got %+v", r)
	}
}
