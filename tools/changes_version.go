package tools

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Changes since the current version of a module.
// 1. Stored state at version creation (watcher) against the current state – exact per object.
// 2. Without such a state (version older than the watcher), the transfer file that REI3 wrote
// for the version (<transfer>/<module-id>.json) against the model: elements new/deleted, names,
// function code/arguments/release and sub-elements; settings are not compared.

// topTables are the elements a change is reported for (sub-elements count as parts of them).
var topTables = map[string]string{ // app table -> transfer file key
	"relation": "relations", "pg_trigger": "pgTriggers", "pg_function": "pgFunctions", "js_function": "jsFunctions",
	"form": "forms", "role": "roles", "collection": "collections", "variable": "variables", "api": "apis",
	"search_bar": "searchBars", "doc": "docs", "menu_tab": "menuTabs", "article": "articles",
	"client_event": "clientEvents", "icon": "icons", "tag": "tags", "widget": "widgets", "login_form": "loginForms",
}

// topKind names a top element like the watcher does, so the checks apply.
func topKind(table string) string {
	for _, k := range fpKinds {
		if k.table == "app."+table {
			return k.kind
		}
	}
	return kind(table)
}

var jsonKindDE = map[string]string{
	"attributes": "Attribut", "indexes": "Index", "presets": "Vorgabe", "policies": "Richtlinie", "fields": "Feld",
	"columns": "Spalte", "queries": "Abfrage", "choices": "Filtersatz", "actions": "Formularaktion", "states": "Zustandsregel",
	"tabs": "Reiter", "schedules": "Zeitplan", "menus": "Menüeintrag", "pages": "PDF-Seite", "layers": "Kartenebene",
}

type tfElem struct {
	table, name               string
	desc                      map[string]string // descendant id -> JSON key it was found under
	code, args, returns, fexe string
}

// tfModel holds both sides of the transfer comparison, built once per report.
type tfModel struct {
	x       *refIndex
	mods    map[string]map[string]*tfElem // module name -> top id -> element with descendants (index)
	files   map[string]*tfFile            // module id -> transfer file
	fileIDs map[string]bool               // every id in any transfer file
	dirErr  error
}

type tfFile struct {
	build int
	date  int64
	tops  map[string]*tfElem
	keys  map[string]bool // top-level lists present (older REI3 files lack e.g. menuTabs)
}

func (d *Deps) transferModel(ctx context.Context, inst string) (*tfModel, error) {
	x, err := d.refs(ctx, inst)
	if err != nil {
		return nil, err
	}
	m := &tfModel{x: x, mods: map[string]map[string]*tfElem{}, files: map[string]*tfFile{}, fileIDs: map[string]bool{}}
	for id, t := range x.table {
		if t == "module" {
			continue
		}
		mod := x.moduleOf(id)
		top := id
		for i := 0; i < 12 && top != "" && topTables[x.table[top]] == ""; i++ {
			top = x.owner[top]
		}
		if mod == "" || top == "" || topTables[x.table[top]] == "" {
			continue
		}
		if m.mods[mod] == nil {
			m.mods[mod] = map[string]*tfElem{}
		}
		e := m.mods[mod][top]
		if e == nil {
			e = &tfElem{table: x.table[top], name: x.name[top], desc: map[string]string{}}
			m.mods[mod][top] = e
		}
		if top != id {
			e.desc[id] = t
		}
	}

	in, err := d.Cfg.Instance(inst)
	if err != nil {
		return nil, err
	}
	dir := in.Dirs["transfer"]
	if dir == "" {
		m.dirErr = fmt.Errorf("Transferverzeichnis nicht konfiguriert")
		return m, nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		m.dirErr = fmt.Errorf("Transferverzeichnis nicht lesbar: %v", err)
		return m, nil
	}
	for _, de := range ents {
		modID, ok := strings.CutSuffix(de.Name(), ".json")
		if !ok || de.IsDir() {
			continue
		}
		if f := readTransfer(filepath.Join(dir, de.Name())); f != nil {
			m.files[modID] = f
			m.fileIDs[modID] = true
			for id, e := range f.tops {
				m.fileIDs[id] = true
				for c := range e.desc {
					m.fileIDs[c] = true
				}
			}
		}
	}
	return m, nil
}

func readTransfer(path string) *tfFile {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f struct {
		Content struct {
			Module map[string]json.RawMessage `json:"module"`
		} `json:"content"`
	}
	if json.Unmarshal(b, &f) != nil || f.Content.Module == nil {
		return nil
	}
	m := f.Content.Module
	out := &tfFile{tops: map[string]*tfElem{}, keys: map[string]bool{}}
	for k := range m {
		out.keys[k] = true
	}
	_ = json.Unmarshal(m["releaseBuild"], &out.build)
	_ = json.Unmarshal(m["releaseDate"], &out.date)
	for table, key := range topTables {
		var arr []map[string]any
		if json.Unmarshal(m[key], &arr) != nil {
			continue
		}
		for _, o := range arr {
			id, _ := o["id"].(string)
			if id == "" {
				continue
			}
			e := &tfElem{table: table, desc: map[string]string{}}
			e.name, _ = o["name"].(string)
			e.code, _ = o["codeFunction"].(string)
			e.args, _ = o["codeArgs"].(string)
			e.returns, _ = o["codeReturns"].(string)
			if v, ok := o["isFrontendExec"].(bool); ok {
				e.fexe = fmt.Sprint(v)
			}
			for k, v := range o {
				collectIDs(v, k, e.desc)
			}
			delete(e.desc, id)
			out.tops[id] = e
		}
	}
	return out
}

// transferDiff compares one module with the transfer file of its version. An element counts as
// deleted only if the model no longer has its id, as new only if no transfer file has it: REI3
// files elements with several owners (filter sub-queries, collection uses in other modules)
// elsewhere than the index does.
func (d *Deps) transferDiff(ctx context.Context, tm *tfModel, inst, modID, modName string, build int) ([]ChangeEvent, string, error) {
	if tm.dirErr != nil {
		return nil, "", tm.dirErr
	}
	f := tm.files[modID]
	if f == nil {
		return nil, "", fmt.Errorf("keine Transferdatei und kein gespeicherter Versionsstand")
	}
	if f.build != build {
		return nil, "", fmt.Errorf("Transferdatei hat Stand %d, die Datenbank Stand %d – kein gemeinsamer Bezug", f.build, build)
	}
	x := tm.x
	db := map[string]*tfElem{}
	skipped := map[string]bool{}
	for id, e := range tm.mods[modName] { // copy: code columns are filled per call
		if !f.keys[topTables[e.table]] { // the file format did not know this element yet
			skipped[topKind(e.table)] = true
			continue
		}
		c := *e
		db[id] = &c
	}
	pool, _, err := d.Ready(ctx, inst, "review")
	if err != nil {
		return nil, "", err
	}
	if err := scanAll(ctx, pool, `
		SELECT id::text, md5(code_function), code_args, code_returns, is_frontend_exec::text FROM app.pg_function WHERE module_id = $1
		UNION ALL
		SELECT id::text, md5(code_function), code_args, code_returns, '' FROM app.js_function WHERE module_id = $1`, func(s []string) {
		if e := db[s[0]]; e != nil {
			e.code, e.args, e.returns, e.fexe = s[1], s[2], s[3], s[4]
		}
	}, modID); err != nil {
		return nil, "", err
	}
	disp := func(id string, e *tfElem) string {
		if e.name != "" {
			return e.name
		}
		if x.table[id] != "" {
			return strings.TrimPrefix(x.label(id), kind(x.table[id])+" ")
		}
		return short8(id)
	}
	var evs []ChangeEvent
	ids := slices.Sorted(maps.Keys(f.tops))
	for _, id := range slices.Sorted(maps.Keys(db)) {
		if f.tops[id] == nil {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		fe, de := f.tops[id], db[id]
		switch {
		case de == nil:
			if x.table[id] == "" {
				evs = append(evs, ChangeEvent{Module: modName, Kind: topKind(fe.table), ID: id, Name: disp(id, fe), Was: "gelöscht"})
			}
		case fe == nil:
			if !tm.fileIDs[id] {
				evs = append(evs, ChangeEvent{Module: modName, Kind: topKind(de.table), ID: id, Name: disp(id, de), Was: "neu"})
			}
		default:
			var det []string
			prev := ""
			if fe.name != de.name {
				prev = fe.name
				det = append(det, "Name")
			}
			if fe.code != "" || de.code != "" {
				if fmt.Sprintf("%x", md5.Sum([]byte(fe.code))) != de.code {
					det = append(det, "Code")
				}
				if fe.args != de.args {
					det = append(det, "Argumente")
				}
				if fe.returns != de.returns {
					det = append(det, "Rückgabe")
				}
				if fe.fexe != de.fexe && de.fexe != "" {
					det = append(det, "Frontend-Aufruf-Freigabe "+fe.fexe+" → "+de.fexe)
				}
			}
			removed, added := map[string]string{}, map[string]string{}
			for c, k := range fe.desc {
				if x.table[c] == "" {
					removed[c] = k
				}
			}
			for c, t := range de.desc {
				if !tm.fileIDs[c] {
					added[c] = t
				}
			}
			if p := partDiff(removed, added); p != "" {
				det = append(det, p)
			}
			if len(det) > 0 {
				evs = append(evs, ChangeEvent{Module: modName, Kind: topKind(de.table), ID: id, Name: disp(id, de), Was: "geändert", PrevName: prev, Detail: strings.Join(det, ", ")})
			}
		}
	}
	ref := fmt.Sprintf("Transferdatei Stand %d vom %s (Verzeichnis transfer, Datei %s.json – benannt nach der Modul-ID)", f.build, fmtUnix(f.date), modID)
	if len(skipped) > 0 {
		ref += "; nicht verglichen (Datei aus älterem REI3): " + strings.Join(slices.Sorted(maps.Keys(skipped)), ", ")
	}
	return evs, ref, nil
}

// collectIDs gathers the "id" of every nested object, with the key of the list it was found in.
func collectIDs(v any, key string, out map[string]string) {
	switch t := v.(type) {
	case map[string]any:
		if id, ok := t["id"].(string); ok && reUUID.MatchString(id) {
			out[id] = key
		}
		for k, c := range t {
			collectIDs(c, k, out)
		}
	case []any:
		for _, c := range t {
			collectIDs(c, key, out)
		}
	}
}

// partDiff summarises sub-elements added since the file (table names) and removed (file keys).
func partDiff(file, db map[string]string) string {
	add, del := map[string]int{}, map[string]int{}
	for id, t := range db {
		if _, ok := file[id]; !ok {
			add[kind(t)]++
		}
	}
	for id, k := range file {
		if _, ok := db[id]; !ok {
			l := jsonKindDE[k]
			if l == "" {
				l = k
			}
			del[l]++
		}
	}
	var p []string
	for _, k := range slices.Sorted(maps.Keys(add)) {
		p = append(p, fmt.Sprintf("+%d %s", add[k], k))
	}
	for _, k := range slices.Sorted(maps.Keys(del)) {
		p = append(p, fmt.Sprintf("−%d %s", del[k], k))
	}
	if len(p) == 0 {
		return ""
	}
	return "Teile " + strings.Join(p, " ")
}

// versionSet is the result of comparing modules with their current version.
type versionSet struct {
	evs   []ChangeEvent // numbered 1..n
	bezug []string
	stand int
	since string
	same  int
}

// versionEvents compares every module (or one) with its current version.
func (d *Deps) versionEvents(ctx context.Context, inst, modul string) (versionSet, error) {
	var vs versionSet
	d.pollChanges(ctx)
	w := d.watch
	type modState struct {
		id, name string
		build    int
		cur      map[string]fpEntry
		vb       versionBase
		hasVB    bool
	}
	w.mu.Lock()
	var mods []modState
	for id, name := range w.names {
		if _, ok := w.snap[id]; !ok || (modul != "" && !strings.EqualFold(name, modul)) {
			continue
		}
		vb, ok := w.versions[id]
		mods = append(mods, modState{id, name, w.builds[id], w.snap[id], vb, ok && vb.Build == w.builds[id]})
	}
	vs.stand, vs.since = w.seq, w.started.Format(time.DateTime)
	lastErr := w.lastErr
	w.mu.Unlock()
	if lastErr != "" {
		return vs, fmt.Errorf("Beobachtung gestört: %s", lastErr)
	}
	if modul != "" && len(mods) == 0 {
		return vs, fmt.Errorf("Modul %q nicht gefunden", modul)
	}
	slices.SortFunc(mods, func(x, y modState) int { return strings.Compare(x.name, y.name) })
	var tm *tfModel
	for _, m := range mods {
		var es []ChangeEvent
		var ref string
		if m.hasVB {
			es = diffSnaps(m.name, m.vb.Snap, m.cur)
			ref = fmt.Sprintf("Stand %d, erfasst %s (genau je Objekt)", m.build, m.vb.At.Format(dateMinute))
		} else {
			var err error
			if tm == nil {
				if tm, err = d.transferModel(ctx, inst); err != nil {
					return vs, err
				}
			}
			es, ref, err = d.transferDiff(ctx, tm, inst, m.id, m.name, m.build)
			if err != nil {
				vs.bezug = append(vs.bezug, m.name+": "+err.Error())
				continue
			}
			ref += " (Namen, Code, Argumente, Freigabe, Bestandteile; Einstellungen nicht)"
		}
		if len(es) == 0 && modul == "" {
			vs.same++
			continue
		}
		vs.bezug = append(vs.bezug, m.name+": "+ref)
		vs.evs = append(vs.evs, es...)
	}
	for i := range vs.evs {
		vs.evs[i].Seq = i + 1
	}
	return vs, nil
}

// eventLine formats one change; withTime adds the detection time (checkpoint list).
func eventLine(e ChangeEvent, withTime bool) string {
	line := fmt.Sprintf("#%d ", e.Seq)
	if withTime {
		line += e.At.Format("01-02 15:04:05") + " "
	}
	line += fmt.Sprintf("%s · %s %s · %s", e.Module, e.Kind, e.Name, e.Was)
	if e.Detail != "" {
		line += ": " + e.Detail
	}
	if e.PrevName != "" {
		line += " (vorher " + e.PrevName + ")"
	}
	if e.Offline {
		line += " [während REImdall nicht lief]"
	}
	return line
}

// versionReport lists, per module, the changes since its current version.
func (d *Deps) versionReport(ctx context.Context, a ChangesArgs) (ChangesOut, error) {
	out := ChangesOut{Instanz: a.Instanz, Aenderungen: []string{}}
	vs, err := d.versionEvents(ctx, a.Instanz, a.Modul)
	out.Stand, out.BeobachtetSeit, out.Bezug = vs.stand, vs.since, vs.bezug
	if err != nil {
		return out, err
	}
	if vs.same > 0 {
		out.Bezug = append(out.Bezug, fmt.Sprintf("%d weitere Module unverändert seit ihrer Version", vs.same))
	}
	for _, e := range vs.evs {
		out.Aenderungen = append(out.Aenderungen, eventLine(e, false))
	}
	if len(vs.evs) > 0 {
		out.Befunde, out.Weiter = d.checkChanges(ctx, a.Instanz, slices.Clone(vs.evs))
	}
	out.Hinweis = "Bezug: die aktuelle Version jedes Moduls (Nummern hier nur zur Zuordnung der Befunde, kein Merkpunkt). " +
		"Gespeicherter Versionsstand entsteht, wenn REImdall beim Erstellen der Version läuft; sonst Vergleich mit der Transferdatei der Version."
	return out, nil
}
