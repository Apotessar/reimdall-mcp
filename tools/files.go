package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type FilesArgs struct {
	Target
	Verzeichnis string `json:"verzeichnis" jsonschema:"transfer (Original-Module beim Import), export (Dateiexporte aus Backend-Funktionen, z. B. CSV), import (Dateiimporte) oder files (Dateianhänge)"`
	Muster      string `json:"muster,omitempty" jsonschema:"Optionaler Teil des Dateinamens (ohne Groß-/Kleinschreibung); bei transfer auch des Modulnamens"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Anzahl Einträge, 1-500 (Standard 100), neueste zuerst"`
}

type FileEntry struct {
	Name      string      `json:"name"` // relative to the directory
	Groesse   int64       `json:"groesse"`
	Geaendert string      `json:"geaendert"`
	SHA256    string      `json:"sha256,omitempty"`
	Modul     *ModuleFile `json:"modul,omitempty"` // transfer only
}

// ModuleFile describes a module transfer file (REI3 types.Module, subset).
type ModuleFile struct {
	Name            string `json:"name"`
	Stand           int    `json:"stand"`                     // releaseBuild
	Veroeffentlicht string `json:"veroeffentlicht,omitempty"` // releaseDate
	REI3Build       int    `json:"rei3Build"`                 // releaseBuildApp: platform build at release
	Eltern          string `json:"eltern,omitempty"`          // parentId → name (customizing)
	Abhaengig       int    `json:"abhaengigkeiten"`
	StandInDB       int    `json:"standInDatenbank,omitempty"`
	Befund          string `json:"befund,omitempty"` // ohne_modul | stand_abweichend | rei3_zu_alt
}

type FilesOut struct {
	Instanz         string      `json:"instanz"`
	Verzeichnis     string      `json:"verzeichnis"`
	Pfad            string      `json:"pfad,omitempty"`
	Anzahl          int         `json:"anzahl"`
	Gesamtgroesse   int64       `json:"gesamtgroesse"`
	Eintraege       []FileEntry `json:"eintraege"`
	ModuleOhneDatei []string    `json:"moduleOhneDatei,omitempty"` // transfer only
	Hinweis         string      `json:"hinweis"`
}

const filesDesc = `Dateien eines REI3-Verzeichnisses mit Name, Größe, Zeit und SHA-256, nie der Inhalt. ` +
	`transfer = Original-Module beim letzten Import (Stand, REI3-Build, Abhängigkeiten, Abgleich mit der Datenbank). ` +
	`export/import/files können personenbezogene Daten enthalten.`

const (
	hintTransfer = "Transferdateien enthalten Modelldaten, keine personenbezogenen Daten. Zeitstempel = letzter Import des Moduls."
	hintPersonal = "Dieses Verzeichnis kann personenbezogene Daten enthalten. REImdall zeigt nur Name, Größe, Zeit und Hash. " +
		"Inhalte nur auf ausdrückliche Nachfrage des Nutzers und mit diesem Hinweis."
	maxHashBytes = 1 << 30 // per call; larger totals are listed without hash
)

func (d *Deps) AddFiles(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "dateien_auflisten", Title: "REI3-Verzeichnis auflisten", Description: filesDesc,
		InputSchema: inputSchema[FilesArgs](map[string][]string{"verzeichnis": {"transfer", "export", "import", "files"}}),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, Audited(d, "dateien_auflisten", d.files))
}

func (d *Deps) files(ctx context.Context, _ *mcp.CallToolRequest, a FilesArgs) (*mcp.CallToolResult, FilesOut, error) {
	out := FilesOut{Instanz: a.Instanz, Verzeichnis: a.Verzeichnis, Eintraege: []FileEntry{}, Hinweis: hintPersonal}
	if a.Verzeichnis == "transfer" {
		out.Hinweis = hintTransfer
	}
	pool, gate, err := d.Ready(ctx, a.Instanz, "betrieb")
	if err != nil {
		return nil, out, err
	}
	in, _ := d.Cfg.Instance(a.Instanz)
	dir := in.Dirs[a.Verzeichnis]
	switch {
	case !validDir(a.Verzeichnis):
		return nil, out, fmt.Errorf("unbekanntes Verzeichnis %q (transfer, export, import, files)", a.Verzeichnis)
	case dir == "":
		out.Hinweis = "In REI3 nicht eingerichtet (paths." + rei3PathName(a.Verzeichnis) + " ist leer) oder in REImdall nicht konfiguriert."
		return nil, out, nil
	}
	out.Pfad = dir
	limit := a.Limit
	if limit < 1 || limit > 500 {
		limit = 100
	}

	// Transfer files are named <module-id>.json, so muster also matches module names there.
	byName := map[string]bool{}
	if a.Verzeichnis == "transfer" && a.Muster != "" {
		if err := scanAll(ctx, pool, `SELECT id::text || '.json' FROM app.module WHERE strpos(lower(name), lower($1)) > 0`,
			func(s []string) { byName[s[0]] = true }, a.Muster); err != nil {
			return nil, out, err
		}
	}

	// Collect regular files; symlinks are not followed.
	var all []FileEntry
	err = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return err
		}
		if !e.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if a.Muster != "" && !byName[rel] && !strings.Contains(strings.ToLower(rel), strings.ToLower(a.Muster)) {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return nil
		}
		out.Anzahl++
		out.Gesamtgroesse += info.Size()
		all = append(all, FileEntry{Name: rel, Groesse: info.Size(), Geaendert: info.ModTime().Format(time.DateTime)})
		return nil
	})
	if err != nil {
		return nil, out, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Geaendert > all[j].Geaendert })
	if len(all) > limit {
		all = all[:limit]
	}
	var hashed int64
	for i := range all {
		if hashed+all[i].Groesse <= maxHashBytes {
			all[i].SHA256, _ = fileHash(filepath.Join(dir, all[i].Name))
			hashed += all[i].Groesse
		}
	}
	if all != nil {
		out.Eintraege = all
	}

	if a.Verzeichnis == "transfer" {
		if err := transferMeta(ctx, pool, dir, buildOf(gate.Version), a.Muster == "", &out); err != nil {
			return nil, out, err
		}
	}
	return nil, out, nil
}

// transferMeta reads module metadata from transfer files (<module-id>.json, REI3 transfer/transfer.go 308)
// and compares it with app.module.
// whole: the listing covers the directory (no muster), so modules without a file can be named.
func transferMeta(ctx context.Context, pool *pgxpool.Pool, dir string, build int, whole bool, out *FilesOut) error {
	type dbModule struct {
		name  string
		build int
	}
	db := map[string]dbModule{} // by module id
	rows, err := pool.Query(ctx, `SELECT id::text, name, release_build FROM app.module`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var m dbModule
		if err := rows.Scan(&id, &m.name, &m.build); err != nil {
			rows.Close()
			return err
		}
		db[id] = m
	}
	rows.Close()

	seen := map[string]bool{}
	for i := range out.Eintraege {
		e := &out.Eintraege[i]
		id, ok := strings.CutSuffix(e.Name, ".json")
		if !ok || strings.Contains(id, string(filepath.Separator)) {
			continue
		}
		var f struct {
			Content struct {
				Module struct {
					Name            string   `json:"name"`
					ParentId        *string  `json:"parentId"`
					ReleaseBuild    int      `json:"releaseBuild"`
					ReleaseBuildApp int      `json:"releaseBuildApp"`
					ReleaseDate     int64    `json:"releaseDate"`
					DependsOn       []string `json:"dependsOn"`
				} `json:"module"`
			} `json:"content"`
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name))
		if err != nil || json.Unmarshal(b, &f) != nil {
			continue
		}
		m := f.Content.Module
		mf := &ModuleFile{Name: m.Name, Stand: m.ReleaseBuild, REI3Build: m.ReleaseBuildApp,
			Veroeffentlicht: fmtUnix(m.ReleaseDate), Abhaengig: len(m.DependsOn)}
		if m.ParentId != nil {
			mf.Eltern = db[*m.ParentId].name
		}
		seen[id] = true
		dm, inDB := db[id]
		mf.StandInDB = dm.build
		switch {
		case !inDB:
			mf.Befund = "ohne_modul"
		case dm.build != m.ReleaseBuild:
			mf.Befund = "stand_abweichend"
		case build > 0 && m.ReleaseBuildApp > build:
			mf.Befund = "rei3_zu_alt"
		}
		e.Modul = mf
	}
	// Only meaningful when the whole directory was listed.
	if whole && len(out.Eintraege) == out.Anzahl {
		for id, m := range db {
			if !seen[id] {
				out.ModuleOhneDatei = append(out.ModuleOhneDatei, m.name)
			}
		}
		sort.Strings(out.ModuleOhneDatei)
	}
	return nil
}

func validDir(s string) bool {
	return s == "transfer" || s == "export" || s == "import" || s == "files"
}

func rei3PathName(s string) string {
	if n, ok := map[string]string{"export": "fileExport", "import": "fileImport"}[s]; ok {
		return n
	}
	return s
}

func buildOf(version string) int {
	i := strings.LastIndex(version, ".")
	b, _ := strconv.Atoi(version[i+1:])
	return b
}

// fileHash returns the SHA-256 of a file, cached by path, size and modification time.
var hashCache sync.Map // key: path|size|mtime

func fileHash(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())
	if v, ok := hashCache.Load(key); ok {
		return v.(string), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	hashCache.Store(key, sum)
	return sum, nil
}
