package provision

import (
	"encoding/base64"
	"regexp"
	"strings"
	"testing"

	"reimdall/versionpkg"
)

func TestScramVerifierFormat(t *testing.T) {
	salt, _ := base64.StdEncoding.DecodeString("W22ZaJ0SNY7soEsUEjb6gQ==")
	v, err := ScramVerifier("pencil", salt, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^SCRAM-SHA-256\$4096:W22ZaJ0SNY7soEsUEjb6gQ==\$[A-Za-z0-9+/=]{44}:[A-Za-z0-9+/=]{44}$`).MatchString(v) {
		t.Fatalf("unexpected verifier %q", v)
	}
	// Same input, same verifier; the password itself never appears.
	if v2, _ := ScramVerifier("pencil", salt, 4096); v2 != v || strings.Contains(v, "pencil") {
		t.Fatal("verifier not deterministic or leaks password")
	}
}

func TestPlanGrantsOnlyInventory(t *testing.T) {
	p, err := versionpkg.Load("../packages/rei3-3.13.json")
	if err != nil {
		t.Fatal(err)
	}
	// The internal profile konfig reads instance.config (U28); no other profile may.
	konfig := strings.Join(Plan(p, []string{"konfig"}), "\n")
	if !strings.Contains(konfig, `GRANT SELECT ("name", "value") ON "instance"."config" TO "reimdall_konfig"`) {
		t.Error("konfig plan lacks the instance.config grant")
	}
	sql := strings.Join(Plan(p, []string{"betrieb", "review"}), "\n")
	for _, want := range []string{
		`"module_id", "node_id", "context", "date_milli", "level", "message") ON "instance"."log" TO "reimdall_betrieb"`,
		`ALTER ROLE "reimdall_review_2" SET default_transaction_read_only = on`,
		`NOLOGIN NOINHERIT`,
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("plan lacks %s", want)
		}
	}
	for _, bad := range []string{"instance.config", `"config"`, "PASSWORD", "ALTER DEFAULT PRIVILEGES", "CREATE VIEW"} {
		if strings.Contains(sql, bad) {
			t.Errorf("plan must not contain %s", bad)
		}
	}
}
