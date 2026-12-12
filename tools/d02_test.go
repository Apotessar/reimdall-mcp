package tools

import (
	"encoding/csv"
	"net"
	"os"
	"strings"
	"testing"
)

// TestD02 classifies a real instance.log export (source D02 of the concept).
// The data contains personal data and is not part of the repo: set REIMDALL_D02=<csv path>.
func TestD02(t *testing.T) {
	path := os.Getenv("REIMDALL_D02")
	if path == "" {
		t.Skip("REIMDALL_D02 not set")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// Expected class by independent rule: context + substring (concept REImdall.md §8).
	expect := func(ctx, msg string) string {
		switch {
		case ctx == "scheduler" && strings.Contains(msg, "failed to execute"):
			return "zeitplan_fehler"
		case ctx == "websocket" && strings.Contains(msg, "unknown lookup name"):
			return "versionsabweichung_client"
		case ctx == "websocket" && strings.Contains(msg, "TRANSACTION") && strings.Contains(msg, ", SQL: "):
			return "ladefehler_sql"
		case ctx == "websocket" && strings.Contains(msg, "TRANSACTION"):
			return "fehler_aktion"
		case ctx == "module":
			return "modul_log"
		case ctx == "api" && (strings.Contains(msg, "is calling ") || strings.Contains(msg, "is called with ")):
			return "rest_aufruf"
		}
		return "sonstiges"
	}
	counts := map[string]int{}
	for _, r := range recs[1:] { // module_id,node_id,context,date_milli,level,message
		ctx, msg := r[2], r[5]
		got, det := Classify(ctx, msg)
		counts[got]++
		if want := expect(ctx, msg); got != want {
			t.Errorf("%s %q: got %s, want %s", ctx, clip(msg, 120), got, want)
		}
		if got == "fehler_aktion" && strings.Contains(msg, "PL/pgSQL function") && det["funktion"] == "" {
			t.Errorf("function/line not extracted: %q", clip(msg, 160))
		}
		for _, m := range reIPv4.FindAllString(MaskIPs(msg), -1) {
			if net.ParseIP(m) != nil {
				t.Errorf("IP not masked: %s", m)
			}
		}
		if strings.Contains(MaskURLs(msg), "?page=") {
			t.Errorf("query string not masked: %q", clip(msg, 120))
		}
	}
	t.Logf("%d entries: %v", len(recs)-1, counts)
}
