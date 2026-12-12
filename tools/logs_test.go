package tools

import (
	"strings"
	"testing"
)

// Messages taken from the REI3 3.13.5 source and the logs on .15/.16.
func TestClassify(t *testing.T) {
	cases := []struct{ ctx, msg, class, key, val string }{
		{"scheduler", `task 'wf_register' failed to execute, ERROR: duplicate key value violates unique constraint "x" (SQLSTATE 23505)`, "zeitplan_fehler", "task", "wf_register"},
		{"scheduler", `task 'Cluster event processing' failed to update its meta data, FATAL: terminating connection (SQLSTATE 57P01)`, "zeitplan_fehler", "phase", "meta"},
		{"websocket", `TRANSACTION 12 failure (login ID 1), ERROR: division by zero (SQLSTATE 22012), CONTEXT: PL/pgSQL function lsw_tickets.calc(integer) line 7 at assignment`, "fehler_aktion", "zeile", "7"},
		{"websocket", `TRANSACTION 3 failure (login ID 2), ERROR: column "x" does not exist (SQLSTATE 42703), SQL: SELECT ...`, "ladefehler_sql", "sqlstate", "42703"},
		{"websocket", `TRANSACTION 4 failure (login ID 2), unknown lookup name`, "versionsabweichung_client", "", ""},
		{"module", `custom message`, "modul_log", "", ""},
		{"server", `something else`, "sonstiges", "", ""},
	}
	for _, c := range cases {
		class, det := Classify(c.ctx, c.msg)
		if class != c.class || (c.key != "" && det[c.key] != c.val) {
			t.Errorf("%s: got %s %v, want %s %s=%s", c.msg, class, det, c.class, c.key, c.val)
		}
	}
}

func TestMaskURLs(t *testing.T) {
	got := MaskURLs(`calling https://api.example.org/v1/x?token=secret&a=1 failed`)
	if got != `calling https://api.example.org/v1/x?… failed` {
		t.Error(got)
	}
	for in, want := range map[string]string{
		`"prev":"\/api\/v3\/all\/?page=59","data":null`: `"prev":"\/api\/v3\/all\/?…","data":null`,
		`is it ok? yes`: `is it ok? yes`,
	} {
		if got := MaskURLs(in); got != want {
			t.Errorf("%s: got %s", in, got)
		}
	}
}

func TestParseSince(t *testing.T) {
	for _, s := range []string{"", "24h", "7d", "30m", "2026-12-09", "2026-12-09 14:00"} {
		if _, err := parseSince(s, 0); err != nil {
			t.Error(s, err)
		}
	}
	if _, err := parseSince("gestern", 0); err == nil {
		t.Error("expected error")
	}
}

func TestMaskIPs(t *testing.T) {
	for in, want := range map[string]string{
		"failed to authenticate user (IP 192.168.11.25), token expired": "failed to authenticate user (IP 192.168.11.x), token expired",
		"login from 2001:8e0:390b:3f01:5054:ff:fee1:bca9 failed":        "login from 2001:8e0:390b::/48 failed",
		"SQL: SELECT a.date::text, b.id::int8, e::uuid FROM x":          "SQL: SELECT a.date::text, b.id::int8, e::uuid FROM x",
		"version 3.13.5.7244 at 20:53:04":                               "version 3.13.5.7244 at 20:53:04",
		"node fe80::1 ok":                                               "node fe80::1 ok",
	} {
		if got := MaskIPs(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestMaskMessage(t *testing.T) {
	msg := `TRANSACTION 7, set login, payload: {"name":"max","pass":"Geheim\"1","admin":false} from 192.0.2.17`
	priv := MaskMessage(msg, true)
	if strings.Contains(priv, "Geheim") || strings.Contains(priv, "max") || !strings.Contains(priv, "set login, payload: <ausgeblendet") {
		t.Fatalf("private: %q", priv)
	}
	open := MaskMessage(msg, false)
	if strings.Contains(open, "Geheim") || !strings.Contains(open, `"pass":"***"`) || !strings.Contains(open, `"name":"max"`) || !strings.Contains(open, "192.0.2.17") {
		t.Fatalf("open: %q", open)
	}
	pw := MaskMessage(`payload: {"pwOld":"a","pwNew":"b"}`, false)
	if pw != `payload: {"pwOld":"***","pwNew":"***"}` {
		t.Fatalf("pw: %q", pw)
	}
}

func TestMaskSecretsKeys(t *testing.T) {
	in := `payload: {"exportPrivateKey":"-----BEGIN","repoPass":"x","clientSecret":"y","keyPrivateEnc":"z","tokenExpiryHours":"72","pwLengthMin":"12","appName":"REI3"}`
	got := MaskSecrets(in)
	for _, bad := range []string{"BEGIN", `"x"`, `"y"`, `"z"`} {
		if strings.Contains(got, bad) {
			t.Fatalf("not masked %s: %q", bad, got)
		}
	}
	for _, keep := range []string{`"tokenExpiryHours":"72"`, `"pwLengthMin":"12"`, `"appName":"REI3"`} {
		if !strings.Contains(got, keep) {
			t.Fatalf("over-masked %s: %q", keep, got)
		}
	}
}
