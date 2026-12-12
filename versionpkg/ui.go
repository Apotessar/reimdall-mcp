package versionpkg

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const UIFormat = "reimdall-ui-index/0"

// UIIndex holds the texts of the REI3 user interface of one feature release (all languages),
// the components showing each text and how users reach them. Built by ui/build.py.
type UIIndex struct {
	Format         string            `json:"format"`
	FeatureRelease string            `json:"featureRelease"`
	Source         string            `json:"source"`
	Languages      []string          `json:"languages"`
	Entries        map[string]string `json:"entries"` // root ("admin") or component tag -> how users get there
	Keys           map[string]UIKey  `json:"keys"`
	Components     map[string]UIComp `json:"components"`
}

type UIKey struct {
	T map[string]string `json:"t"`           // language -> text
	C []string          `json:"c,omitempty"` // component tags
}

type UIComp struct {
	File   string    `json:"file"`
	Routes []UIRoute `json:"routes"`
	Within []string  `json:"within,omitempty"` // top components when there is no route
}

type UIRoute struct {
	Path string   `json:"path"`
	Menu []string `json:"menu"` // caption keys from root to the menu entry
}

// loadUI reads dir/ui/rei3-<fr>.json; a missing file is not an error.
func loadUI(dir, fr string) (*UIIndex, error) {
	b, err := os.ReadFile(filepath.Join(dir, "ui", "rei3-"+fr+".json"))
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var u UIIndex
	if err := json.Unmarshal(b, &u); err != nil {
		return nil, err
	}
	if u.Format != UIFormat || u.FeatureRelease != fr || len(u.Keys) == 0 {
		return nil, fmt.Errorf("ui index %s: unexpected format %q or release %q", fr, u.Format, u.FeatureRelease)
	}
	return &u, nil
}
