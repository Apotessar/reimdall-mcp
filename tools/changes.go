package tools

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Change control (U30): live change control. REI3 marks every Builder save of a module in
// instance.module_meta.date_change (cache_schema.go 371) but keeps no change state per object.
// The watcher polls date_change; for a changed module it fingerprints every object (md5 over the
// object's rows and child rows, only columns of the review inventory) and compares with the last
// state: new, changed, deleted. A save without a content change leaves the fingerprint unchanged.

const (
	watchInterval = 10 * time.Second
	quietPeriod   = 30 * time.Second // a module saved more recently is still being edited
	changeKeep    = 2000             // events kept (memory and state file)
	bulkLimit     = 50               // more changed objects of one module in one poll are summarised
)

// fpKind describes one object kind: owner table (module_id = $1) and child rows belonging to it.
// Where clauses refer to the owner as o; child columns come from the inventory, so the
// fingerprint never reads a column the review role has no grant on.
type fpKind struct {
	kind, table, name string
	parts             []fpPart
}

type fpPart struct{ table, where string }

func queryParts(set string) []fpPart { // set = SQL returning app.query ids
	all := "(" + set + " UNION SELECT q2.id FROM app.query q2 WHERE q2.query_filter_query_id IN (" + set + "))"
	return []fpPart{
		{"app.query", "c.id IN " + all},
		{"app.query_filter", "c.query_id IN " + all},
		{"app.query_filter_side", "c.query_id IN " + all},
		{"app.query_join", "c.query_id IN " + all},
		{"app.query_order", "c.query_id IN " + all},
		{"app.query_choice", "c.query_id IN " + all},
		{"app.query_lookup", "c.query_id IN " + all},
	}
}

var fpKinds = func() []fpKind {
	fields := "(SELECT id FROM app.field WHERE form_id = o.id)"
	cols := "(SELECT id FROM app.column WHERE field_id IN " + fields + ")"
	actions := "(SELECT id FROM app.form_action WHERE form_id = o.id)"
	states := "(SELECT id FROM app.form_state WHERE form_id = o.id)"
	form := []fpPart{
		{"app.field", "c.form_id = o.id"},
		{"app.field_button", "c.field_id IN " + fields},
		{"app.field_data", "c.field_id IN " + fields},
		{"app.field_list", "c.field_id IN " + fields},
		{"app.field_data_relationship", "c.field_id IN " + fields},
		{"app.field_data_relationship_preset", "c.field_id IN " + fields},
		{"app.field_calendar", "c.field_id IN " + fields},
		{"app.field_kanban", "c.field_id IN " + fields},
		{"app.field_chart", "c.field_id IN " + fields},
		{"app.field_map_layer_data", "c.field_id IN " + fields},
		{"app.field_variable", "c.field_id IN " + fields},
		{"app.field_container", "c.field_id IN " + fields},
		{"app.field_header", "c.field_id IN " + fields},
		{"app.field_tabs", "c.field_id IN " + fields},
		{"app.tab", "c.field_id IN " + fields},
		{"app.column", "c.field_id IN " + fields},
		{"app.column_argument", "c.column_id IN " + cols},
		{"app.open_form", "c.field_id IN " + fields + " OR c.form_action_id IN " + actions},
		{"app.open_doc", "c.field_id IN " + fields + " OR c.form_action_id IN " + actions},
		{"app.form_action", "c.form_id = o.id"},
		{"app.form_function", "c.form_id = o.id"},
		{"app.form_state", "c.form_id = o.id"},
		{"app.form_state_condition", "c.form_state_id IN " + states},
		{"app.form_state_condition_side", "c.form_state_id IN " + states},
		{"app.form_state_effect", "c.form_state_id IN " + states},
		{"app.caption", "c.form_id = o.id OR c.field_id IN " + fields + " OR c.column_id IN " + cols +
			" OR c.form_action_id IN " + actions + " OR c.tab_id IN (SELECT id FROM app.tab WHERE field_id IN " + fields + ")"},
	}
	form = append(form, queryParts("SELECT id FROM app.query WHERE form_id = o.id OR field_id IN "+fields+" OR column_id IN "+cols)...)

	attrs := "(SELECT id FROM app.attribute WHERE relation_id = o.id)"
	rel := []fpPart{
		{"app.attribute", "c.relation_id = o.id"},
		{"app.pg_index", "c.relation_id = o.id"},
		{"app.pg_index_attribute", "c.pg_index_id IN (SELECT id FROM app.pg_index WHERE relation_id = o.id)"},
		{"app.pg_trigger", "c.relation_id = o.id"},
		{"app.relation_policy", "c.relation_id = o.id"},
		{"app.preset", "c.relation_id = o.id"},
		{"app.preset_value", "c.preset_id IN (SELECT id FROM app.preset WHERE relation_id = o.id)"}, // hashed only, values never shown
		{"app.relation_record_title", "c.relation_id = o.id"},
		{"app.caption", "c.attribute_id IN " + attrs},
	}
	coll := append([]fpPart{{"app.column", "c.collection_id = o.id"}, {"app.collection_consumer", "c.collection_id = o.id"}},
		queryParts("SELECT id FROM app.query WHERE collection_id = o.id")...)
	api := append([]fpPart{{"app.column", "c.api_id = o.id"}}, queryParts("SELECT id FROM app.query WHERE api_id = o.id")...)
	bar := append([]fpPart{{"app.column", "c.search_bar_id = o.id"}, {"app.caption", "c.search_bar_id = o.id"}},
		queryParts("SELECT id FROM app.query WHERE search_bar_id = o.id")...)
	pages := "(SELECT id FROM app.doc_page WHERE doc_id = o.id)"
	docFields := "(WITH RECURSIVE t(id) AS (SELECT id FROM app.doc_field WHERE doc_page_id IN " + pages +
		" UNION SELECT f.id FROM app.doc_field f JOIN t ON f.parent_id = t.id) SELECT id FROM t)"
	docStates := "(SELECT id FROM app.doc_state WHERE doc_id = o.id)"
	doc := append([]fpPart{
		{"app.doc_page", "c.doc_id = o.id"},
		{"app.doc_field", "c.id IN " + docFields},
		{"app.doc_field_data", "c.doc_field_id IN " + docFields},
		{"app.doc_column", "c.doc_field_id IN " + docFields},
		{"app.doc_set", "c.doc_id = o.id"},
		{"app.doc_state", "c.doc_id = o.id"},
		{"app.doc_state_condition", "c.doc_state_id IN " + docStates},
		{"app.doc_state_effect", "c.doc_state_id IN " + docStates},
		{"app.doc_state_condition_side", "c.doc_state_id IN " + docStates},
		{"app.doc_font", "c.doc_id = o.id"},
		{"app.doc_border", "c.doc_field_id IN " + docFields},
		{"app.doc_field_flow", "c.doc_field_id IN " + docFields},
		{"app.doc_field_grid", "c.doc_field_id IN " + docFields},
		{"app.doc_field_list", "c.doc_field_id IN " + docFields},
		{"app.doc_column_argument", "c.doc_column_id IN (SELECT id FROM app.doc_column WHERE doc_field_id IN " + docFields + ")"},
	}, queryParts("SELECT id FROM app.query WHERE doc_id = o.id OR doc_field_id IN "+docFields)...)
	menus := "(SELECT id FROM app.menu WHERE menu_tab_id = o.id)"
	return []fpKind{
		{"Relation", "app.relation", "o.name", rel},
		{"Backend-Funktion", "app.pg_function", "o.name", []fpPart{
			{"app.pg_function_schedule", "c.pg_function_id = o.id"}, {"app.caption", "c.pg_function_id = o.id"}}},
		{"Frontend-Funktion", "app.js_function", "o.name || COALESCE(' [Formular ' || (SELECT f.name FROM app.form f WHERE f.id = o.form_id) || ']', '')",
			[]fpPart{{"app.caption", "c.js_function_id = o.id"}}},
		{"Formular", "app.form", "o.name", form},
		{"Rolle", "app.role", "o.name", []fpPart{
			{"app.role_access", "c.role_id = o.id"}, {"app.role_child", "c.role_id = o.id"}, {"app.caption", "c.role_id = o.id"}}},
		{"Sammlung", "app.collection", "o.name", coll},
		{"Variable", "app.variable", "o.name", nil},
		{"API", "app.api", "o.name || ' v' || o.version", api},
		{"Suchleiste", "app.search_bar", "o.name", bar},
		{"PDF-Dokument", "app.doc", "o.name", doc},
		{"Menü", "app.menu_tab", "'Menüreiter ' || COALESCE(o.position::text, '')", []fpPart{
			{"app.menu", "c.menu_tab_id = o.id"}, {"app.caption", "c.menu_tab_id = o.id OR c.menu_id IN " + menus}}},
		{"Hilfeartikel", "app.article", "o.name", []fpPart{
			{"app.article_form", "c.article_id = o.id"}, {"app.article_help", "c.article_id = o.id"}, {"app.caption", "c.article_id = o.id"}}},
		{"Ereignis", "app.client_event", "o.event::text || ' → ' || o.action::text", []fpPart{{"app.caption", "c.client_event_id = o.id"}}},
		{"Modulrahmen", "app.module", "'Einstellungen'", []fpPart{
			{"app.module_depends", "c.module_id = o.id"}, {"app.module_start_form", "c.module_id = o.id"},
			{"app.module_language", "c.module_id = o.id"}, {"app.caption", "c.module_id = o.id"}}},
		{"Icon", "app.icon", "o.name", nil},
		{"Tag", "app.tag", "o.name", []fpPart{{"app.tag_assign", "c.tag_id = o.id"}}},
		{"Widget", "app.widget", "o.name", []fpPart{{"app.collection_consumer", "c.widget_id = o.id"}, {"app.caption", "c.widget_id = o.id"}}},
		{"Anmeldeformular", "app.login_form", "o.name", []fpPart{{"app.caption", "c.login_form_id = o.id"}}},
	}
}()

func fpKindNames() string {
	names := make([]string, len(fpKinds))
	for i, k := range fpKinds {
		names[i] = k.kind
	}
	return strings.Join(names, ", ")
}

// fpSQL builds the fingerprint query of one kind from the granted columns; parts on tables
// without grants are skipped (reported once in the tool hint). Result columns: id, name, owner
// row as JSON (to name changed settings), then one md5 per part (to name changed sub-parts).
func fpSQL(k fpKind, inv map[string][]string) (string, []string) {
	cols := func(table, alias string) string {
		q := make([]string, len(inv[table]))
		for i, c := range inv[table] {
			q[i] = alias + `."` + c + `"`
		}
		return strings.Join(q, ", ")
	}
	var missing []string
	if len(inv[k.table]) == 0 {
		return "", []string{k.table}
	}
	terms := []string{"(SELECT to_jsonb(x) FROM (SELECT " + cols(k.table, "o") + ") x)::text"}
	for _, p := range k.parts {
		if len(inv[p.table]) == 0 {
			missing = append(missing, p.table)
			continue
		}
		terms = append(terms, fmt.Sprintf("md5(COALESCE((SELECT string_agg(s.r, '|' ORDER BY s.r) FROM (SELECT ROW(%s)::text AS r FROM %s c WHERE %s) s), ''))",
			cols(p.table, "c"), p.table, p.where))
	}
	owner := "o.module_id"
	if k.table == "app.module" { // the module frame itself
		owner = "o.id"
	}
	return fmt.Sprintf("SELECT o.id::text, %s, %s FROM %s o WHERE %s = $1::uuid",
		k.name, strings.Join(terms, ", "), k.table, owner), missing
}

// partLabel names a sub-part for the change line.
var partLabel = map[string]string{
	"app.field": "Felder", "app.field_button": "Felder", "app.field_data": "Felder", "app.field_list": "Felder", "app.field_calendar": "Kalender", "app.field_kanban": "Kanban", "app.field_chart": "Diagramm", "app.field_map_layer_data": "Karte", "app.field_variable": "Felder",
	"app.tab": "Reiter", "app.column": "Spalten", "app.open_form": "Öffnen-Verknüpfungen", "app.open_doc": "Öffnen-Verknüpfungen",
	"app.form_action": "Aktionen", "app.form_function": "Formularfunktionen (Auslöser)", "app.form_state": "Zustandsregeln",
	"app.form_state_condition": "Zustandsregeln", "app.form_state_condition_side": "Zustandsregeln", "app.form_state_effect": "Zustandsregeln",
	"app.caption": "Beschriftungen", "app.query": "Abfrage", "app.query_filter": "Abfrage", "app.query_filter_side": "Abfrage",
	"app.query_join": "Abfrage", "app.query_order": "Abfrage", "app.query_choice": "Filtersätze", "app.query_lookup": "Abgleich (Lookup)",
	"app.column_argument": "Spalten", "app.attribute": "Attribute", "app.pg_index": "Indexe",
	"app.pg_index_attribute": "Indexe", "app.pg_trigger": "Trigger", "app.relation_policy": "Richtlinien", "app.preset": "Vorgabedatensätze", "app.preset_value": "Vorgabewerte", "app.relation_record_title": "Datensatztitel",
	"app.field_data_relationship": "Felder", "app.field_data_relationship_preset": "Felder",
	"app.pg_function_schedule": "Zeitpläne", "app.role_access": "Rechte", "app.role_child": "Unterrollen",
	"app.collection_consumer": "Verwendungen", "app.menu": "Menüeinträge", "app.article_form": "Zuordnungen", "app.article_help": "Zuordnungen",
	"app.doc_page": "Seiten", "app.doc_field": "Felder", "app.doc_field_data": "Felder", "app.doc_column": "Spalten", "app.doc_set": "Einstellungen",
	"app.doc_state": "Zustände", "app.doc_state_condition_side": "Zustände", "app.doc_font": "Schriften", "app.doc_border": "Rahmen",
	"app.doc_field_flow": "Felder", "app.doc_field_grid": "Felder", "app.doc_field_list": "Felder", "app.doc_column_argument": "Spalten",
	"app.field_container": "Felder", "app.field_header": "Felder", "app.field_tabs": "Felder", "app.module_depends": "Abhängigkeiten",
	"app.module_start_form": "Startformulare", "app.module_language": "Sprachen", "app.tag_assign": "Zuordnungen", "app.doc_state_condition": "Zustände", "app.doc_state_effect": "Zustände",
}

const fpShort = 40 // owner values up to this length are kept to show old → new

type fpEntry struct {
	kind, name, hash string
	cols             map[string]string // owner column -> value (short) or md5
	parts            map[string]string // part label -> md5
}

// newEntry builds an entry from the query row: owner JSON and one md5 per granted part.
func newEntry(kind, name, owner string, partHashes []string, labels []string) fpEntry {
	e := fpEntry{kind: kind, name: name, cols: map[string]string{}, parts: map[string]string{}}
	var m map[string]json.RawMessage
	_ = json.Unmarshal([]byte(owner), &m)
	for c, v := range m {
		if len(v) <= fpShort {
			e.cols[c] = string(v)
		} else {
			e.cols[c] = fmt.Sprintf("md5:%x", md5.Sum(v))
		}
	}
	for i, h := range partHashes {
		e.parts[labels[i]] += h // several tables can share one label
	}
	all := owner + "#" + strings.Join(partHashes, "#")
	e.hash = fmt.Sprintf("%x", md5.Sum([]byte(all)))
	return e
}

// colLabel names owner columns that are not self-explanatory.
var colLabel = map[string]string{
	"code_function": "Code", "code_args": "Argumente", "code_returns": "Rückgabe", "is_frontend_exec": "Frontend-Aufruf-Freigabe",
	"is_trigger": "Trigger-Funktion", "volatility": "Volatilität", "name": "Name", "encryption": "Verschlüsselung",
	"retention_count": "Aufbewahrung", "retention_days": "Aufbewahrung", "no_data_actions": "keine Datenaktionen", "preset_id_open": "Vorgabe",
	"is_list": "Listenformular", "content": "Inhalt", "code": "Code", "comment": "Kommentar",
	"release_build": "neue Version", "release_build_app": "REI3-Build der Version",
}

// detail names what changed between two states of one object.
func detail(o, e fpEntry) string {
	var d []string
	for _, c := range slices.Sorted(maps.Keys(e.cols)) {
		ov, nv := o.cols[c], e.cols[c]
		if ov == nv || c == "name" || c == "release_date" { // the date comes with every new version
			continue
		}
		l := colLabel[c]
		if l == "" {
			l = c
		}
		if strings.HasPrefix(ov, "md5:") || strings.HasPrefix(nv, "md5:") || ov == "" {
			d = append(d, l)
		} else {
			d = append(d, l+" "+ov+" → "+nv)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(e.parts)) {
		if o.parts[p] != e.parts[p] {
			d = append(d, p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(o.parts)) {
		if _, ok := e.parts[p]; !ok {
			d = append(d, p)
		}
	}
	return strings.Join(slices.Compact(d), ", ")
}

// ChangeEvent is one detected change of an object.
type ChangeEvent struct {
	Seq      int
	At       time.Time
	Module   string
	Kind     string
	ID       string
	Name     string
	Was      string // neu, geändert, gelöscht
	PrevName string
	Detail   string // what changed (columns, sub-parts)
	Offline  bool   `json:",omitempty"` // found at start: happened while REImdall was not running
}

type watcher struct {
	mu       sync.Mutex
	started  time.Time
	stamp    map[string]int64              // module id -> date_change
	names    map[string]string             // module id -> name
	snap     map[string]map[string]fpEntry // module id -> object id -> fingerprint
	events   []ChangeEvent
	seq      int
	missing  []string
	lastErr  string
	logged   string
	baseline bool
	// persistent state and version baselines
	builds   map[string]int         // module id -> release_build
	versions map[string]versionBase // module id -> state when the current version was created
	path     string                 // state file ("" = not persisted)
	loaded   bool
	format   string            // signature of the fingerprint SQL; other value = incomparable fingerprints
	note     string            // shown in the tool, e.g. after a format change
	reviews  map[string]review // object id -> acceptance bound to its fingerprint
}

func newWatcher() *watcher {
	return &watcher{stamp: map[string]int64{}, names: map[string]string{}, snap: map[string]map[string]fpEntry{},
		builds: map[string]int{}, versions: map[string]versionBase{}, reviews: map[string]review{}}
}

// Watch polls the instance until ctx ends. Errors (instance unreachable, blocked) are kept for the tool.
func (d *Deps) Watch(ctx context.Context) {
	t := time.NewTicker(watchInterval)
	defer t.Stop()
	for {
		d.pollChanges(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (d *Deps) pollChanges(ctx context.Context) {
	w := d.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	err := d.pollLocked(ctx, w)
	w.lastErr = ""
	if err != nil {
		w.lastErr = err.Error()
	}
	logWatch(&w.logged, w.lastErr)
}

func (d *Deps) pollLocked(ctx context.Context, w *watcher) error {
	inst := d.Instance()
	pool, gate, err := d.gatedPool(ctx, inst, "review")
	if err != nil {
		return err
	}
	pkg := d.Packages[gate.FeatureRelease]
	if pkg == nil {
		return fmt.Errorf("kein Versionspaket für %s", gate.FeatureRelease)
	}
	inv := pkg.Inventory["review"]
	type mod struct {
		id, name string
		at       int64
		build    int
	}
	var mods []mod
	if err := scanAll(ctx, pool, `SELECT m.id::text, m.name, COALESCE(mm.date_change, 0)::text, m.release_build::text
		FROM app.module m LEFT JOIN instance.module_meta mm ON mm.module_id = m.id`, func(s []string) {
		var at int64
		var b int
		fmt.Sscan(s[2], &at)
		fmt.Sscan(s[3], &b)
		mods = append(mods, mod{s[0], s[1], at, b})
	}); err != nil {
		return err
	}
	if !w.loaded {
		w.loaded = true
		if d.Cfg != nil && d.Cfg.Paths.Data != "" {
			w.path = filepath.Join(d.Cfg.Paths.Data, "aenderungen-"+inst+".json")
		}
		w.load(fpFormat(inv))
	}
	offline := !w.baseline && len(w.snap) > 0 // first poll after a restart with a stored state
	if offline {
		w.baseline = true
	}
	now := time.Now()
	dirty := !w.started.IsZero() && offline
	seen := map[string]bool{}
	changed := false
	for _, m := range mods {
		seen[m.id] = true
		w.names[m.id] = m.name
		if prev, ok := w.stamp[m.id]; ok && prev == m.at {
			continue
		}
		cur, missing, err := fingerprints(ctx, pool, m.id, inv)
		if err != nil {
			return fmt.Errorf("Fingerabdrücke %s: %w", m.name, err)
		}
		w.missing = missing
		if old, ok := w.snap[m.id]; ok {
			changed = w.diff(now, m.name, old, cur, offline) || changed
		} else if w.baseline { // module created after the start
			changed = w.diff(now, m.name, map[string]fpEntry{}, cur, offline) || changed
		}
		w.snap[m.id], w.stamp[m.id] = cur, m.at
		dirty = true
	}
	for _, m := range mods { // a new version: the current state becomes the baseline of that version
		if b, ok := w.builds[m.id]; ok && b != m.build && w.snap[m.id] != nil {
			w.versions[m.id] = versionBase{Build: m.build, At: now, Snap: w.snap[m.id]}
			dirty = true
		}
		if w.builds[m.id] != m.build {
			w.builds[m.id], dirty = m.build, true
		}
	}
	for id := range w.snap {
		if !seen[id] { // module deleted
			changed = w.diff(now, w.names[id], w.snap[id], map[string]fpEntry{}, offline) || changed
			delete(w.snap, id)
			delete(w.stamp, id)
			delete(w.builds, id)
			delete(w.versions, id)
			dirty = true
		}
	}
	if !w.baseline {
		w.baseline = true
	}
	if w.started.IsZero() {
		w.started, dirty = now, true
	}
	if dirty || changed {
		w.save()
	}
	if changed {
		d.modelChanged(inst) // the next tool call sees the new model
	}
	return nil
}

func fingerprints(ctx context.Context, pool *pgxpool.Pool, moduleID string, inv map[string][]string) (map[string]fpEntry, []string, error) {
	out := map[string]fpEntry{}
	var missing []string
	for _, k := range fpKinds {
		sql, miss := fpSQL(k, inv)
		missing = append(missing, miss...)
		if sql == "" {
			continue
		}
		var labels []string
		for _, p := range k.parts {
			if len(inv[p.table]) > 0 {
				labels = append(labels, partLabel[p.table])
			}
		}
		if err := scanAll(ctx, pool, sql, func(s []string) { out[s[0]] = newEntry(k.kind, s[1], s[2], s[3:], labels) }, moduleID); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", k.kind, err)
		}
	}
	slices.Sort(missing)
	return out, slices.Compact(missing), nil
}

func (w *watcher) diff(at time.Time, module string, old, cur map[string]fpEntry, offline bool) bool {
	n := w.seq
	for _, e := range summarise(module, old, cur, diffSnaps(module, old, cur)) {
		w.seq++
		e.Seq, e.At, e.Offline = w.seq, at, offline
		w.events = append(w.events, e)
	}
	if len(w.events) > changeKeep {
		w.events = slices.Clone(w.events[len(w.events)-changeKeep:])
	}
	return w.seq > n
}

// summarise turns an import or a very large save into one entry per module, so the history
// stays readable (the single objects remain available via bezug=version / abnahme_zeigen).
func summarise(module string, old, cur map[string]fpEntry, evs []ChangeEvent) []ChangeEvent {
	if len(evs) == 0 || (len(evs) <= bulkLimit && len(old) > 0 && len(cur) > 0) {
		return evs
	}
	count := map[string]int{}
	for _, e := range evs {
		count[e.Kind+" "+e.Was]++
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(count)) {
		parts = append(parts, fmt.Sprintf("%d %s", count[k], k))
	}
	e := ChangeEvent{Module: module, Kind: "Modul", Name: module, Was: "geändert",
		Detail: "Sammelmeldung: " + strings.Join(parts, ", ") + "; Einzelheiten: aenderungen bezug=version modul=" + module}
	switch {
	case len(old) == 0:
		e.Was, e.Detail = "neu", fmt.Sprintf("Import/Neuanlage mit %d Objekten", len(cur))
	case len(cur) == 0:
		e.Was, e.Detail = "gelöscht", fmt.Sprintf("%d Objekte", len(old))
	}
	return []ChangeEvent{e}
}

// diffSnaps lists new, changed and deleted objects between two fingerprint states.
func diffSnaps(module string, old, cur map[string]fpEntry) []ChangeEvent {
	var evs []ChangeEvent
	add := func(id string, e fpEntry, was, prev, det string) {
		evs = append(evs, ChangeEvent{Module: module, Kind: e.kind, ID: id, Name: e.name, Was: was, PrevName: prev, Detail: det})
	}
	for _, id := range slices.Sorted(maps.Keys(cur)) {
		e, o := cur[id], old[id]
		switch {
		case o.hash == "":
			add(id, e, "neu", "", "")
		case o.hash != e.hash:
			prev := ""
			if o.name != e.name {
				prev = o.name
			}
			add(id, e, "geändert", prev, detail(o, e))
		}
	}
	for _, id := range slices.Sorted(maps.Keys(old)) {
		if _, ok := cur[id]; !ok {
			add(id, old[id], "gelöscht", "", "")
		}
	}
	return evs
}

// --- tool ---

type ChangesArgs struct {
	Target
	Seit   int    `json:"seit,omitempty" jsonschema:"Merkpunkt aus dem letzten Aufruf (stand): nur Änderungen danach; 0 = alle seit Beobachtungsbeginn"`
	Modul  string `json:"modul,omitempty" jsonschema:"Nur dieses Modul"`
	Bezug  string `json:"bezug,omitempty" jsonschema:"merkpunkt (Standard): Änderungen seit seit; version: alles, was sich seit der aktuellen Version jedes Moduls geändert hat"`
	Format string `json:"format,omitempty" jsonschema:"text (Standard) oder json (für Programme, vollständig als structuredContent)"`
}

type ChangesOut struct {
	Instanz        string   `json:"instanz"`
	Stand          int      `json:"stand"` // pass as seit next time
	BeobachtetSeit string   `json:"beobachtetSeit"`
	Bezug          []string `json:"bezug,omitempty"` // bezug=version: reference per module
	Ruhe           string   `json:"ruhe,omitempty"`  // module(s) saved within the quiet period
	Aenderungen    []string `json:"aenderungen"`
	Befunde        []string `json:"befunde,omitempty"`
	Weiter         []string `json:"weiter,omitempty"`
	Hinweis        string   `json:"hinweis"`
}

// changesDesc names the observed kinds from fpKinds, so a kind added for a new REI3 release shows up here too.
var changesDesc = `Änderungen an der Instanz seit einem Merkpunkt: welche Objekte im Builder neu angelegt, inhaltlich geändert oder gelöscht wurden (` +
	fpKindNames() + `), dazu gezielte Prüfungen nur des Geänderten. ` +
	`Für die laufende Kontrolle der aktuellen Arbeit: stand merken und beim nächsten Aufruf als seit übergeben. bezug=version: alles seit der aktuellen Version jedes Moduls.`

func (d *Deps) AddChanges(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "aenderungen", Title: "Änderungen seit Merkpunkt", Description: changesDesc,
		InputSchema: inputSchema[ChangesArgs](map[string][]string{"bezug": {"merkpunkt", "version"}, "format": {"text", "json"}}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, Audited(d, "aenderungen", d.changes))
	d.addChangeResources(s)
}

func (d *Deps) changes(ctx context.Context, _ *mcp.CallToolRequest, a ChangesArgs) (*mcp.CallToolResult, ChangesOut, error) {
	if _, _, err := d.Ready(ctx, a.Instanz, "review"); err != nil {
		return nil, ChangesOut{Instanz: a.Instanz}, err
	}
	out, err := d.changeReport(ctx, a)
	if err == nil && a.Format == "json" { // for programs (reimdall -wache): data as structuredContent, short text
		return &mcp.CallToolResult{StructuredContent: out}, ChangesOut{Instanz: out.Instanz, Stand: out.Stand,
			Hinweis: fmt.Sprintf("%d Änderungen, %d Befunde als structuredContent", len(out.Aenderungen), len(out.Befunde))}, nil
	}
	return nil, out, err
}

// changeReport is the change list with checks; shared by the tool and the resource.
func (d *Deps) changeReport(ctx context.Context, a ChangesArgs) (ChangesOut, error) {
	switch a.Bezug {
	case "", "merkpunkt":
	case "version":
		return d.versionReport(ctx, a)
	default:
		return ChangesOut{Instanz: a.Instanz}, fmt.Errorf("unbekannter bezug %q (merkpunkt, version)", a.Bezug)
	}
	out := ChangesOut{Instanz: a.Instanz, Aenderungen: []string{}}
	d.pollChanges(ctx) // pick up a save from the last seconds without waiting for the ticker
	w := d.watch
	w.mu.Lock()
	var evs []ChangeEvent
	for _, e := range w.events {
		if e.Seq > a.Seit && (a.Modul == "" || strings.EqualFold(e.Module, a.Modul)) {
			evs = append(evs, e)
		}
	}
	out.Stand, out.BeobachtetSeit = w.seq, w.started.Format(time.DateTime)
	lastErr, missing, note := w.lastErr, w.missing, w.note
	var busy []string
	for id, at := range w.stamp { // date_change is the save time (unix seconds)
		if ago := time.Since(time.Unix(at, 0)); at > 0 && ago < quietPeriod && (a.Modul == "" || strings.EqualFold(w.names[id], a.Modul)) {
			busy = append(busy, fmt.Sprintf("%s (vor %d s)", w.names[id], int(ago.Seconds())))
		}
	}
	oldest := 0
	if len(w.events) > 0 {
		oldest = w.events[0].Seq
	}
	w.mu.Unlock()
	if lastErr != "" {
		return out, fmt.Errorf("Beobachtung gestört: %s", lastErr)
	}
	// newest state per object for the checks
	last := map[string]ChangeEvent{}
	for _, e := range evs {
		last[e.ID] = e
	}
	out.Aenderungen = eventLines(evs, a.Format != "json")
	if len(evs) > 0 {
		out.Befunde, out.Weiter = d.checkChanges(ctx, a.Instanz, slices.Collect(maps.Values(last)))
	}
	out.Hinweis = "Vergleich von Fingerabdrücken je Objekt (Inhalt aus dem REI3-Modell), Beobachtung alle " + watchInterval.String() +
		"; Speichern ohne inhaltliche Änderung erzeugt keinen Eintrag. Merkpunkte bleiben über Neustarts gültig. Für alles seit der Modulversion: bezug=version."
	if a.Seit > 0 && oldest > a.Seit+1 {
		out.Hinweis += fmt.Sprintf(" Ältere Einträge als #%d sind nicht mehr gespeichert.", oldest)
	}
	if note != "" {
		out.Hinweis += " " + note
	}
	if len(busy) > 0 {
		slices.Sort(busy)
		out.Ruhe = "gerade gespeichert: " + strings.Join(busy, ", ") + " – Befunde können Zwischenstände sein"
	}
	if len(missing) > 0 {
		out.Hinweis += " Ohne Leserecht nicht im Fingerabdruck: " + strings.Join(missing, ", ") + "."
	}
	return out, nil
}

// eventLines renders events; with group, ten or more like ones in a row (same module, kind, change and
// second, e.g. the icons of an import) become one line.
func eventLines(evs []ChangeEvent, group bool) []string {
	out := []string{}
	for i := 0; i < len(evs); {
		j := i + 1
		for a := evs[i]; group && j < len(evs) && evs[j].Module == a.Module && evs[j].Kind == a.Kind && evs[j].Was == a.Was && evs[j].Detail == a.Detail &&
			evs[j].PrevName == "" && a.PrevName == "" && evs[j].At.Unix() == a.At.Unix(); j++ {
		}
		if j-i < 10 {
			out = append(out, eventLine(evs[i], true))
			i++
			continue
		}
		s := evs[i]
		s.Name = fmt.Sprintf("%d × (#%d–#%d): %s, %s, %s …", j-i, s.Seq, evs[j-1].Seq, s.Name, evs[i+1].Name, evs[i+2].Name)
		out = append(out, eventLine(s, true))
		i = j
	}
	return out
}

// Resource: the same list for clients and watchers without an LLM. REImdall runs stateless
// (no session, no server push), so readers poll: reimdall://aenderungen for everything since
// the start, reimdall://aenderungen/seit/{n} for entries after checkpoint n.
const changesURI = "reimdall://aenderungen"

func (d *Deps) addChangeResources(s *mcp.Server) {
	read := func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		uri := req.Params.URI
		a := ChangesArgs{Target: Target{Instanz: d.Instance()}}
		if rest, ok := strings.CutPrefix(uri, changesURI+"/seit/"); ok {
			if _, err := fmt.Sscan(rest, &a.Seit); err != nil || a.Seit < 0 {
				return nil, mcp.ResourceNotFoundError(uri)
			}
		} else if uri != changesURI {
			return nil, mcp.ResourceNotFoundError(uri)
		}
		start := time.Now()
		caller, _ := callerFrom(ctx)
		entry := map[string]any{"zeit": start.Format(time.RFC3339), "aufrufer": caller.Name, "ressource": uri}
		var text string
		_, _, err := d.Ready(ctx, a.Instanz, "review")
		if err == nil {
			var out ChangesOut
			out, err = d.changeReport(ctx, a)
			text = render(out)
		}
		entry["dauerMs"] = time.Since(start).Milliseconds()
		if err != nil {
			entry["fehler"] = err.Error()
			writeAudit(d.Cfg.Paths.Log, entry)
			return nil, err
		}
		text = limitText(text, []string{"seit"}, entry)
		writeAudit(d.Cfg.Paths.Log, entry)
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "text/plain", Text: text}}}, nil
	}
	s.AddResource(&mcp.Resource{URI: changesURI, Name: "aenderungen", Title: "Änderungen seit Beobachtungsbeginn",
		Description: "Liste der Builder-Änderungen mit Prüfungen (wie Werkzeug aenderungen); zum regelmäßigen Abholen.", MIMEType: "text/plain"}, read)
	s.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: changesURI + "/seit/{seit}", Name: "aenderungen_seit", Title: "Änderungen seit Merkpunkt",
		Description: "Nur Einträge nach dem Merkpunkt seit (Feld stand der letzten Abfrage).", MIMEType: "text/plain"}, read)
}

// checkChanges runs the checks that fit each changed object against the current model.
func (d *Deps) checkChanges(ctx context.Context, inst string, evs []ChangeEvent) (befunde, weiter []string) {
	slices.SortFunc(evs, func(x, y ChangeEvent) int { return x.Seq - y.Seq })
	g, err := d.graph(ctx, inst)
	if err != nil {
		return []string{"Prüfung nicht möglich: " + err.Error()}, nil
	}
	var fs []finding
	addR := func(rank int, e ChangeEvent, f string) {
		fs = append(fs, finding{rank, e.Seq, fmt.Sprintf("#%d %s %s: %s", e.Seq, e.Kind, e.Name, f)})
	}
	add := func(e ChangeEvent, f string) { addR(sevError, e, f) }
	deletedIn := map[string]bool{}
	for _, e := range evs {
		if e.Was == "gelöscht" {
			deletedIn[e.Module] = true
			continue
		}
		switch e.Kind {
		case "Frontend-Funktion":
			for _, j := range g.J {
				if j.ID != e.ID {
					continue
				}
				n, before := 0, len(fs)
				for _, c := range j.Calls {
					if c.To[0] != 'f' {
						continue
					}
					n++
					if strings.Contains(c.Op, "PASST NICHT") {
						add(e, fmt.Sprintf("Z.%d call_backend %s: %s", c.Line, c.To[2:], c.Op))
					}
					if f := g.F[c.To]; f != nil && !f.Frontend {
						add(e, fmt.Sprintf("Z.%d call_backend %s: Ziel ohne Frontend-Aufruf-Freigabe", c.Line, c.To[2:]))
					}
				}
				for _, x := range j.Dangling {
					add(e, "Verweis ohne Ziel "+x)
				}
				if n > 0 && len(fs) == before {
					addR(sevOK, e, fmt.Sprintf("%d call_backend-Aufruf(e) passen zu Signatur und Freigabe", n))
				}
			}
			weiter = append(weiter, "frontend_funktion_zeigen modul="+e.Module+" funktion="+strings.SplitN(e.Name, " ", 2)[0])
		case "Backend-Funktion":
			k := "f:" + e.Module + "." + e.Name
			f := g.F[k]
			if f == nil {
				continue
			}
			for _, c := range g.callers[k] {
				if c.To[0] != 'j' {
					continue
				}
				if strings.Contains(c.Op, "PASST NICHT") {
					add(e, fmt.Sprintf("Aufrufer %s Z.%d: %s", g.J[c.To].label(), c.Line, c.Op))
				}
				if !f.Frontend {
					add(e, fmt.Sprintf("wird von %s per call_backend aufgerufen, hat aber keine Frontend-Aufruf-Freigabe", g.J[c.To].label()))
				}
			}
			if f.body == "" {
				add(e, "steht im Modell, fehlt aber in PostgreSQL")
			}
			weiter = append(weiter, "funktion_zeigen modul="+e.Module+" funktion="+e.Name)
		case "Formular":
			_, fo, err := d.form(ctx, nil, FormArgs{Target: Target{Instanz: inst}, Modul: e.Module, Formular: e.Name})
			if err == nil {
				for _, x := range fo.Auffaellig {
					addR(sevWarn, e, x)
				}
			}
			weiter = append(weiter, "formular_zeigen modul="+e.Module+" formular="+e.Name)
		case "Relation":
			weiter = append(weiter, "relation_zeigen relation="+e.Module+"."+e.Name+", modell_abgleich modul="+e.Module)
		case "Rolle":
			weiter = append(weiter, "rollenmatrix modul="+e.Module)
		case "Sammlung", "Variable", "API":
			weiter = append(weiter, "modul_karte modul="+e.Module+" teil="+map[string]string{"Sammlung": "sammlungen", "Variable": "variablen", "API": "apis"}[e.Kind]+" suche="+e.Name)
		}
	}
	for mod := range deletedIn { // references that now point nowhere
		for _, k := range slices.Sorted(maps.Keys(g.J)) {
			if j := g.J[k]; j.Mod == mod && len(j.Dangling) > 0 {
				fs = append(fs, finding{sevError, 1 << 30, fmt.Sprintf("nach Löschung: Frontend-Funktion %s hat %d Verweis(e) ohne Ziel: %s", j.label(), len(j.Dangling), strings.Join(j.Dangling, "; "))})
			}
		}
		weiter = append(weiter, "modell_abgleich modul="+mod)
	}
	slices.Sort(weiter)
	return sortFindings(fs), slices.Compact(weiter)
}

// Findings are sorted by severity, then by change: errors first, so a reader (agent or
// watcher) sees what breaks at runtime before hints and confirmations.
const (
	sevError = iota // fails at runtime (PASST NICHT, missing release, dangling reference)
	sevWarn         // likely wrong, depends on data or intent (form findings)
	sevOK           // checked, nothing found
)

var sevLabel = [...]string{"FEHLER", "WARNUNG", "ok"}

type finding struct {
	rank, seq int
	text      string
}

func sortFindings(fs []finding) []string {
	slices.SortStableFunc(fs, func(a, b finding) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return a.seq - b.seq
	})
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = sevLabel[f.rank] + " " + f.text
	}
	return out
}

// logWatch reports a watcher problem once per distinct message (server log, not tool output).
func logWatch(prev *string, msg string) {
	if msg != "" && msg != *prev {
		log.Printf("Änderungsbeobachtung: %s", msg)
	}
	*prev = msg
}
