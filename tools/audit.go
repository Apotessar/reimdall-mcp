package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type callerKey struct{}

// Caller is the authenticated token holder (set by the HTTP auth layer).
type Caller struct {
	Name     string
	Profiles []string
}

func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// CallerName returns the authenticated token name ("" if none).
func CallerName(ctx context.Context) string { c, _ := callerFrom(ctx); return c.Name }

func callerFrom(ctx context.Context) (Caller, bool) {
	c, ok := ctx.Value(callerKey{}).(Caller)
	return c, ok
}

var auditMu sync.Mutex

// Audited wraps a tool handler, appends one JSON line per call to log/audit.log and returns
// the result as compact text (see render.go); structuredContent only where a handler sets it (format=json).
func Audited[In, Out any](d *Deps, tool string, h mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, any] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		if t, ok := any(&in).(interface{ setInstance(string) }); ok {
			t.setInstance(d.Instance())
		}
		res, out, err := h(ctx, req, in)
		caller, _ := callerFrom(ctx)
		entry := map[string]any{
			"zeit": start.Format(time.RFC3339), "aufrufer": caller.Name, "werkzeug": tool,
			"parameter": in, "dauerMs": time.Since(start).Milliseconds(),
		}
		if err != nil {
			entry["fehler"] = err.Error()
			writeAudit(d.Cfg.Paths.Log, entry)
			return nil, nil, err
		}
		text := limitText(render(out), narrowing(in), entry)
		writeAudit(d.Cfg.Paths.Log, entry)
		if res == nil {
			res = &mcp.CallToolResult{}
		}
		res.Content = []mcp.Content{&mcp.TextContent{Text: text}}
		return res, nil, nil
	}
}

// outputLimit caps every tool answer (O1): local models and clients such as Qwen Code cope badly
// with larger results (Qwen swaps anything above ~25k characters for a file and a short preview).
const outputLimit = 16000

// limitText caps text at outputLimit and records full and shown size in the audit entry
// (shared by tools and resources).
func limitText(text string, params []string, entry map[string]any) string {
	entry["groesse"] = len(text)
	if len(text) > outputLimit {
		text = capOutput(text, params)
		entry["gezeigt"] = len(text)
	}
	return text
}

// capOutput cuts at a line boundary and says how to narrow the call down instead.
func capOutput(text string, params []string) string {
	cut := strings.LastIndex(text[:outputLimit-400], "\n") + 1
	how := "Aufruf eingrenzen"
	if len(params) > 0 {
		how = "eingrenzen mit " + strings.Join(params, ", ")
	}
	return text[:cut] + fmt.Sprintf("…[gekürzt: %d von %d Zeichen gezeigt; %s]\n", cut, len(text), how)
}

// narrowing lists the optional parameters of a tool's arguments (json omitempty), which narrow a call.
func narrowing(in any) []string {
	t := reflect.TypeOf(in)
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for i := range t.NumField() {
		if name, opts, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); strings.Contains(opts, "omitempty") {
			out = append(out, name)
		}
	}
	return out
}

func writeAudit(dir string, entry map[string]any) {
	if dir == "" {
		dir = "log"
	}
	b, _ := json.Marshal(entry)
	auditMu.Lock()
	defer auditMu.Unlock()
	f, err := os.OpenFile(filepath.Join(dir, "audit.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}
