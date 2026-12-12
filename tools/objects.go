package tools

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// objekt_zeigen: one element by UUID with what it belongs to, its parts,
// what it refers to and what refers to it – generic for every element of the REI3 model.

type ObjectArgs struct {
	Target
	ID       string `json:"id" jsonschema:"UUID, die ersten 8 Zeichen einer UUID, modul.name oder modul.relation.attribut"`
	Richtung string `json:"richtung,omitempty" jsonschema:"ein = wer verweist darauf, aus = worauf es verweist, beide (Standard)"`
	Format   string `json:"format,omitempty" jsonschema:"text (Standard) oder json (vollständige UUIDs, für Programme)"`
}

type ObjectOut struct {
	Instanz    string   `json:"instanz"`
	Objekt     string   `json:"objekt,omitempty"`
	GehoertZu  string   `json:"gehoertZu,omitempty"`
	Teile      string   `json:"teile,omitempty"`
	Verweist   []string `json:"verweistAuf,omitempty"`
	Verwendet  []string `json:"verwendetVon,omitempty"`
	Mehrdeutig []string `json:"mehrdeutig,omitempty"`
	JSON       string   `json:"json,omitempty"`
	Hinweis    string   `json:"hinweis,omitempty"`
}

const objectDesc = `Ein Element des REI3-Modells über seine UUID (oder die ersten 8 Zeichen, modul.name, modul.relation.attribut): ` +
	`wozu es gehört, seine Teile, worauf es verweist und wer darauf verweist (Modell und Code mit Zeile) – für jede Art von Element, ` +
	`auch Felder, Spalten, Abfragen, Filtersätze, Aktionen. Kurz-IDs aus der Ausgabe lassen sich direkt wieder einsetzen.`

func (d *Deps) AddObject(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "objekt_zeigen", Title: "Element über UUID", Description: objectDesc,
		InputSchema: inputSchema[ObjectArgs](map[string][]string{"richtung": {"ein", "aus", "beide"}, "format": {"text", "json"}}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "objekt_zeigen", d.object))
}

// objectBudget: above this many references of one direction they are counted per kind and place.
const objectBudget = 60

func (d *Deps) object(ctx context.Context, _ *mcp.CallToolRequest, a ObjectArgs) (*mcp.CallToolResult, ObjectOut, error) {
	out := ObjectOut{Instanz: a.Instanz}
	x, err := d.refs(ctx, a.Instanz)
	if err != nil {
		return nil, out, err
	}
	ids, err := x.resolve(a.ID)
	if err != nil {
		return nil, out, err
	}
	if len(ids) > 1 {
		for _, id := range ids[:min(len(ids), 20)] {
			out.Mehrdeutig = append(out.Mehrdeutig, x.label(id)+" ["+short8(id)+"]")
		}
		out.Hinweis = "mehrdeutig: mit modul.name oder der Kurz-ID in eckigen Klammern erneut aufrufen"
		return nil, out, nil
	}
	id := ids[0]
	if a.Format == "json" { // for programs: full data as structuredContent, not limited like the text (O1)
		m := x.export(id)
		out.JSON = fmt.Sprintf("in structuredContent: %s, %d Verweise darauf, %d ausgehend", x.label(id), len(x.in[id]), len(x.out[id]))
		return &mcp.CallToolResult{StructuredContent: m}, out, nil
	}
	out.Objekt = x.label(id) + " [" + id + "]"
	if o := x.owner[id]; o != "" {
		out.GehoertZu = x.label(o) + " [" + short8(o) + "]"
	}
	if c := x.children[id]; len(c) > 0 {
		var p []string
		for _, t := range slices.Sorted(maps.Keys(c)) {
			p = append(p, fmt.Sprintf("%d %s", c[t], kind(t)))
		}
		out.Teile = strings.Join(p, ", ")
	}
	if a.Richtung != "ein" {
		out.Verweist = x.lines(x.out[id], false)
	}
	if a.Richtung != "aus" {
		out.Verwendet = x.lines(x.in[id], true)
	}
	out.Hinweis = "Kurz-ID [xxxxxxxx] als id einsetzen. Code: Zeile im gespeicherten Code (funktion_zeigen zeile=N; „≈“ = Zeilen können abweichen)."
	return nil, out, nil
}

// lines renders references; incoming ones name the referring element, outgoing ones the target.
func (x *refIndex) lines(es []refEdge, incoming bool) []string {
	var l []string
	group := map[string]int{}
	var order []string
	inCode := map[string]bool{} // REI3's dependency rows repeat what the code lines already show
	for _, e := range es {
		if e.table == "code" {
			inCode[e.from+e.to] = true
		}
	}
	for _, e := range es {
		if (e.table == "pg_function_depends" || e.table == "js_function_depends") && inCode[e.from+e.to] {
			continue
		}
		other := e.to
		if incoming {
			other = e.from
		}
		var s string
		switch {
		case e.table == "code":
			fn := e.from
			if !incoming {
				fn = e.to
			}
			approx := ""
			if x.codeOff[e.from] {
				approx = "≈"
			}
			if incoming {
				s = fmt.Sprintf("Code %s [%s] Z.%s%d: %s", x.label(fn), short8(fn), approx, e.line, x.codeText(e.text))
			} else {
				s = fmt.Sprintf("Code Z.%s%d → %s [%s]", approx, e.line, x.label(fn), short8(fn))
			}
		default:
			via := e.table + "." + e.col
			if e.prop {
				via = kind(e.table) + " (" + e.col + ")"
			}
			s = fmt.Sprintf("%s [%s] über %s", x.label(other), short8(other), via)
		}
		if len(es) > objectBudget { // count per place instead of listing every row
			k := s
			if e.table == "code" {
				k = "Code " + x.label(other)
			} else {
				k = x.label(x.anchor(other)) + " · " + kind(x.table[other]) + " über " + e.table + "." + e.col
			}
			if group[k] == 0 {
				order = append(order, k)
			}
			group[k]++
			continue
		}
		l = append(l, s)
	}
	for _, k := range order {
		if group[k] > 1 {
			k += fmt.Sprintf(" (%d×)", group[k])
		}
		l = append(l, k)
	}
	return l
}

// export is the machine form: full UUIDs, kinds and places.
func (x *refIndex) export(id string) map[string]any {
	edge := func(e refEdge, other string) map[string]any {
		m := map[string]any{"id": other, "art": x.table[other], "name": x.label(other), "tabelle": e.table, "spalte": e.col}
		if e.table == "code" {
			m["zeile"], m["text"] = e.line, x.codeText(e.text)
		}
		if e.own {
			m["besitz"] = true
		}
		return m
	}
	var in, out []map[string]any
	for _, e := range x.in[id] {
		in = append(in, edge(e, e.from))
	}
	for _, e := range x.out[id] {
		out = append(out, edge(e, e.to))
	}
	return map[string]any{"id": id, "art": x.table[id], "name": x.label(id), "gehoertZu": x.owner[id],
		"teile": x.children[id], "verweistAuf": out, "verwendetVon": in}
}
