package tools

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// PDF documents: document templates (app.doc*) with their source query, pages, fields, list
// columns (incl. column functions) and states; who opens them (form buttons/actions via app.open_doc, with
// the user's login and rights) and which backend functions queue them (instance.pdf_create_attach/_export,
// spooler with login -1, i.e. without rights and policies: data/data_get.go 270, data/data.go 168).

type DocArgs struct {
	Target
	Modul    string `json:"modul" jsonschema:"Modul, z. B. lsw_tickets"`
	Dokument string `json:"dokument,omitempty" jsonschema:"Nur dieses Dokument (Name) mit Seiten, Feldern, Spalten und Zuständen"`
}

type DocOut struct {
	Instanz   string   `json:"instanz"`
	Modul     string   `json:"modul"`
	Dokumente []string `json:"dokumente,omitempty"`
	Seiten    []string `json:"seiten,omitempty"`
	Felder    []string `json:"felder,omitempty"`
	Zustaende []string `json:"zustaende,omitempty"`
	Setzt     []string `json:"ueberschreibt,omitempty"` // doc_set: values taken from data (filename, title, fonts …)
	Quelle    string   `json:"quelle,omitempty"`
	Geoeffnet []string `json:"geoeffnetVon,omitempty"`
	Erzeugt   []string `json:"erzeugtVon,omitempty"`
	Hinweis   string   `json:"hinweis"`
}

const docDesc = `PDF-Dokumente (Builder-Vorlagen) eines Moduls: Quelle mit Joins, Seiten, Felder, Spalten mit Spaltenfunktionen, Zustände. ` +
	`Zeigt, wer erzeugt: Formular-Schaltflächen/Aktionen (Browser, mit Rechten des Benutzers) und Backend-Funktionen über pdf_create_attach/_export (Spooler ohne Login und Rechte). ` +
	`Ohne dokument eine Übersicht.`

func (d *Deps) AddDoc(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "dokument_zeigen", Title: "PDF-Dokumente eines Moduls", Description: docDesc,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "dokument_zeigen", d.docs))
}

var rePdfCreate = regexp.MustCompile(`(?i)pdf_create_(attach|export)\s*\(\s*'([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})'`)

func (d *Deps) docs(ctx context.Context, _ *mcp.CallToolRequest, a DocArgs) (*mcp.CallToolResult, DocOut, error) {
	out := DocOut{Instanz: a.Instanz, Modul: a.Modul,
		Hinweis: "Formular: mit Login und Rechten des Benutzers; Spooler (pdf_create_attach/_export, nach COMMIT): ohne Login, Rechte und Richtlinien. " +
			"Die Quelle muss je Datensatz genau eine Zeile liefern, sonst Abbruch (im Spooler nur im Log). Handbuch: pdf_ablauf."}
	pool, _, err := d.Ready(ctx, a.Instanz, "review")
	if err != nil {
		return nil, out, err
	}
	type docInfo struct{ id, name, line string }
	var docs []docInfo
	if err := scanAll(ctx, pool, `
		SELECT d.id::text, d.name, d.name || ' [Datei ' || COALESCE(NULLIF(d.filename, ''), '–') || ', Sprache ' || COALESCE(NULLIF(d.language, ''), '–')
			|| ', ' || (SELECT count(*) FROM app.doc_page p WHERE p.doc_id = d.id) || ' Seite(n), '
			|| (SELECT count(*) FROM app.doc_field f JOIN app.doc_page p ON p.id = f.doc_page_id WHERE p.doc_id = d.id) || ' Feld(er), '
			|| (SELECT count(*) FROM app.doc_state s WHERE s.doc_id = d.id) || ' Zustand/Zustände]'
			|| COALESCE(' · Quelle ' || (SELECT rm.name || '.' || r.name FROM app.query q JOIN app.relation r ON r.id = q.relation_id
				JOIN app.module rm ON rm.id = r.module_id WHERE q.doc_id = d.id), ' · ohne Quelle (nur feste Inhalte)')
			|| COALESCE(' · ' || NULLIF(d.comment, ''), '')
		FROM app.doc d JOIN app.module m ON m.id = d.module_id WHERE m.name = $1 AND ($2 = '' OR d.name = $2) ORDER BY d.name`,
		func(s []string) { docs = append(docs, docInfo{s[0], s[1], s[2]}) }, a.Modul, a.Dokument); err != nil {
		return nil, out, err
	}
	if len(docs) == 0 {
		if err := checkModule(ctx, pool, a.Modul); err != nil {
			return nil, out, err
		}
		if a.Dokument != "" {
			return nil, out, fmt.Errorf("Dokument %q nicht in %s", a.Dokument, a.Modul)
		}
		out.Hinweis = "Modul ohne PDF-Dokumente."
		return nil, out, nil
	}
	ids := make([]string, len(docs))
	for i, dc := range docs {
		ids[i] = dc.id
	}
	// who opens a document: form buttons and actions (open_doc)
	opened := map[string][]string{}
	if err := scanAll(ctx, pool, `
		SELECT o.doc_id_open::text, COALESCE('Formular ' || fm.name || ' · Schaltfläche ' || left(o.field_id::text, 8),
			'Formular ' || am.name || ' · Aktion ' || left(o.form_action_id::text, 8), 'unbekannt')
			|| ' (Datensatz aus Join ' || COALESCE(o.relation_index_open::text, '0') || ')'
		FROM app.open_doc o LEFT JOIN app.field f ON f.id = o.field_id LEFT JOIN app.form fm ON fm.id = f.form_id
		LEFT JOIN app.form_action fa ON fa.id = o.form_action_id LEFT JOIN app.form am ON am.id = fa.form_id
		WHERE o.doc_id_open::text = ANY($1)`,
		func(s []string) { opened[s[0]] = append(opened[s[0]], s[1]) }, ids); err != nil {
		return nil, out, err
	}
	// which backend functions queue it (catalog code, placeholders resolved)
	created := map[string][]string{}
	if err := scanAll(ctx, pool, `
		SELECT n.nspname || '.' || p.proname, p.prosrc FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE p.prosrc ILIKE '%pdf_create_%' AND n.nspname NOT IN ('instance', 'instance_cluster', 'pg_catalog')`,
		func(s []string) {
			for i, l := range strings.Split(s[1], "\n") {
				for _, m := range rePdfCreate.FindAllStringSubmatch(l, -1) {
					created[strings.ToLower(m[2])] = append(created[strings.ToLower(m[2])], fmt.Sprintf("%s Z.%d (pdf_create_%s)", s[0], i+1, strings.ToLower(m[1])))
				}
			}
		}); err != nil {
		return nil, out, err
	}
	for _, dc := range docs {
		line := dc.line
		if n := len(opened[dc.id]) + len(created[dc.id]); n == 0 {
			line += " · von keinem Formular und keiner Backend-Funktion erzeugt"
		}
		out.Dokumente = append(out.Dokumente, line)
		for _, o := range opened[dc.id] {
			out.Geoeffnet = append(out.Geoeffnet, dc.name+": "+o)
		}
		for _, c := range created[dc.id] {
			out.Erzeugt = append(out.Erzeugt, dc.name+": "+c)
		}
	}
	if a.Dokument == "" {
		return nil, out, nil
	}
	id := docs[0].id
	if err := scanAll(ctx, pool, `
		SELECT 'Join ' || j.index || ' ' || rm.name || '.' || r.name || COALESCE(' über ' || at.name, '') || ' ' || j.connector::text
		FROM app.query q JOIN app.query_join j ON j.query_id = q.id JOIN app.relation r ON r.id = j.relation_id
		JOIN app.module rm ON rm.id = r.module_id LEFT JOIN app.attribute at ON at.id = j.attribute_id
		WHERE q.doc_id = $1::uuid ORDER BY j.index`,
		func(s []string) { out.Quelle += s[0] + "; " }, id); err != nil {
		return nil, out, err
	}
	out.Quelle = strings.TrimSuffix(out.Quelle, "; ")
	if err := scanAll(ctx, pool, `
		SELECT 'Seite ' || (p.position + 1) || ' [' || p.size::text || ' ' || p.orientation::text || ', ' || CASE WHEN p.state THEN 'sichtbar' ELSE 'verborgen' END
			|| CASE WHEN p.doc_page_id_header_inherit IS NOT NULL THEN ', Kopf geerbt' ELSE '' END
			|| CASE WHEN p.doc_page_id_footer_inherit IS NOT NULL THEN ', Fuß geerbt' ELSE '' END || ']'
		FROM app.doc_page p WHERE p.doc_id = $1::uuid ORDER BY p.position`,
		func(s []string) { out.Seiten = append(out.Seiten, s[0]) }, id); err != nil {
		return nil, out, err
	}
	if err := scanAll(ctx, pool, `
		WITH RECURSIVE t AS (
			SELECT f.id, f.parent_id, f.content, f.state, f.position, p.position AS page, 0 AS depth, lpad(f.position::text, 4, '0') AS path
			FROM app.doc_field f JOIN app.doc_page p ON p.id = f.doc_page_id WHERE p.doc_id = $1::uuid AND f.parent_id IS NULL
			UNION ALL SELECT c.id, c.parent_id, c.content, c.state, c.position, t.page, t.depth + 1, t.path || '.' || lpad(c.position::text, 4, '0')
			FROM app.doc_field c JOIN t ON c.parent_id = t.id)
		SELECT 'S' || (t.page + 1) || ' ' || repeat('› ', t.depth) || t.content::text || ' [' || left(t.id::text, 8) || CASE WHEN t.state THEN '' ELSE ', verborgen' END || ']'
			|| COALESCE(' ' || (SELECT 'Join ' || fd.attribute_index || ' ' || r.name || '.' || at.name FROM app.doc_field_data fd
				JOIN app.attribute at ON at.id = fd.attribute_id JOIN app.relation r ON r.id = at.relation_id WHERE fd.doc_field_id = t.id), '')
			|| COALESCE(' · Liste aus ' || (SELECT rm.name || '.' || r.name
				|| ' (' || (SELECT count(*) FROM app.query_join j WHERE j.query_id = q.id AND j.index > 0) || ' Join(s), '
				|| (SELECT count(*) FROM app.query_filter f WHERE f.query_id = q.id) || ' Filter'
				|| COALESCE(', Limit ' || NULLIF(q.fixed_limit, 0), '') || ')'
				FROM app.query q JOIN app.relation r ON r.id = q.relation_id
				JOIN app.module rm ON rm.id = r.module_id WHERE q.doc_field_id = t.id), '')
			|| COALESCE(' · Spalten: ' || (SELECT string_agg(COALESCE(r.name || '.' || at.name, CASE WHEN c.content::text = 'fnc_pg' THEN 'Spalte ' || (c.position + 1) ELSE c.content::text END)
				|| COALESCE(' ' || c.aggregator::text, '') || CASE WHEN c.group_by THEN ' gruppiert' ELSE '' END
				|| COALESCE(' → Spaltenfunktion ' || pm.name || '.' || pf.name,
					CASE WHEN c.content::text = 'fnc_pg' THEN ' → Spaltenfunktion OHNE gewählte Funktion (Erzeugung bricht ab: „column is missing a backend function“, data_query.go 122–124)' ELSE '' END), ', ' ORDER BY c.position)
				FROM app.doc_column c LEFT JOIN app.attribute at ON at.id = c.attribute_id LEFT JOIN app.relation r ON r.id = at.relation_id
				LEFT JOIN app.pg_function pf ON pf.id = c.pg_function_id_call LEFT JOIN app.module pm ON pm.id = pf.module_id
				WHERE c.doc_field_id = t.id), '')
		FROM t ORDER BY t.page, t.path`,
		func(s []string) { out.Felder = append(out.Felder, s[0]) }, id); err != nil {
		return nil, out, err
	}
	if err := scanAll(ctx, pool, `
		SELECT '„' || COALESCE(s.description, '') || '“ · ' || (SELECT count(*) FROM app.doc_state_condition c WHERE c.doc_state_id = s.id) || ' Bedingung(en) → '
			|| COALESCE((SELECT string_agg(COALESCE('Feld ' || left(e.doc_field_id::text, 8), 'Seite ' || left(e.doc_page_id::text, 8)) || CASE WHEN e.new_state THEN ' sichtbar' ELSE ' verborgen' END, ', ')
				FROM app.doc_state_effect e WHERE e.doc_state_id = s.id), 'keine Wirkung')
		FROM app.doc_state s WHERE s.doc_id = $1::uuid ORDER BY 1`,
		func(s []string) { out.Zustaende = append(out.Zustaende, s[0]) }, id); err != nil {
		return nil, out, err
	}
	if err := scanAll(ctx, pool, `
		SELECT st.target::text || ' (' || st.context::text || ')' || COALESCE(' aus Join ' || st.attribute_index || ' ' || r.name || '.' || at.name, ' fester Wert')
		FROM app.doc_set st LEFT JOIN app.attribute at ON at.id = st.attribute_id LEFT JOIN app.relation r ON r.id = at.relation_id
		WHERE st.doc_id = $1::uuid ORDER BY 1`,
		func(s []string) { out.Setzt = append(out.Setzt, s[0]) }, id); err != nil {
		return nil, out, err
	}
	return nil, out, nil
}
