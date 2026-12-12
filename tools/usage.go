package tools

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// M1: "where is X used?" in one call instead of reading every function and query.

type UsageArgs struct {
	Target
	Objekt string `json:"objekt,omitempty" jsonschema:"modul.relation.attribut (alle Verwendungen eines Attributs) oder modul.relation (Verwendungen einer Relation)"`
	Text   string `json:"text,omitempty" jsonschema:"Freitext im Code aller Backend- und Frontend-Funktionen (ohne Groß/Klein), z. B. ein Funktions-, Variablen- oder Spaltenname"`
	Modul  string `json:"modul,omitempty" jsonschema:"Nur Code dieses Moduls durchsuchen (Standard: alle Module)"`
}

type UsageOut struct {
	Instanz  string   `json:"instanz"`
	Objekt   string   `json:"objekt,omitempty"`
	Modell   []string `json:"modell,omitempty"`
	Code     []string `json:"code,omitempty"`
	Hinweis  string   `json:"hinweis,omitempty"`
	Gekuerzt string   `json:"gekuerzt,omitempty"`
}

const usageDesc = `Wo wird etwas verwendet? Ein Aufruf statt vieler funktion_zeigen/abfrage_zeigen; objekt auch als UUID oder Kurz-ID. ` +
	`objekt=modul.relation.attribut: Spalten, Filter, Sortierungen, Joins (mit Formular/Sammlung/API), Formularfelder, Kalender/Kanban/Karte, Indizes, Datensatztitel, Vorgaben, Rechte, PDF, ` +
	`Backend-Funktionen laut REI3-Abhängigkeiten und Codezeilen mit dem Namen. objekt=modul.relation: Abfragen, Beziehungsattribute, Funktionen, Rechte. ` +
	`text=…: Codezeilen aller Backend- und Frontend-Funktionen mit Zeilennummer (für funktion_zeigen zeile=). Für Fragen wie „was muss ich anpassen, wenn …“.`

func (d *Deps) AddUsage(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "verwendung", Title: "Verwendungen suchen", Description: usageDesc,
		InputSchema: inputSchema[UsageArgs](nil),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "verwendung", d.usage))
}

// usageBudget limits code lines; model references are short and always complete.
const usageBudget = 120

func (d *Deps) usage(ctx context.Context, _ *mcp.CallToolRequest, a UsageArgs) (*mcp.CallToolResult, UsageOut, error) {
	out := UsageOut{Instanz: a.Instanz, Objekt: a.Objekt}
	if a.Objekt == "" && a.Text == "" {
		return nil, out, fmt.Errorf("objekt (modul.relation[.attribut]) oder text angeben")
	}
	pool, _, err := d.Ready(ctx, a.Instanz, "review")
	if err != nil {
		return nil, out, err
	}
	if a.Objekt != "" { // all references by UUID from the reference index
		x, err := d.refs(ctx, a.Instanz)
		if err != nil {
			return nil, out, err
		}
		ids, err := x.resolve(a.Objekt)
		if err != nil {
			return nil, out, err
		}
		if len(ids) > 1 {
			var l []string
			for _, id := range ids[:min(len(ids), 15)] {
				l = append(l, x.label(id)+" ["+short8(id)+"]")
			}
			return nil, out, fmt.Errorf("mehrdeutig: %s", strings.Join(l, ", "))
		}
		id := ids[0]
		out.Objekt = x.label(id) + " [" + short8(id) + "]"
		count := map[string]int{}
		var order []string
		codeLines := map[string][]string{}
		var fns []string
		for _, e := range x.in[id] {
			if e.table == "code" {
				approx := ""
				if x.codeOff[e.from] {
					approx = "≈"
				}
				if codeLines[e.from] == nil {
					fns = append(fns, e.from)
				}
				codeLines[e.from] = append(codeLines[e.from], fmt.Sprintf("Z.%s%d %s", approx, e.line, x.codeText(e.text)))
				continue
			}
			l := kind(x.table[e.from])
			if e.prop {
				l = kind(e.table)
			}
			if an := x.anchor(e.from); an != "" && an != e.from {
				l += " in " + x.label(an)
			} else {
				l = x.label(e.from)
			}
			if count[l] == 0 {
				order = append(order, l)
			}
			count[l]++
		}
		for _, l := range order {
			if count[l] > 1 {
				l += fmt.Sprintf(" (%d×)", count[l])
			}
			out.Modell = append(out.Modell, l)
		}
		for _, f := range fns {
			l := codeLines[f]
			more := ""
			if len(l) > 3 {
				more = fmt.Sprintf(" · +%d weitere Zeilen", len(l)-3)
				l = l[:3]
			}
			out.Code = append(out.Code, x.label(f)+" ["+short8(f)+"]: "+strings.Join(l, " | ")+more)
		}
		if len(out.Modell) == 0 {
			out.Modell = []string{"keine Verwendung im Modell"}
		}
		if len(out.Code) == 0 {
			out.Code = []string{"keine Codezeile"}
		}
		out.Hinweis = "Alle Verweise über die UUID (Modell und gespeicherter Code, vollständig, keine Namensverwechslung). Einzelnes Element: objekt_zeigen id=<Kurz-ID>. Code lesen: funktion_zeigen zeile=N („≈“: Zeile kann abweichen)."
		return nil, out, nil
	}
	pattern := a.Text
	// Code lines with the name: a text match (also other relations' attributes of the same name). Backend code from
	// PostgreSQL (real names, same line numbers as funktion_zeigen); app.pg_function stores IDs as placeholders.
	re, err := regexp.Compile(`(?i)` + regexp.QuoteMeta(pattern))
	if a.Objekt != "" {
		re, err = regexp.Compile(`(?i)\b` + regexp.QuoteMeta(pattern) + `\b`)
	}
	if err != nil {
		return nil, out, err
	}
	n := 0
	if err := scanAll(ctx, pool, `
		SELECT 'Backend ' || n.nspname || '.' || p.proname, p.prosrc FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname IN (SELECT name FROM app.module) AND ($2 = '' OR n.nspname = $2) AND p.prosrc ILIKE '%' || $1 || '%'
		UNION ALL SELECT 'Frontend ' || m.name || '.' || j.name || COALESCE(' [Formular ' || fo.name || ']', ''), j.code_function
		FROM app.js_function j JOIN app.module m ON m.id = j.module_id LEFT JOIN app.form fo ON fo.id = j.form_id
		WHERE ($2 = '' OR m.name = $2) AND j.code_function ILIKE '%' || $1 || '%'
		ORDER BY 1`, func(s []string) {
		var hits []string
		for i, l := range strings.Split(s[1], "\n") {
			if re.MatchString(l) {
				hits = append(hits, fmt.Sprintf("Z.%d %s", i+1, clip(strings.TrimSpace(l), 90)))
			}
		}
		if len(hits) == 0 {
			return
		}
		n++
		if n > usageBudget/3 {
			return
		}
		more := ""
		if len(hits) > 3 {
			more = fmt.Sprintf(" · +%d weitere Zeilen", len(hits)-3)
			hits = hits[:3]
		}
		out.Code = append(out.Code, s[0]+": "+strings.Join(hits, " | ")+more)
	}, pattern, a.Modul); err != nil {
		return nil, out, err
	}
	if n > usageBudget/3 {
		out.Gekuerzt = fmt.Sprintf("%d von %d Funktionen gezeigt; mit modul= eingrenzen", usageBudget/3, n)
	}
	if len(out.Code) == 0 {
		out.Code = []string{"keine Codezeile"}
	}
	if a.Objekt != "" {
		out.Hinweis = "modell: Verweise über die ID (vollständig). code: Textsuche nach dem Namen – kann gleichnamige Attribute anderer Relationen treffen. Codestelle lesen: funktion_zeigen/frontend_funktion_zeigen zeile=N."
	}
	return nil, out, nil
}
