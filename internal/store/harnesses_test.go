package store

import (
	"slices"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
)

func TestHarnessControls(t *testing.T) {
	want := map[string]string{
		"hermes-agent": `/context\r`,
		"ollama-chat":  `/show info\r`,
		"llama-cli":    `/regen\r`,
		"ai-shell":     `ollama list\r`,
	}
	for _, bar := range BuiltinBars() {
		if bar.Group != "Self-hosted AI" {
			continue
		}
		for _, b := range bar.Buttons {
			if b.Value == want[bar.ID] {
				delete(want, bar.ID)
			}
			if b.Ask != "" || b.Hotkey != "" || b.Tooltip == "" {
				t.Errorf("unexpected confirmation, hotkey or missing help on %s", b.ID)
			}
			switch b.Action {
			case "insert":
				if !b.ValidInsert() || strings.ContainsAny(b.Value, `\{}`) {
					t.Errorf("unsafe insert %s: %q", b.ID, b.Value)
				}
			case "send":
				if b.Target != "single" {
					t.Errorf("could broadcast %s", b.ID)
				}
				m, err := macro.Parse(b.Value, nil)
				if err != nil {
					t.Fatal(err)
				}
				steps := m.Preview(nil)
				if len(m.Questions) > 0 || len(steps) != 1 || steps[0].Kind != "send" {
					t.Errorf("expected one fixed command for %s", b.ID)
					continue
				}
				if b.Value == `\x03` {
					if steps[0].Text != "\x03" {
						t.Errorf("interrupt must only send Ctrl+C: %q", steps[0].Text)
					}
					continue
				}
				cmd, ok := strings.CutSuffix(b.Value, `\r`)
				if !ok || steps[0].Text != cmd+"\r" || strings.ContainsAny(cmd, "\\{}\r\n") || strings.HasPrefix(cmd, "/") == (bar.ID == "ai-shell") {
					t.Errorf("wrong command for %s: %q", b.ID, b.Value)
				}
			default:
				t.Errorf("unexpected action in %s", b.ID)
			}
		}
	}
	if len(want) > 0 {
		t.Errorf("missing controls: %v", want)
	}
}

func TestPortableSingleTerminalButtons(t *testing.T) {
	source := model.ButtonBar{Buttons: []model.Button{
		{Action: "send", Value: `/context\r`, Target: "single"},
		{Action: "insert", Value: "/read ", Target: "all"},
		{Action: "insert", Value: "line\rnext"},
		{Action: "send", Value: "other", Target: "all"},
	}}
	if len(safeBar(source, false).Buttons) != 0 {
		t.Fatal("included commands without opting in")
	}
	got := safeBar(source, true).Buttons
	want := []model.Button{
		{Action: "send", Value: `/context\r`, Target: "single", Ask: "always"},
		{Action: "insert", Value: "/read ", Ask: "always"},
		{Action: "send", Value: "other", Ask: "always"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("unsafe sync: %+v", got)
	}
}
