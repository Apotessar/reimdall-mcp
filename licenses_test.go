package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every module in go.mod must be in THIRD_PARTY_LICENSES with its current version (ci/licenses.sh),
// except the test-only ones.
func TestThirdPartyLicenses(t *testing.T) {
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	texts, err := os.ReadFile("THIRD_PARTY_LICENSES")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`(?m)^\t(\S+ v\S+)`).FindAllStringSubmatch(string(mod), -1) {
		if !strings.HasPrefix(m[1], "github.com/santhosh-tekuri/jsonschema") && !strings.Contains(string(texts), "\n"+m[1]+"\n") {
			t.Errorf("%s is missing: run ci/licenses.sh", m[1])
		}
	}
	if !strings.Contains(string(texts), "Gabriel Victor Herbert") {
		t.Error("REI3 license is missing")
	}
}
