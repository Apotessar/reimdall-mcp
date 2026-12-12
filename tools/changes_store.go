package tools

import (
	"crypto/md5"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"
)

// The watcher keeps its state in <paths.data>/aenderungen-<instance>.json.
// - Restart: the stored fingerprints are compared on the first poll; changes made while REImdall
//   was not running appear as events (Offline), checkpoints (seq) stay valid.
// - Version: when release_build of a module changes, the current state becomes the baseline of
//   that version; "since the version" is then a comparison of two stored states (no export).
// The file holds fingerprints (md5, short setting values, names) – no business data.

type versionBase struct {
	Build int
	At    time.Time
	Snap  map[string]fpEntry
}

type fpJSON struct {
	K, N, H string
	C       map[string]string `json:",omitempty"`
	P       map[string]string `json:",omitempty"`
}

func (e fpEntry) MarshalJSON() ([]byte, error) {
	return json.Marshal(fpJSON{e.kind, e.name, e.hash, e.cols, e.parts})
}

func (e *fpEntry) UnmarshalJSON(b []byte) error {
	var j fpJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	*e = fpEntry{kind: j.K, name: j.N, hash: j.H, cols: j.C, parts: j.P}
	if e.cols == nil {
		e.cols = map[string]string{}
	}
	if e.parts == nil {
		e.parts = map[string]string{}
	}
	return nil
}

type watchState struct {
	Format   string
	Started  time.Time
	Seq      int
	Events   []ChangeEvent
	Stamp    map[string]int64
	Names    map[string]string
	Builds   map[string]int
	Snap     map[string]map[string]fpEntry
	Versions map[string]versionBase
	Reviews  map[string]review `json:",omitempty"`
}

// fpFormat changes whenever the fingerprint SQL changes (new REImdall release, other grants);
// fingerprints of different formats are not comparable.
func fpFormat(inv map[string][]string) string {
	var b strings.Builder
	for _, k := range fpKinds {
		q, _ := fpSQL(k, inv)
		b.WriteString(q)
	}
	return fmt.Sprintf("%x", md5.Sum([]byte(b.String())))
}

func (w *watcher) load(format string) {
	w.format = format
	if w.path == "" {
		return
	}
	b, err := os.ReadFile(w.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("Änderungsbeobachtung: Stand nicht lesbar: %v", err)
		}
		return
	}
	var st watchState
	if err := json.Unmarshal(b, &st); err != nil {
		log.Printf("Änderungsbeobachtung: Stand nicht lesbar: %v", err)
		w.note = "Gespeicherter Stand war nicht lesbar und wurde neu erfasst."
		return
	}
	w.started, w.seq, w.events = st.Started, st.Seq, st.Events
	for k, v := range st.Reviews { // reviews keep their fingerprint; a new format lets them expire
		w.reviews[k] = v
	}
	if st.Format != format {
		// keep the history, but fingerprints and version baselines are incomparable
		w.note = "REImdall oder die Leserechte wurden geändert: Stand neu erfasst; Bezug „seit Version“ gilt erst ab der nächsten Version (bis dahin Vergleich mit der Transferdatei)."
		return
	}
	for k, v := range st.Stamp {
		w.stamp[k] = v
	}
	for k, v := range st.Names {
		w.names[k] = v
	}
	for k, v := range st.Builds {
		w.builds[k] = v
	}
	for k, v := range st.Snap {
		w.snap[k] = v
	}
	for k, v := range st.Versions {
		w.versions[k] = v
	}
}

func (w *watcher) save() {
	if w.path == "" {
		return
	}
	st := watchState{Format: w.format, Started: w.started, Seq: w.seq, Events: slices.Clone(w.events),
		Stamp: w.stamp, Names: w.names, Builds: w.builds, Snap: w.snap, Versions: w.versions, Reviews: w.reviews}
	b, err := json.Marshal(st)
	if err == nil {
		tmp := w.path + ".tmp"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, w.path)
		}
	}
	if err != nil {
		log.Printf("Änderungsbeobachtung: Stand nicht gespeichert: %v", err)
	}
}
