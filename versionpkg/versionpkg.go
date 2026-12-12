// Package versionpkg loads REImdall version packages (one per REI3 feature release).
// The format is defined by schema/version-package-v0.schema.json.
package versionpkg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const Format = "reimdall-version-package/0"

type Package struct {
	Format  string `json:"format"`
	License string `json:"license"`
	Rei3    struct {
		FeatureRelease string `json:"featureRelease"`
		MinVersion     string `json:"minVersion"`
		MaxTested      string `json:"maxTested"`
	} `json:"rei3"`
	Fingerprint []struct {
		Check  string `json:"check"`
		Name   string `json:"name"`
		Expect bool   `json:"expect"`
	} `json:"fingerprint"`
	// Inventory maps profile -> "schema.table" -> granted columns.
	Inventory     map[string]map[string][]string `json:"inventory"`
	DenyList      []Deny                         `json:"denyList"`
	DynamicTables []struct {
		Pattern string `json:"pattern"`
		Access  string `json:"access"`
	} `json:"dynamicTables"`
	// ConfigKeys (U28) is the fixed allow-list of instance.config names per area, read by
	// einstellungen_zeigen through the konfig profile. Secrets never belong here (validate).
	ConfigKeys map[string][]string `json:"configKeys,omitempty"`
	// ConfigDefaults are the values REI3 sets on installation, for the keys in ConfigKeys (handbook/build.py).
	ConfigDefaults map[string]string `json:"configDefaults,omitempty"`
	Handbook       *Handbook         `json:"handbook,omitempty"`
	UI             *UIIndex          `json:"-"` // from ui/rei3-<fr>.json next to the package, optional
}

// Handbook is the short REI3 knowledge for the model (U19/V7): Core goes into the
// server instructions, Topics are served as resources and via handbuch_lesen.
type Handbook struct {
	Core     []string          `json:"core"`
	Topics   map[string]Topic  `json:"topics"`
	Hints    map[string]string `json:"hints,omitempty"`    // key (e.g. sqlstate:23505) -> short meaning
	Patterns []Pattern         `json:"patterns,omitempty"` // log message substring -> meaning
}

type Pattern struct {
	Match string `json:"match"`
	Text  string `json:"text"`
}

type Topic struct {
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	Docs    []string `json:"docs,omitempty"`    // chapters of the official REI3 documentation this topic covers
	Aliases []string `json:"aliases,omitempty"` // search terms leading to this topic (handbuch_lesen)
}

// Deny is a table ("schema.table") or column ("schema.table.column") that must stay unreadable.
type Deny struct {
	Object string `json:"object"`
	Reason string `json:"reason"`
	Source string `json:"source"`
	// Except names profiles that may read the object anyway (U28: konfig reads instance.config,
	// but only through the fixed key list ConfigKeys).
	Except []string `json:"except,omitempty"`
}

// DeniedFor reports whether the object must stay unreadable for a profile.
func (d Deny) DeniedFor(profile string) bool { return !slices.Contains(d.Except, profile) }

// Table and Column split a deny object; Column is empty for whole tables.
func (d Deny) Table() string {
	p := strings.Split(d.Object, ".")
	return p[0] + "." + p[1]
}

func (d Deny) Column() string {
	if p := strings.Split(d.Object, "."); len(p) == 3 {
		return p[2]
	}
	return ""
}

// Load reads and checks one package file. Unknown fields are rejected.
func Load(path string) (*Package, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var p Package
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := p.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &p, nil
}

// LoadDir loads all packages in a directory, keyed by feature release.
func LoadDir(dir string) (map[string]*Package, error) {
	files, err := filepath.Glob(filepath.Join(dir, "rei3-*.json"))
	if err != nil {
		return nil, err
	}
	out := map[string]*Package{}
	for _, f := range files {
		p, err := Load(f)
		if err != nil {
			return nil, err
		}
		if p.UI, err = loadUI(dir, p.Rei3.FeatureRelease); err != nil {
			return nil, err
		}
		out[p.Rei3.FeatureRelease] = p
	}
	return out, nil
}

// validate enforces the invariants the JSON Schema cannot express.
func (p *Package) validate() error {
	if p.Format != Format || p.License != "MIT" {
		return fmt.Errorf("unsupported format %q or license %q", p.Format, p.License)
	}
	if len(p.Fingerprint) == 0 || len(p.Inventory) == 0 {
		return fmt.Errorf("fingerprint and inventory must not be empty")
	}
	// A denied object must never appear in any profile's inventory.
	for _, d := range p.DenyList {
		for prof, tables := range p.Inventory {
			cols, ok := tables[d.Table()]
			if !ok || !d.DeniedFor(prof) {
				continue
			}
			if d.Column() == "" {
				return fmt.Errorf("profile %s grants denied table %s", prof, d.Object)
			}
			for _, c := range cols {
				if c == d.Column() {
					return fmt.Errorf("profile %s grants denied column %s", prof, d.Object)
				}
			}
		}
	}
	for area, keys := range p.ConfigKeys {
		for _, k := range keys {
			if slices.Contains(SecretConfigKeys, k) {
				return fmt.Errorf("configKeys.%s contains the secret %s", area, k)
			}
		}
	}
	return nil
}

// SecretConfigKeys are instance.config names that must never be output (REI3 config_store.go 21-26).
var SecretConfigKeys = []string{"tokenSecret", "exportPrivateKey", "licenseFile", "repoPass", "repoUser", "repoPublicKeys", "instanceId"}

// Profiles returns the profile names in stable order.
func (p *Package) Profiles() []string {
	out := make([]string, 0, len(p.Inventory))
	for k := range p.Inventory {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Tables returns the tables of a profile in stable order.
func (p *Package) Tables(profile string) []string {
	out := make([]string, 0, len(p.Inventory[profile]))
	for k := range p.Inventory[profile] {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
