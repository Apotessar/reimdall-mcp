package tools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileHashCache(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.csv")
	os.WriteFile(p, []byte("x;y\n"), 0o644)
	h1, err := fileHash(p)
	if err != nil || len(h1) != 64 {
		t.Fatal(h1, err)
	}
	os.WriteFile(p, []byte("x;y;z\n"), 0o644) // size changes → new hash
	if h2, _ := fileHash(p); h2 == h1 {
		t.Error("cache not invalidated")
	}
}

func TestHelpers(t *testing.T) {
	if buildOf("3.13.5.7244") != 7244 || buildOf("") != 0 {
		t.Error("buildOf")
	}
	if rei3PathName("export") != "fileExport" || rei3PathName("transfer") != "transfer" {
		t.Error("rei3PathName")
	}
	if validDir("certificates") || validDir("temp") || !validDir("files") {
		t.Error("validDir")
	}
}
