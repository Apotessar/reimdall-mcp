package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"reimdall/config"
	"reimdall/tools"
	"reimdall/versionpkg"
)

func TestBearer(t *testing.T) {
	toks := []config.Token{
		{Name: "a", Token: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Profiles: []string{"betrieb"}},
		{Name: "b", Token: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Profiles: []string{"review"}},
	}
	h := bearer(toks, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(tools.CallerName(r.Context())))
	}))
	for hdr, want := range map[string]string{
		"Bearer " + toks[1].Token: "b", "Bearer " + toks[0].Token: "a",
		"": "unauthorized\n", "Bearer ": "unauthorized\n", "Bearer wrong": "unauthorized\n", toks[0].Token: "unauthorized\n",
	} {
		r := httptest.NewRequest("POST", "/mcp", nil)
		if hdr != "" {
			r.Header.Set("Authorization", hdr)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Body.String() != want {
			t.Errorf("%q: got %q, want %q", hdr, w.Body.String(), want)
		}
	}
}

// TestSchemasWithoutInstance: REImdall serves one instance, so no tool takes an instance parameter (U29).
// listTools connects an in-memory client and returns the tool names the server offers.
func listTools(t *testing.T, srv *mcp.Server) []string {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	return names
}

// TestToolSet: every entry registers exactly the tool it names, and a caller sees only the tools of
// its profiles. An entry with a wrong name or a tool registered by two entries fails here.
func TestToolSet(t *testing.T) {
	pkgs, err := versionpkg.LoadDir("../packages")
	if err != nil {
		t.Fatal(err)
	}
	d := tools.NewDeps(&config.Config{Instances: []config.Instance{{Name: "dev"}}}, pkgs)
	for _, ts := range toolSet {
		if ts.profile != "" && ts.profile != "betrieb" && ts.profile != "review" {
			t.Errorf("%s: unknown profile %q", ts.name, ts.profile)
		}
		s := mcp.NewServer(&mcp.Implementation{Name: "t"}, nil)
		ts.add(d, s)
		if got := listTools(t, s); len(got) != 1 || got[0] != ts.name {
			t.Errorf("entry %s registers %v", ts.name, got)
		}
	}
	for _, profile := range []string{"betrieb", "review"} {
		for _, name := range listTools(t, New(d, "test", []string{profile})) {
			i := slices.IndexFunc(toolSet, func(x toolEntry) bool { return x.name == name })
			if i < 0 || (toolSet[i].profile != "" && toolSet[i].profile != profile) {
				t.Errorf("profile %s is offered %s", profile, name)
			}
		}
	}
}

func TestSchemasWithoutInstance(t *testing.T) {
	cfg := &config.Config{Instances: []config.Instance{{Name: "dev"}}}
	pkgs, err := versionpkg.LoadDir("../packages")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(tools.NewDeps(cfg, pkgs), "test", []string{"betrieb", "review"})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != len(toolSet) {
		t.Fatalf("%d tools offered, toolSet has %d", len(res.Tools), len(toolSet))
	}
	total := 0
	defer func() { t.Logf("tools/list: %d tools, %d characters", len(res.Tools), total) }()
	for _, tl := range res.Tools {
		b, _ := json.Marshal(tl.InputSchema)
		total += len(tl.Description) + len(b)
		t.Logf("%-26s %5d", tl.Name, len(tl.Description)+len(b))
		if strings.Contains(string(b), `"instanz"`) {
			t.Errorf("%s: schema still has instanz: %s", tl.Name, b)
		}
	}
	if ins := cs.InitializeResult().Instructions; !strings.Contains(ins, "REI3-Instanz dev") {
		t.Errorf("instructions do not name the instance: %s", ins)
	}
}
