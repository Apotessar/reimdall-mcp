package tools

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestWriteTargets(t *testing.T) {
	code := `
BEGIN
	SELECT id INTO x FROM "lsw_a"."team" WHERE name = n FOR UPDATE;
	INSERT INTO "lsw_a"."team" (name) VALUES (n) ON CONFLICT (name) DO UPDATE SET name = n;
	update lsw_b.log set done = true;
	DELETE FROM lsw_b.log WHERE done;
	EXECUTE format('DELETE FROM %I.%I', s, t);
END;`
	got := writeOps(code)
	if len(got) != 2 || !slices.Equal(got["lsw_a.team"], []string{"INSERT"}) || !slices.Equal(got["lsw_b.log"], []string{"UPDATE", "DELETE"}) {
		t.Errorf("writeOps = %v", got)
	}
}

func TestNumbered(t *testing.T) {
	// PL/pgSQL counts lines of the body string from 1; the text right after $function$ is line 1.
	got := numbered("\nDECLARE\nBEGIN\n\tRETURN 1/0;\nEND;\n")
	if !strings.Contains(got, "4| \tRETURN 1/0;") || !strings.HasPrefix(got, "1| \n") {
		t.Errorf("numbered = %q", got)
	}
}

func TestExcerptAndUses(t *testing.T) {
	body := "\nDECLARE\nBEGIN\n\tPERFORM x.app_register(n);\n\tRETURN 0;\nEND;\n"
	if got := excerpt(body, "APP_REGISTER", 0, 0); !strings.HasPrefix(got, "4| \tPERFORM x.app_register(n);\n") {
		t.Errorf("search excerpt = %q", got)
	}
	if got := excerpt(body, "", 1, 0); strings.Count(got, "|") != 6 {
		t.Errorf("line excerpt = %q", got)
	}
	u := groupUses([]string{"Attribut m.r.a", "Attribut m.r.b", "Funktion m.f", "Relation m.s", "Modul m"})
	if !slices.Equal(u.Relationen, []string{"m.r (2 Attr.)", "m.s"}) || len(u.Funktionen) != 1 {
		t.Errorf("groupUses = %+v", u)
	}
}

func TestIdentPatterns(t *testing.T) {
	msg := `violates unique constraint "ind_d98fa6a4-4517-407a-901e-f3e2c5dc8665", see trg_94ea28a3 and deadbeef`
	var got []string
	for _, m := range reREI3Ident.FindAllStringSubmatch(msg, -1) {
		if m[1] == "" && len(m[2]) == 8 {
			continue
		}
		got = append(got, m[1]+"|"+m[2])
	}
	if !slices.Equal(got, []string{"ind|d98fa6a4-4517-407a-901e-f3e2c5dc8665", "trg|94ea28a3"}) {
		t.Errorf("idents = %v", got)
	}
	if shortID("ind_d98fa6a4-4517-407a-901e-f3e2c5dc8665") != "ind_d98fa6a4" || shortID("trg_1") != "trg_1" {
		t.Error("shortID")
	}
	if reTaskName.ReplaceAllString("task 'create_quick_start' failed", "task '…'") != "task '…' failed" {
		t.Error("reTaskName")
	}
}

// Real entries from the acceptance module on dev (10.12.2026).
func TestClassifyAcceptance(t *testing.T) {
	msg := "TRANSACTION 258072 failure (login ID 1), ERROR: division by zero (SQLSTATE 22012)\nCONTEXT: PL/pgSQL function rd_abnahme.abnahme_teilen() line 6 at RETURN\n" +
		"SQL statement \"SELECT \"rd_abnahme\".\"abnahme_teilen\"()\"\nPL/pgSQL function rd_abnahme.abnahme_aufrufer() line 4 at PERFORM"
	class, det := Classify("websocket", msg)
	if class != "fehler_aktion" || det["funktion"] != "rd_abnahme.abnahme_teilen" || det["zeile"] != "6" || det["sqlstate"] != "22012" {
		t.Errorf("websocket: %s %v", class, det)
	}
	class, det = Classify("scheduler", "task 'abnahme_zeitplan' failed to execute, ERROR: function rd_abnahme.abnahme_zeitplan() does not exist (SQLSTATE 42883)")
	if class != "zeitplan_fehler" || det["task"] != "abnahme_zeitplan" || det["sqlstate"] != "42883" {
		t.Errorf("scheduler: %s %v", class, det)
	}
	body := "\nDECLARE\n\t_null INTEGER := 0;\nBEGIN\n\t-- Division durch null in Zeile 5\n\tRETURN 1 / _null;\nEND;\n"
	if !strings.Contains(numbered(body), "6| \tRETURN 1 / _null;") {
		t.Errorf("numbering:\n%s", numbered(body))
	}
}

func TestAppendUniqueTasks(t *testing.T) {
	l := appendUnique([]string{"m.f" + attemptMark}, "m.f")
	l = appendUnique(l, "m.g")
	l = appendUnique(l, "m.g"+attemptMark)
	if !slices.Equal(l, []string{"m.f" + attemptMark, "m.g" + attemptMark}) {
		t.Errorf("tasks = %v", l)
	}
}

func TestClassifyLoadError(t *testing.T) {
	msg := `TRANSACTION 12 failure (login ID 5), ERROR: column "_r1.name" must appear in the GROUP BY clause or be used in an aggregate function (SQLSTATE 42803), SQL: SELECT "_r0"."id" AS "_e0" FROM "lsw_tickets"."ticket" AS "_r0"`
	class, det := Classify("websocket", msg)
	if class != "ladefehler_sql" || det["quelle"] != "lsw_tickets.ticket" || det["sqlstate"] != "42803" {
		t.Errorf("%s %v", class, det)
	}
}

func TestClassifyAbortedAPI(t *testing.T) {
	c, d := Classify("server", "aborted api request, Der ausgewählte Kontext besitzt keine Zuweisung zu einem Team (SQLSTATE P0001)")
	if c != "anfrage_abbruch" || d["schnittstelle"] != "api" || d["sqlstate"] != "P0001" {
		t.Fatalf("got %s %v", c, d)
	}
}

func TestResolveCode(t *testing.T) {
	n := names{mod: map[string]string{"e2d11f01-d867-4b72-8f66-f9b2b7a08f68": "lsw_tickets"},
		fnc: map[string]string{"11111111-1111-1111-1111-111111111111": "f"},
		rel: map[string]string{"22222222-2222-2222-2222-222222222222": "ticket"},
		atr: map[string]string{"33333333-3333-3333-3333-333333333333": "id"}}
	code := "$BODY$\nBEGIN\n\tDELETE FROM {e2d11f01-d867-4b72-8f66-f9b2b7a08f68}.[22222222-2222-2222-2222-222222222222]\n\tWHERE (33333333-3333-3333-3333-333333333333) = {e2d11f01-d867-4b72-8f66-f9b2b7a08f68}.[11111111-1111-1111-1111-111111111111](1);\nEND;\n$BODY$"
	got := resolveCode(code, n)
	want := "\nBEGIN\n\tDELETE FROM \"lsw_tickets\".\"ticket\"\n\tWHERE \"id\" = \"lsw_tickets\".\"f\"(1);\nEND;\n"
	if normCode(got) != normCode(want) {
		t.Fatalf("got %q", got)
	}
	if c := resolveCode("/* purpose */\n\n"+code+"\n", n); c != got {
		t.Errorf("comment before the body: got %q", c)
	}
	if l := firstDiffLine(want, strings.Replace(want, "1);", "2);", 1)); l != 4 {
		t.Fatalf("diff line %d", l)
	}
}

func TestExcerptPages(t *testing.T) {
	body := strings.Repeat("\tPERFORM x.some_long_function_name(a, b, c);\n", 600)
	first := excerpt(body, "", 0, 0)
	if len(first) > codeBudget+200 || !strings.Contains(first, "folgen: ab=") {
		t.Fatalf("first page: %d chars, tail %q", len(first), first[len(first)-80:])
	}
	next := strings.Count(first, "|") + 1
	if got := excerpt(body, "", 0, next); !strings.HasPrefix(strings.TrimSpace(got), fmt.Sprint(next)+"|") {
		t.Errorf("page from %d starts with %q", next, got[:20])
	}
	if got := excerpt("a\n", "", 0, 50); !strings.Contains(got, "nur 2 Zeilen") {
		t.Errorf("beyond end: %q", got)
	}
}
