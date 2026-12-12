package versionpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Every shipped package must satisfy the JSON Schema and the Go-side invariants.
func TestShippedPackages(t *testing.T) {
	c := jsonschema.NewCompiler()
	sch, err := c.Compile("../schema/version-package-v0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("../packages/rei3-*.json")
	if len(files) == 0 {
		t.Fatal("no packages found")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		if err := sch.Validate(doc); err != nil {
			t.Errorf("%s: %v", f, err)
		}
		if _, err := Load(f); err != nil {
			t.Error(err)
		}
	}
}

func TestDeniedColumnInInventoryIsRejected(t *testing.T) {
	p := &Package{Format: Format, License: "MIT"}
	p.Fingerprint = append(p.Fingerprint, struct {
		Check  string `json:"check"`
		Name   string `json:"name"`
		Expect bool   `json:"expect"`
	}{"relation", "instance.log", true})
	p.Inventory = map[string]map[string][]string{"betrieb": {"instance.login": {"id", "hash"}}}
	p.DenyList = []Deny{{Object: "instance.login.hash", Reason: "x", Source: "x"}}
	if err := p.validate(); err == nil {
		t.Fatal("expected error for denied column in inventory")
	}
	p.DenyList = []Deny{{Object: "instance.login", Reason: "x", Source: "x"}}
	if err := p.validate(); err == nil {
		t.Fatal("expected error for denied table in inventory")
	}
}

func TestConfigKeysRejectSecrets(t *testing.T) {
	p := &Package{Format: Format, License: "MIT"}
	p.Fingerprint = append(p.Fingerprint, struct {
		Check  string `json:"check"`
		Name   string `json:"name"`
		Expect bool   `json:"expect"`
	}{"relation", "instance.log", true})
	p.Inventory = map[string]map[string][]string{"konfig": {"instance.config": {"name", "value"}}}
	p.DenyList = []Deny{{Object: "instance.config", Reason: "x", Source: "x", Except: []string{"konfig"}}}
	if err := p.validate(); err != nil {
		t.Fatalf("except must allow konfig: %v", err)
	}
	p.ConfigKeys = map[string][]string{"log": {"logApi", "tokenSecret"}}
	if err := p.validate(); err == nil {
		t.Fatal("tokenSecret in configKeys must be rejected")
	}
}
