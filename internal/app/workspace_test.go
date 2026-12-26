package app

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestSafeWorkspace(t *testing.T) {
	a, _ := open(t)
	raw := json.RawMessage(`{"spaces":[{"name":"work","data":"sensitive"}],"tabs":{"saved":"a123","one":{"protocol":"ssh","host":"router","loginSteps":[{"send":"sensitive"}],"notes":"sensitive","ssh":{"identityFiles":["sensitive"]}},"shell":{"protocol":"local","local":{"args":["sensitive"]}}}}`)
	if err := a.SetUIState("open", raw); err != nil {
		t.Fatal(err)
	}
	v, err := a.store.UIState("open")
	if err != nil || bytes.Contains(v, []byte("sensitive")) || !bytes.Contains(v, []byte("router")) || !bytes.Contains(v, []byte("a123")) {
		t.Fatal("unsafe or missing layout")
	}
}
func TestActivityMetadata(t *testing.T) {
	a, _ := open(t)
	for _, what := range []string{"Run a command", "Send text", "Web request", "Plan applied"} {
		a.note(Activity{What: what, Source: "sensitive", Target: "/sensitive", Result: "sensitive", Failed: true})
	}
	b, err := os.ReadFile(a.logFile())
	if err != nil || bytes.Contains(b, []byte("sensitive")) || !bytes.Contains(b, []byte("Web request")) {
		t.Error("unsafe or missing log")
	}
}
