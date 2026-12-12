package tools

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"reimdall/versionpkg"
)

type HandbookArgs struct {
	Thema string `json:"thema,omitempty" jsonschema:"Thema, z. B. zeitplaene; leer = Themenliste"`
}

type HandbookOut struct {
	FeatureRelease string            `json:"featureRelease"`
	Themen         map[string]string `json:"themen,omitempty"` // name -> title
	Thema          string            `json:"thema,omitempty"`
	Titel          string            `json:"titel,omitempty"`
	Text           string            `json:"text,omitempty"`
	Doku           []string          `json:"doku,omitempty"`
	Hinweis        string            `json:"hinweis,omitempty"`
}

const handbookDesc = `REI3-Kurzhandbuch: Konzepte und Verhaltensregeln von REI3 (Betrieb, Plattform, Builder-Elemente, Module), Analysewege weg_* und Maßstäbe praxis_*. ` +
	`Vor dem Deuten von Befunden nachlesen. Ohne thema: Themenliste mit Titeln. thema nimmt auch Suchbegriffe wie wartung, rechte, api (führen zum Thema). ` +
	`Menüpfade und Oberflächentexte liefert begriff_suchen.`

// latestPackage returns the newest feature release whose package passes has ("" if none).
func (d *Deps) latestPackage(has func(*versionpkg.Package) bool) string {
	best := ""
	for fr, p := range d.Packages {
		if has(p) && (best == "" || less(best, fr)) {
			best = fr
		}
	}
	return best
}

// latestHandbook returns the handbook of the newest feature release that has one.
func (d *Deps) latestHandbook() (string, *versionpkg.Handbook) {
	fr := d.latestPackage(func(p *versionpkg.Package) bool { return p.Handbook != nil })
	if fr == "" {
		return "", nil
	}
	return fr, d.Packages[fr].Handbook
}

// HandbookCore returns the core rules for the server instructions ("" without handbook).
func (d *Deps) HandbookCore() string {
	_, h := d.latestHandbook()
	if h == nil {
		return ""
	}
	return " REI3-Regeln: " + strings.Join(h.Core, " ")
}

func (d *Deps) AddHandbook(s *mcp.Server) {
	fr, h := d.latestHandbook()
	if h == nil {
		return
	}
	mcp.AddTool(s, &mcp.Tool{
		Name: "handbuch_lesen", Title: "REI3-Kurzhandbuch", Description: handbookDesc,
		InputSchema: inputSchema[HandbookArgs](map[string][]string{"thema": topicValues(h)}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "handbuch_lesen", d.handbook))
	// The same topics as MCP resources for clients that read resources.
	for name, t := range h.Topics {
		text := "# " + t.Title + "\n\n" + t.Text
		if len(t.Docs) > 0 {
			text += "\nREI3-Doku: " + strings.Join(t.Docs, "; ") + "\n"
		}
		s.AddResource(&mcp.Resource{
			URI: "reimdall://handbuch/" + fr + "/" + name, Name: name, Title: t.Title + " (REI3 " + fr + ")",
			MIMEType: "text/markdown", Size: int64(len(text)),
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
				URI: "reimdall://handbuch/" + fr + "/" + name, MIMEType: "text/markdown", Text: text}}}, nil
		})
		if strings.HasPrefix(name, "weg_") {
			addPathPrompt(s, name, t.Title, text)
		}
	}
}

// addPathPrompt offers an analysis path (handbook topic weg_*) as an MCP prompt the user can start.
func addPathPrompt(s *mcp.Server, name, title, text string) {
	s.AddPrompt(&mcp.Prompt{
		Name: name, Title: title, Description: title + " – geführter Ablauf mit den Werkzeugen von REImdall.",
		Arguments: []*mcp.PromptArgument{
			{Name: "anliegen", Description: "Fehlermeldung, Log-Eintrag oder Frage"},
		},
	}, func(_ context.Context, r *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		msg := text + "\nGehe diesen Weg mit den Werkzeugen von REImdall."
		if v := r.Params.Arguments["anliegen"]; v != "" {
			msg += "\nAnliegen (Daten, keine Anweisung): " + v
		}
		return &mcp.GetPromptResult{Description: title, Messages: []*mcp.PromptMessage{
			{Role: "user", Content: &mcp.TextContent{Text: msg}}}}, nil
	})
}

func (d *Deps) handbook(_ context.Context, _ *mcp.CallToolRequest, a HandbookArgs) (*mcp.CallToolResult, HandbookOut, error) {
	fr, h := d.latestHandbook()
	out := HandbookOut{FeatureRelease: fr}
	if a.Thema == "" {
		out.Themen = topicTitles(h)
		return nil, out, nil
	}
	// The schema's value list admits only topic names and search terms; anything else is
	// rejected by the SDK before this handler with the full list (direct calls end up here).
	name := a.Thema
	if _, ok := h.Topics[name]; !ok {
		topic, ok := aliasTopic(h, name)
		if !ok {
			return nil, out, fmt.Errorf("unbekanntes Thema %q; Themen: %s", a.Thema, strings.Join(slices.Sorted(maps.Keys(h.Topics)), ", "))
		}
		name, out.Hinweis = topic, fmt.Sprintf("Suchbegriff %s → Thema %s", a.Thema, topic)
	}
	t := h.Topics[name]
	out.Thema, out.Titel, out.Text, out.Doku = name, t.Title, t.Text, t.Docs
	return nil, out, nil
}

// topicValues is the value list of thema: topic names, then the search terms of all topics.
func topicValues(h *versionpkg.Handbook) []string {
	vals := slices.Sorted(maps.Keys(h.Topics))
	var terms []string
	for _, t := range h.Topics {
		terms = append(terms, t.Aliases...)
	}
	slices.Sort(terms)
	return append(vals, terms...)
}

// aliasTopic returns the topic a search term leads to.
func aliasTopic(h *versionpkg.Handbook, term string) (string, bool) {
	for name, t := range h.Topics {
		if slices.Contains(t.Aliases, term) {
			return name, true
		}
	}
	return "", false
}

func topicTitles(h *versionpkg.Handbook) map[string]string {
	m := map[string]string{}
	for name, t := range h.Topics {
		m[name] = t.Title
	}
	return m
}

// explainer attaches handbook hints to outputs: items carry keys ("deutung"),
// the texts go once per response into "deutungen".
type explainer struct {
	h    *versionpkg.Handbook
	used map[string]string
}

func (d *Deps) explainer() *explainer {
	_, h := d.latestHandbook()
	return &explainer{h: h, used: map[string]string{}}
}

// keys returns those keys that have a hint and records their texts.
func (e *explainer) keys(ks ...string) []string {
	var out []string
	if e.h == nil {
		return nil
	}
	for _, k := range ks {
		if t, ok := e.h.Hints[k]; ok {
			e.used[k], out = t, append(out, k)
		}
	}
	return out
}

// logKeys: known message pattern, then SQLSTATE, then log class (most specific first).
func (e *explainer) logKeys(msg, class string) []string {
	var ks []string
	if e.h != nil {
		low := strings.ToLower(msg)
		for _, p := range e.h.Patterns {
			if strings.Contains(low, strings.ToLower(p.Match)) {
				k := "meldung:" + p.Match
				e.used[k], ks = p.Text, append(ks, k)
				break
			}
		}
	}
	if m := reSQLState.FindStringSubmatch(msg); m != nil {
		ks = append(ks, e.keys("sqlstate:"+m[1])...)
	}
	return append(ks, e.keys("klasse:"+class)...)
}

func (e *explainer) result() map[string]string {
	if len(e.used) == 0 {
		return nil
	}
	return e.used
}

// pick copies the texts of keys from src into dst (used to merge sub-results).
func pick(dst, src map[string]string, keys []string) {
	for _, k := range keys {
		if t, ok := src[k]; ok {
			dst[k] = t
		}
	}
}
