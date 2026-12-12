package tools

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"reimdall/versionpkg"
)

type UIArgs struct {
	Text       string   `json:"text,omitempty" jsonschema:"Suchtext in beliebiger REI3-Sprache (Teilwort genügt), z. B. Sicherung, backup, copias de seguridad"`
	Schluessel string   `json:"schluessel,omitempty" jsonschema:"Text-Schlüssel oder Anfang davon, z. B. admin.backups oder admin.config.token – listet alle Texte darunter (Inhalt einer Seite); ohne Treffer nennt die Antwort die vorhandenen Schlüssel"`
	Sprachen   []string `json:"sprachen,omitempty" jsonschema:"Sprach-Codes für Texte und Menüpfad, erste = Anzeigesprache; Standard de_de, en_us"`
	Max        int      `json:"max,omitempty" jsonschema:"höchstens so viele Treffer (Standard 10, höchstens 60)"`
}

type UIPlace struct {
	Pfad   string `json:"pfad,omitempty"`   // route in the REI3 web app (#/admin/backups)
	Menue  string `json:"menue,omitempty"`  // menu path in the display language
	Zugang string `json:"zugang,omitempty"` // how to get to the root or the dialog
}

type UIHit struct {
	Schluessel string            `json:"schluessel"`
	GefundenIn string            `json:"gefundenIn,omitempty"`
	Texte      map[string]string `json:"texte"`
	Orte       []UIPlace         `json:"orte,omitempty"`
}

type UIOut struct {
	FeatureRelease string   `json:"featureRelease"`
	Sprachen       []string `json:"sprachen"`
	Treffer        []UIHit  `json:"treffer"`
	Weitere        int      `json:"weitere,omitempty"`
	Vorhanden      []string `json:"vorhanden,omitempty"` // schluessel without hit: existing keys one level below the nearest prefix
	Hinweis        string   `json:"hinweis"`
}

const uiDesc = `Texte der REI3-Oberfläche in allen ${n} Sprachen mit Ort und Menüpfad (z. B. Admin › Sicherungen): „wo stelle ich X ein“, „wie heißt X auf Spanisch“. ` +
	`Mit text suchen, mit schluessel=<präfix> alle Texte einer Seite. Nur Plattform, nicht die Anwendungen.`

// latestUI returns the UI index of the newest feature release that has one.
func (d *Deps) latestUI() (string, *versionpkg.UIIndex) {
	fr := d.latestPackage(func(p *versionpkg.Package) bool { return p.UI != nil })
	if fr == "" {
		return "", nil
	}
	return fr, d.Packages[fr].UI
}

func (d *Deps) AddUI(s *mcp.Server) {
	_, u := d.latestUI()
	if u == nil {
		return
	}
	mcp.AddTool(s, &mcp.Tool{
		Name: "begriff_suchen", Title: "REI3-Oberfläche: Begriffe und Menüpfade",
		Description: strings.Replace(uiDesc, "${n}", fmt.Sprint(len(u.Languages)), 1),
		InputSchema: inputSchema[UIArgs](map[string][]string{"sprachen": u.Languages}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "begriff_suchen", d.uiSearch))
}

func (d *Deps) uiSearch(_ context.Context, _ *mcp.CallToolRequest, a UIArgs) (*mcp.CallToolResult, UIOut, error) {
	fr, u := d.latestUI()
	out := UIOut{FeatureRelease: fr, Treffer: []UIHit{},
		Hinweis: "Texte aus dem REI3-Quellcode (www/langs). Menüpfade beginnen beim Zugang; Admin und Builder sehen nur Admins. " +
			"Bezeichnungen installierter Anwendungen stehen nicht hier."}
	langs := a.Sprachen
	if len(langs) == 0 {
		langs = []string{"de_de", "en_us"}
	}
	for _, l := range langs {
		if !slices.Contains(u.Languages, l) {
			return nil, out, fmt.Errorf("unbekannte Sprache %q; vorhanden: %s", l, strings.Join(u.Languages, ", "))
		}
	}
	out.Sprachen = langs
	limit := a.Max
	if limit <= 0 {
		limit = 10
	}
	limit = min(limit, 60)
	q := strings.ToLower(strings.TrimSpace(a.Text))
	prefix := strings.ToLower(strings.TrimSpace(a.Schluessel))
	if q == "" && prefix == "" {
		return nil, out, fmt.Errorf("text oder schluessel angeben")
	}

	type cand struct {
		key, lang string
		score     int
	}
	var cs []cand
	for k, e := range u.Keys {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(k), prefix) {
			continue
		}
		if q == "" {
			cs = append(cs, cand{key: k})
			continue
		}
		best := cand{score: -1}
		for l, t := range e.T {
			if sc := matchScore(strings.ToLower(t), q); sc >= 0 && (best.score < 0 || sc < best.score ||
				sc == best.score && slices.Contains(langs, l) && !slices.Contains(langs, best.lang)) {
				best = cand{key: k, lang: l, score: sc}
			}
		}
		if strings.Contains(strings.ToLower(k), q) && (best.score < 0 || best.score > 3) {
			best = cand{key: k, score: 3}
		}
		if best.score >= 0 {
			// Menu entries and page titles first: they answer "where is X".
			if strings.Contains(k, ".navigation") || strings.HasSuffix(k, ".title") || strings.HasPrefix(k, "generic.") && len(e.C) > 0 {
				best.score -= 2
			}
			if len(e.C) == 0 { // not shown anywhere we could resolve
				best.score += 2
			}
			cs = append(cs, best)
		}
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].score != cs[j].score {
			return cs[i].score < cs[j].score
		}
		li, lj := len(u.Keys[cs[i].key].T[langs[0]]), len(u.Keys[cs[j].key].T[langs[0]])
		if li != lj && q != "" {
			return li < lj
		}
		return cs[i].key < cs[j].key
	})
	if len(cs) > limit {
		out.Weitere, cs = len(cs)-limit, cs[:limit]
	}
	if len(cs) == 0 && q != "" {
		out.Hinweis = d.uiMiss(u, q) + out.Hinweis
	}
	if len(cs) == 0 && prefix != "" {
		out.Vorhanden = nearKeys(u, prefix)
	}
	for _, c := range cs {
		e := u.Keys[c.key]
		h := UIHit{Schluessel: c.key, Texte: map[string]string{}}
		for _, l := range langs {
			h.Texte[l] = e.T[l]
		}
		if c.lang != "" && !slices.Contains(langs, c.lang) {
			h.GefundenIn, h.Texte[c.lang] = c.lang, e.T[c.lang]
		}
		h.Orte = uiPlaces(u, e.C, langs[0])
		out.Treffer = append(out.Treffer, h)
	}
	return nil, out, nil
}

// uiMiss says where a term without a hit leads: single words with hits, handbook topics naming it.
func (d *Deps) uiMiss(u *versionpkg.UIIndex, q string) string {
	var words, topics []string
	for _, w := range strings.Fields(q) {
		if len(w) < 4 || w == q {
			continue
		}
		n := 0
		for _, e := range u.Keys {
			for _, t := range e.T {
				if strings.Contains(strings.ToLower(t), w) {
					n++
					break
				}
			}
		}
		if n > 0 {
			words = append(words, fmt.Sprintf("%s (%d)", w, n))
		}
	}
	if _, h := d.latestHandbook(); h != nil {
		for name, t := range h.Topics {
			if strings.Contains(strings.ToLower(t.Text), q) || slices.Contains(t.Aliases, q) {
				topics = append(topics, name)
			}
		}
		slices.Sort(topics)
	}
	s := "Kein Text der Oberfläche enthält den Suchbegriff. "
	if len(words) > 0 {
		s += "Einzelne Wörter mit Treffern: " + strings.Join(words, ", ") + ". "
	}
	if len(topics) > 0 {
		return s + "Im Handbuch genannt: handbuch_lesen thema=" + strings.Join(topics, " | ") + ". "
	}
	return s + "Das Handbuch nennt ihn auch nicht; Konzepte zeigt handbuch_lesen ohne thema. "
}

// nearKeys names the keys one level below the longest dotted prefix of p that exists, so a
// guessed key leads to the real ones in the next call (at most 100).
func nearKeys(u *versionpkg.UIIndex, p string) []string {
	for {
		i := strings.LastIndex(p, ".")
		if i < 0 {
			return nil
		}
		p = p[:i]
		seen := map[string]bool{}
		for k := range u.Keys {
			rest, ok := strings.CutPrefix(strings.ToLower(k), p+".")
			if !ok {
				continue
			}
			n := len(k) - len(rest) // keep the original case
			if i := strings.Index(rest, "."); i >= 0 {
				seen[k[:n+i]+".…"] = true
			} else {
				seen[k] = true
			}
		}
		if len(seen) > 0 {
			out := slices.Sorted(maps.Keys(seen))
			return out[:min(len(out), 100)]
		}
	}
}

// matchScore: 0 equal, 1 prefix, 2 word start, 3 substring, -1 no match.
func matchScore(t, q string) int {
	switch i := strings.Index(t, q); {
	case i < 0:
		return -1
	case t == q:
		return 0
	case i == 0:
		return 1
	case !isLetter(t[i-1]):
		return 2
	}
	return 3
}

func isLetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b >= 0x80 }

// uiPlaces resolves components to distinct places (at most 4), menu rendered in lang.
func uiPlaces(u *versionpkg.UIIndex, comps []string, lang string) []UIPlace {
	var out []UIPlace
	seen := map[string]bool{}
	add := func(p UIPlace) {
		k := p.Pfad + "|" + p.Menue + "|" + p.Zugang
		if !seen[k] && len(out) < 4 {
			seen[k] = true
			out = append(out, p)
		}
	}
	for _, c := range comps {
		comp, ok := u.Components[c]
		if !ok {
			continue
		}
		for _, r := range comp.Routes {
			names := make([]string, 0, len(r.Menu))
			for _, k := range r.Menu {
				names = append(names, u.Keys[k].T[lang])
			}
			root := strings.SplitN(strings.TrimPrefix(r.Path, "/"), "/", 2)[0]
			add(UIPlace{Pfad: "#" + r.Path, Menue: strings.Join(names, " › "), Zugang: u.Entries[root]})
		}
		for _, w := range comp.Within {
			if z, ok := u.Entries[w]; ok {
				add(UIPlace{Zugang: z})
			}
		}
	}
	return out
}
