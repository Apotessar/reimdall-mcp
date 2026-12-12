// Package wache is a small client for the developer's machine: it polls the tool
// aenderungen of a REImdall server, waits until the Builder is quiet, and reports only
// FEHLER findings – as desktop notification (notify-send) where available, always on stdout.
// No LLM, no state on disk; the token comes from the environment.
package wache

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"reimdall/tools"
)

type Options struct {
	URL      string        // https://host:8443/mcp
	Token    string        // bearer token (REIMDALL_TOKEN)
	CAFile   string        // PEM of the server certificate (self-signed), optional
	Interval time.Duration // polling interval
	Notify   bool          // desktop notification via notify-send
	Version  string
}

type bearer struct {
	token string
	base  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(r)
}

func Run(ctx context.Context, o Options) error {
	if o.Token == "" {
		return fmt.Errorf("Token fehlt: Umgebungsvariable REIMDALL_TOKEN setzen")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if o.CAFile != "" {
		pem, err := os.ReadFile(o.CAFile)
		if err != nil {
			return err
		}
		pool, _ := x509.SystemCertPool()
		if pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return fmt.Errorf("%s enthält kein Zertifikat", o.CAFile)
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	hc := &http.Client{Transport: bearer{o.Token, tr}, Timeout: 60 * time.Second}
	client := mcp.NewClient(&mcp.Implementation{Name: "reimdall-wache", Version: o.Version}, nil)

	call := func(seit int) (tools.ChangesOut, error) {
		var out tools.ChangesOut
		cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: o.URL, HTTPClient: hc}, nil)
		if err != nil {
			return out, err
		}
		defer cs.Close()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "aenderungen", Arguments: map[string]any{"seit": seit, "format": "json"}})
		if err != nil {
			return out, err
		}
		if res.IsError {
			msg := "Werkzeugfehler"
			if len(res.Content) > 0 {
				if t, ok := res.Content[0].(*mcp.TextContent); ok {
					msg = t.Text
				}
			}
			return out, fmt.Errorf("%s", msg)
		}
		b, _ := json.Marshal(res.StructuredContent)
		return out, json.Unmarshal(b, &out)
	}

	first, err := call(0)
	if err != nil {
		return err
	}
	seen, last := first.Stand, first.Stand // report only what happens from now on
	fmt.Printf("%s Wache für Instanz %s ab Merkpunkt %d (Abfrage alle %s, Meldung nur bei FEHLER nach Ruhephase)\n",
		time.Now().Format("15:04:05"), first.Instanz, seen, o.Interval)
	t := time.NewTicker(o.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		out, err := call(seen)
		if err != nil {
			fmt.Printf("%s Abfrage fehlgeschlagen: %v\n", time.Now().Format("15:04:05"), err)
			continue
		}
		busy := out.Ruhe != "" || out.Stand != last // still saving: wait for the quiet period
		last = out.Stand
		if out.Stand <= seen || busy {
			continue
		}
		var errs []string
		for _, b := range out.Befunde {
			if strings.HasPrefix(b, "FEHLER") {
				errs = append(errs, strings.TrimSpace(strings.TrimPrefix(b, "FEHLER")))
			}
		}
		fmt.Printf("%s %d Änderung(en) geprüft, %d FEHLER\n", time.Now().Format("15:04:05"), len(out.Aenderungen), len(errs))
		for _, e := range errs {
			fmt.Println("  FEHLER " + e)
		}
		if len(errs) > 0 && o.Notify {
			notify(fmt.Sprintf("REImdall: %d FEHLER", len(errs)), strings.Join(errs, "\n"))
		}
		seen = out.Stand
	}
}

func notify(title, body string) {
	if p, err := exec.LookPath("notify-send"); err == nil {
		body = clipRunes(body, 600)
		_ = exec.Command(p, "-a", "REImdall", title, body).Run()
	}
}

// clipRunes shortens s to at most n characters without cutting a UTF-8 sequence (umlauts in findings).
func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + " …"
	}
	return s
}
