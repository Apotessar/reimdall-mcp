package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance package. A reviewer marks changed objects as checked; the mark is bound
// to the object's fingerprint and expires when the object changes afterwards. Marks live only in
// REImdall's state file – nothing is written to REI3.

type review struct {
	Hash   string // fingerprint at review time ("gelöscht" for a deleted object)
	By     string // token name
	At     time.Time
	Note   string `json:",omitempty"`
	Module string
	Kind   string
	Name   string
}

const deletedHash = "gelöscht"

// curHash is the object's fingerprint now; w.mu must be held.
func (w *watcher) curHash(e ChangeEvent) string {
	if e.Was == "gelöscht" {
		return deletedHash
	}
	for id, n := range w.names {
		if n == e.Module {
			return w.snap[id][e.ID].hash
		}
	}
	return ""
}

type AcceptArgs struct {
	Target
	Modul  string `json:"modul" jsonschema:"Modul, dessen Änderungen seit der aktuellen Version abgenommen werden"`
	Format string `json:"format,omitempty" jsonschema:"text (Standard) oder markdown (Abnahmeprotokoll/Versionshinweis)"`
}

type AcceptOut struct {
	Instanz  string   `json:"instanz"`
	Modul    string   `json:"modul"`
	Bezug    []string `json:"bezug"`
	Stand    string   `json:"stand"` // counts
	Objekte  []string `json:"objekte"`
	Befunde  []string `json:"befunde,omitempty"`
	Markdown string   `json:"markdown,omitempty"`
	Hinweis  string   `json:"hinweis"`
}

type MarkArgs struct {
	Target
	Modul    string   `json:"modul" jsonschema:"Modul"`
	Objekte  []string `json:"objekte" jsonschema:"Geprüfte Objekte aus abnahme_zeigen: Name, Kurz-ID (8 Zeichen) oder alle"`
	Notiz    string   `json:"notiz,omitempty" jsonschema:"Kurze Notiz zur Prüfung"`
	Aufheben bool     `json:"aufheben,omitempty" jsonschema:"true: Markierung entfernen"`
}

type MarkOut struct {
	Instanz  string   `json:"instanz"`
	Markiert []string `json:"markiert"`
	Hinweis  string   `json:"hinweis"`
}

func (d *Deps) AddAcceptShow(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "abnahme_zeigen", Title: "Abnahmepaket eines Moduls",
		Description: `Alles, was sich in einem Modul seit seiner aktuellen Version geändert hat, mit Befunden nach Schwere und Prüfstatus je Objekt (geprüft, offen, verfallen = nach der Prüfung erneut geändert). format=markdown liefert ein Abnahmeprotokoll bzw. einen Versionshinweis.`,
		InputSchema: inputSchema[AcceptArgs](map[string][]string{"format": {"text", "markdown"}}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, Audited(d, "abnahme_zeigen", d.acceptShow))
}

func (d *Deps) AddAcceptMark(s *mcp.Server) {
	f := false
	mcp.AddTool(s, &mcp.Tool{
		Name: "abnahme_markieren", Title: "Objekte als geprüft markieren",
		Description: `Markiert geänderte Objekte eines Moduls als geprüft (an ihren aktuellen Inhalt gebunden: ändert sich ein Objekt danach, verfällt die Markierung). Prüfer ist der Token-Name. Schreibt nur in REImdalls eigene Statusdatei, nie in REI3.`,
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true, DestructiveHint: &f},
	}, Audited(d, "abnahme_markieren", d.acceptMark))
}

type accItem struct {
	e      ChangeEvent
	status string // geprüft | offen | verfallen
	rv     review
}

func (d *Deps) acceptItems(ctx context.Context, inst, modul string) (versionSet, []accItem, error) {
	if modul == "" {
		return versionSet{}, nil, fmt.Errorf("modul fehlt")
	}
	vs, err := d.versionEvents(ctx, inst, modul)
	if err != nil {
		return vs, nil, err
	}
	w := d.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	var items []accItem
	for _, e := range vs.evs {
		it := accItem{e: e, status: "offen"}
		if rv, ok := w.reviews[e.ID]; ok {
			it.rv, it.status = rv, "verfallen"
			if rv.Hash == w.curHash(e) {
				it.status = "geprüft"
			}
		}
		items = append(items, it)
	}
	return vs, items, nil
}

func (d *Deps) acceptShow(ctx context.Context, _ *mcp.CallToolRequest, a AcceptArgs) (*mcp.CallToolResult, AcceptOut, error) {
	out := AcceptOut{Instanz: a.Instanz, Modul: a.Modul, Objekte: []string{}}
	if _, _, err := d.Ready(ctx, a.Instanz, "review"); err != nil {
		return nil, out, err
	}
	vs, items, err := d.acceptItems(ctx, a.Instanz, a.Modul)
	if err != nil {
		return nil, out, err
	}
	out.Bezug = vs.bezug
	n := map[string]int{}
	for _, it := range items {
		n[it.status]++
		line := "[" + it.status + "] " + eventLine(it.e, false) + " · id " + short8(it.e.ID)
		if it.status != "offen" {
			line += fmt.Sprintf(" · geprüft von %s am %s", it.rv.By, it.rv.At.Format(dateMinute))
			if it.rv.Note != "" {
				line += " (" + it.rv.Note + ")"
			}
		}
		out.Objekte = append(out.Objekte, line)
	}
	if len(vs.evs) > 0 {
		out.Befunde, _ = d.checkChanges(ctx, a.Instanz, slices.Clone(vs.evs))
	}
	fehler := 0
	for _, b := range out.Befunde {
		if strings.HasPrefix(b, "FEHLER") {
			fehler++
		}
	}
	out.Stand = fmt.Sprintf("%d Änderungen: %d geprüft, %d offen, %d verfallen; %d FEHLER", len(items), n["geprüft"], n["offen"], n["verfallen"], fehler)
	if len(items) == 0 {
		out.Stand = "keine Änderungen seit der Version"
	}
	if a.Format == "markdown" {
		out.Markdown = acceptMarkdown(a.Modul, vs, items, out.Befunde, out.Stand)
		out.Objekte, out.Befunde = nil, nil // the document carries them
	}
	out.Hinweis = "Prüfstatus ist an den Inhalt gebunden: verfallen = nach der Prüfung erneut geändert. Markieren mit abnahme_markieren (Name, Kurz-ID oder alle)."
	return nil, out, nil
}

func acceptMarkdown(modul string, vs versionSet, items []accItem, befunde []string, stand string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Abnahme %s\n\nÄnderungen seit der aktuellen Version · erstellt %s\n\n", modul, time.Now().Format(dateMinute))
	for _, r := range vs.bezug {
		fmt.Fprintf(&b, "- Bezug: %s\n", r)
	}
	fmt.Fprintf(&b, "- Stand: %s\n\n", stand)
	if len(items) > 0 {
		b.WriteString("| Status | Art | Objekt | Änderung | Geprüft |\n|---|---|---|---|---|\n")
		for _, it := range items {
			ch := it.e.Was
			if it.e.Detail != "" {
				ch += ": " + it.e.Detail
			}
			if it.e.PrevName != "" {
				ch += " (vorher " + it.e.PrevName + ")"
			}
			by := ""
			if it.status != "offen" {
				by = it.rv.By + ", " + it.rv.At.Format("2006-01-02")
				if it.rv.Note != "" {
					by += " – " + it.rv.Note
				}
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", it.status, it.e.Kind, mdCell(it.e.Name), mdCell(ch), mdCell(by))
		}
	}
	if len(befunde) > 0 {
		b.WriteString("\n## Befunde\n\n")
		for _, f := range befunde {
			fmt.Fprintf(&b, "- %s\n", f)
		}
	}
	return b.String()
}

func mdCell(s string) string { return strings.ReplaceAll(s, "|", "\\|") }

func (d *Deps) acceptMark(ctx context.Context, _ *mcp.CallToolRequest, a MarkArgs) (*mcp.CallToolResult, MarkOut, error) {
	out := MarkOut{Instanz: a.Instanz, Markiert: []string{}}
	if _, _, err := d.Ready(ctx, a.Instanz, "review"); err != nil {
		return nil, out, err
	}
	if len(a.Objekte) == 0 {
		return nil, out, fmt.Errorf("objekte fehlt (Name, Kurz-ID oder alle)")
	}
	vs, _, err := d.acceptItems(ctx, a.Instanz, a.Modul)
	if err != nil {
		return nil, out, err
	}
	var pick []ChangeEvent
	var missing []string
	for _, o := range a.Objekte {
		o = strings.TrimSpace(strings.ToLower(o))
		found := false
		for _, e := range vs.evs {
			if o == "alle" || strings.HasPrefix(e.ID, o) && len(o) >= 8 || strings.EqualFold(e.Name, o) || strings.EqualFold(e.Kind+" "+e.Name, o) {
				if !slices.ContainsFunc(pick, func(p ChangeEvent) bool { return p.ID == e.ID }) {
					pick = append(pick, e)
				}
				found = true
			}
		}
		if !found {
			missing = append(missing, o)
		}
	}
	if len(missing) > 0 {
		return nil, out, fmt.Errorf("nicht unter den Änderungen seit der Version: %s (abnahme_zeigen nennt Namen und Kurz-IDs)", strings.Join(missing, ", "))
	}
	caller, _ := callerFrom(ctx)
	w := d.watch
	w.mu.Lock()
	for _, e := range pick {
		if a.Aufheben {
			delete(w.reviews, e.ID)
			out.Markiert = append(out.Markiert, "aufgehoben: "+e.Kind+" "+e.Name)
			continue
		}
		w.reviews[e.ID] = review{Hash: w.curHash(e), By: caller.Name, At: time.Now(), Note: a.Notiz, Module: e.Module, Kind: e.Kind, Name: e.Name}
		out.Markiert = append(out.Markiert, "geprüft: "+e.Kind+" "+e.Name)
	}
	w.save()
	w.mu.Unlock()
	out.Hinweis = "Gespeichert in REImdalls Statusdatei (nicht in REI3). Ändert sich ein Objekt danach, zeigt abnahme_zeigen es als verfallen."
	return nil, out, nil
}
