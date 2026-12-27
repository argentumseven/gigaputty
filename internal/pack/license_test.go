package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectAndComponentLicenses(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sbom.cdx.json")
	if err := bill(path, exe, "1.2.3", []part{{name: "example", license: "MIT"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	type component struct {
		Licenses []struct{ License struct{ ID string } }
	}
	var doc struct {
		Metadata   struct{ Component component }
		Components []component
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Metadata.Component.Licenses; len(got) != 1 || got[0].License.ID != "Apache-2.0" {
		t.Fatalf("unexpected project license: %+v", got)
	}
	if got := doc.Components; len(got) != 1 || len(got[0].Licenses) != 1 || got[0].Licenses[0].License.ID != "MIT" {
		t.Fatalf("component license changed: %+v", got)
	}
}
