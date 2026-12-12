package tools

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type RolesArgs struct {
	Target
	Modul    string `json:"modul" jsonschema:"Modul, dessen Rollen und Relationen gezeigt werden, z. B. lsw_tickets"`
	Relation string `json:"relation,omitempty" jsonschema:"Nur diese Relation (Name im Modul oder modul.relation)"`
}

type RolesOut struct {
	Instanz    string   `json:"instanz"`
	Modul      string   `json:"modul"`
	Rollen     []string `json:"rollen"`
	Relationen []string `json:"relationen"`
	Attribute  []string `json:"attribute,omitempty"`
	Weitere    []string `json:"weitere,omitempty"` // APIs, collections, client events
	Menues     []string `json:"menues,omitempty"`
	Frontend   string   `json:"backendMitFrontendAufruf,omitempty"`
	Hinweis    string   `json:"hinweis"`
}

const rolesDesc = `Rollenmatrix eines Moduls: Rollen, wirksame Rechte je Relation und Attribut, Richtlinien, Rechte auf APIs, Sammlungen, Suchleisten und Client-Events, ` +
	`Menüs je Rolle und Backend-Funktionen mit Frontend-Aufruf. Mit relation eingrenzen.`

func (d *Deps) AddRoles(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "rollenmatrix", Title: "Rollen und Rechte eines Moduls", Description: rolesDesc,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "rollenmatrix", d.roles))
}

var accessSign = map[string]string{"0": "–", "1": "L", "2": "S", "3": "X"}

func (d *Deps) roles(ctx context.Context, _ *mcp.CallToolRequest, a RolesArgs) (*mcp.CallToolResult, RolesOut, error) {
	out := RolesOut{Instanz: a.Instanz, Modul: a.Modul,
		Hinweis: "Stufen: L = lesen, S = schreiben, X = löschen, – = ausdrücklich keine, * = über eine Kind-Rolle; R = Richtlinie (Datensatzfilter). Rechte wirken kumulativ: ein Benutzer erhält die höchste Stufe aus seinen Rollen, deren Kind-Rollen (rekursiv) und allen everyone-Rollen aller Module. " +
			"Attribut-Rechte gehen dem Relationsrecht vor. Richtlinien filtern nur Zugriffe über Oberfläche und API, nicht im Backend-Code. " +
			"Logins direkt: ohne Vererbung und everyone; wer welche Rolle hat, zeigt REImdall nicht."}
	pool, _, err := d.Ready(ctx, a.Instanz, "review")
	if err != nil {
		return nil, out, err
	}
	type role struct{ id, name, label string }
	var roles []role
	name := map[string]string{} // role id -> short name (own module without prefix)
	if err := scanAll(ctx, pool, `
		SELECT r.id::text, m.name, r.name, r.content::text, r.assignable,
			COALESCE((SELECT string_agg(cm.name || '.' || c.name, ', ' ORDER BY cm.name, c.name) FROM app.role_child rc
				JOIN app.role c ON c.id = rc.role_id_child JOIN app.module cm ON cm.id = c.module_id WHERE rc.role_id = r.id), '')
		FROM app.role r JOIN app.module m ON m.id = r.module_id WHERE m.name = $1 ORDER BY r.content <> 'everyone', r.name`,
		func(s []string) {
			n := s[2]
			l := n + " (" + s[3]
			if s[4] != "true" {
				l += ", nicht zuweisbar"
			}
			l += ", id " + s[0] + ")"
			if s[5] != "" {
				l += " · Kind-Rollen: " + strings.ReplaceAll(s[5], a.Modul+".", "")
			}
			roles = append(roles, role{s[0], n, l})
			name[s[0]] = n
		}, a.Modul); err != nil {
		return nil, out, err
	}
	if len(roles) == 0 {
		return nil, out, fmt.Errorf("Modul %q hat keine Rollen oder existiert nicht", a.Modul)
	}
	// Logins per role (V14, U27): only counts of direct assignments; login identities are never output.
	logins := map[string]string{}
	if err := scanAll(ctx, pool, `
		SELECT lr.role_id::text, count(*)::text FROM instance.login_role lr
		JOIN app.role r ON r.id = lr.role_id JOIN app.module m ON m.id = r.module_id
		WHERE m.name = $1 GROUP BY 1`, func(s []string) { logins[s[0]] = s[1] }, a.Modul); err != nil {
		return nil, out, err
	}
	for _, r := range roles {
		n := logins[r.id]
		if n == "" {
			n = "0"
		}
		out.Rollen = append(out.Rollen, r.label+" · Logins direkt: "+n)
	}
	// Children closure per own role (recursive, any module), for effective access.
	kids := map[string][]string{}
	if err := scanAll(ctx, pool, `
		WITH RECURSIVE k AS (
			SELECT rc.role_id AS root, rc.role_id_child AS child FROM app.role_child rc
			JOIN app.role r ON r.id = rc.role_id JOIN app.module m ON m.id = r.module_id WHERE m.name = $1
			UNION SELECT k.root, rc.role_id_child FROM k JOIN app.role_child rc ON rc.role_id = k.child)
		SELECT root::text, child::text FROM k`,
		func(s []string) { kids[s[0]] = append(kids[s[0]], s[1]) }, a.Modul); err != nil {
		return nil, out, err
	}
	// All access rows of the module's relations/attributes/... for own roles and their children.
	direct := map[string]map[string]int{} // object key -> role id -> access
	label := map[string]string{}
	add := func(key, lbl, roleID, access string) {
		if direct[key] == nil {
			direct[key] = map[string]int{}
		}
		var v int
		fmt.Sscan(access, &v)
		direct[key][roleID] = v
		label[key] = lbl
	}
	rel := strings.TrimPrefix(strings.ToLower(a.Relation), a.Modul+".")
	if err := scanAll(ctx, pool, `
		SELECT ra.role_id::text, ra.access::text,
			CASE WHEN ra.attribute_id IS NOT NULL THEN 'a:' || ar.name || '.' || at.name
			     WHEN ra.relation_id IS NOT NULL THEN 'r:' || r.name
			     WHEN ra.api_id IS NOT NULL THEN 'x:API ' || api.name
			     WHEN ra.collection_id IS NOT NULL THEN 'x:Sammlung ' || co.name
			     WHEN ra.search_bar_id IS NOT NULL THEN 'x:Suchleiste ' || sb.name
			     WHEN ra.client_event_id IS NOT NULL THEN 'x:Client-Event ' || left(ra.client_event_id::text, 8)
			     WHEN ra.menu_id IS NOT NULL THEN 'm:' || COALESCE(f.name, 'Menü ' || left(ra.menu_id::text, 8))
			     ELSE '' END
		FROM app.role_access ra
		LEFT JOIN app.attribute at ON at.id = ra.attribute_id LEFT JOIN app.relation ar ON ar.id = at.relation_id
		LEFT JOIN app.relation r ON r.id = ra.relation_id
		LEFT JOIN app.api api ON api.id = ra.api_id LEFT JOIN app.collection co ON co.id = ra.collection_id
		LEFT JOIN app.menu mn ON mn.id = ra.menu_id LEFT JOIN app.form f ON f.id = mn.form_id
		LEFT JOIN app.search_bar sb ON sb.id = ra.search_bar_id
		JOIN app.module m ON m.id = COALESCE(ar.module_id, r.module_id, api.module_id, co.module_id, sb.module_id,
			(SELECT module_id FROM app.client_event WHERE id = ra.client_event_id), f.module_id)
		WHERE m.name = $1`,
		func(s []string) {
			if s[2] != "" {
				add(s[2], s[2][2:], s[0], s[1])
			}
		}, a.Modul); err != nil {
		return nil, out, err
	}
	// Search bars, APIs and collections without any role access: only admins reach them.
	if err := scanAll(ctx, pool, `
		SELECT 'x:Suchleiste ' || s.name FROM app.search_bar s JOIN app.module m ON m.id = s.module_id WHERE m.name = $1
		UNION ALL SELECT 'x:API ' || a.name FROM app.api a JOIN app.module m ON m.id = a.module_id WHERE m.name = $1
		UNION ALL SELECT 'x:Sammlung ' || c.name FROM app.collection c JOIN app.module m ON m.id = c.module_id WHERE m.name = $1`,
		func(s []string) {
			if direct[s[0]] == nil {
				direct[s[0]] = map[string]int{}
				label[s[0]] = s[0][2:]
			}
		}, a.Modul); err != nil {
		return nil, out, err
	}
	policies := map[string][]string{} // relation -> role ids with a policy
	if err := scanAll(ctx, pool, `SELECT r.name, p.role_id::text FROM app.relation_policy p JOIN app.relation r ON r.id = p.relation_id
		JOIN app.module m ON m.id = r.module_id WHERE m.name = $1`,
		func(s []string) { policies[s[0]] = append(policies[s[0]], s[1]) }, a.Modul); err != nil {
		return nil, out, err
	}
	var rels []string
	if err := scanAll(ctx, pool, `SELECT r.name FROM app.relation r JOIN app.module m ON m.id = r.module_id WHERE m.name = $1 ORDER BY 1`,
		func(s []string) { rels = append(rels, s[0]) }, a.Modul); err != nil {
		return nil, out, err
	}

	// effective access of a role: own value, else highest of its children (marked *).
	cell := func(key, roleID string) string {
		m := direct[key]
		if v, ok := m[roleID]; ok {
			return accessSign[fmt.Sprint(v)]
		}
		best := -1
		for _, k := range kids[roleID] {
			if v, ok := m[k]; ok && v > best {
				best = v
			}
		}
		if best >= 0 {
			return accessSign[fmt.Sprint(best)] + "*"
		}
		return ""
	}
	row := func(key string) string {
		var c []string
		for _, r := range roles {
			if v := cell(key, r.id); v != "" {
				c = append(c, r.name+"="+v)
			}
		}
		return strings.Join(c, " ")
	}
	for _, r := range rels {
		if rel != "" && r != rel {
			continue
		}
		s := row("r:" + r)
		if s == "" {
			s = "keine Rolle des Moduls"
		}
		if p := policies[r]; len(p) > 0 {
			var pn []string
			for _, id := range p {
				pn = append(pn, cmpName(name, id))
			}
			s += " · R: " + strings.Join(slices.Compact(pn), ", ")
		}
		out.Relationen = append(out.Relationen, r+": "+s)
	}
	attrGroups := map[string][]string{}
	var attrOrder []string
	for _, k := range slices.Sorted(maps.Keys(direct)) {
		if rel != "" && k[0] == 'a' && !strings.HasPrefix(k, "a:"+rel+".") {
			continue
		}
		if rel != "" && k[0] != 'a' {
			continue
		}
		s := row(k)
		if s == "" && k[0] == 'x' {
			s = "keine Rolle dieses Moduls hat Zugriff"
			switch {
			case strings.HasPrefix(label[k], "Suchleiste "):
				s += " – für Benutzer unsichtbar (www/comps/globalSearch.js 241)"
			case strings.HasPrefix(label[k], "Sammlung "):
				s += " – wird im Browser nie geladen (www/comps/shared/collection.js 162)"
			case strings.HasPrefix(label[k], "API "):
				s += " – jeder Aufruf endet mit 403 (handler/api/api.go 151)"
			}
		}
		if s == "" {
			continue
		}
		switch k[0] {
		case 'a': // grouped below: relation + rights -> attributes
			r, at, _ := strings.Cut(label[k], ".")
			gk := r + "|" + s
			if _, ok := attrGroups[gk]; !ok {
				attrOrder = append(attrOrder, gk)
			}
			attrGroups[gk] = append(attrGroups[gk], at)
		case 'x':
			if rel == "" {
				out.Weitere = append(out.Weitere, label[k]+": "+s)
			}
		}
	}
	for _, gk := range attrOrder {
		r, rights, _ := strings.Cut(gk, "|")
		out.Attribute = append(out.Attribute, r+" ("+strings.Join(attrGroups[gk], ", ")+"): "+rights)
	}
	if rel == "" {
		menus := map[string][]string{}
		for k := range direct {
			if k[0] != 'm' {
				continue
			}
			for _, r := range roles {
				if v := cell(k, r.id); v != "" && v != "–" {
					menus[r.name] = append(menus[r.name], label[k])
				}
			}
		}
		for _, r := range roles {
			if m := menus[r.name]; len(m) > 0 {
				slices.Sort(m)
				out.Menues = append(out.Menues, r.name+": "+strings.Join(slices.Compact(m), ", "))
			}
		}
		var fe []string
		if err := scanAll(ctx, pool, `SELECT f.name FROM app.pg_function f JOIN app.module m ON m.id = f.module_id
			WHERE m.name = $1 AND f.is_frontend_exec ORDER BY 1`, func(s []string) { fe = append(fe, s[0]) }, a.Modul); err != nil {
			return nil, out, err
		}
		out.Frontend = strings.Join(fe, ", ")
	}
	return nil, out, nil
}

func cmpName(name map[string]string, id string) string {
	if n, ok := name[id]; ok {
		return n
	}
	return "Rolle " + id[:8] + " (anderes Modul)"
}
