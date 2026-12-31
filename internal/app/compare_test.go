package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
)

func TestCompareCommandValidation(t *testing.T) {
	for _, s := range []string{"", "\n\t", "show\x1b[0m", "show\rreload", "x\u202e", "cat\tfoo", "username demo password guess", strings.Repeat("x", 4097), strings.Repeat("cmd\n", 33)} {
		if _, err := CompareCommands(s); err == nil {
			t.Errorf("accepted unsafe or invalid input %.24q", s)
		}
	}
	if got, err := CompareCommands("  show route\r\n\nshow configuration | display set \n"); err != nil || !slices.Equal(got, []string{"show route", "show configuration | display set"}) {
		t.Fatal(got, err)
	}
}

func TestCompareSessions(t *testing.T) {
	a, w := open(t)
	w.reply["secret"] = map[string]any{"value": "pw"}
	var pair [2]CompareTarget
	var tabs [2]*Tab
	for i, vlan := range []string{"vlan 10", "vlan 20"} {
		var extra atomic.Value
		extra.Store(vlan)
		id := connect(t, a, w, model.Session{Name: "switch", Protocol: "ssh", Host: "127.0.0.1", Port: router(t, &extra), Username: "admin"})
		w.wait("prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
		tabs[i], _ = a.tab(id)
		info := tabs[i].info()
		pair[i] = CompareTarget{Tab: id, Generation: info.Generation, Guarded: info.Guarded(), Commands: "show running-config"}
	}
	var initial [2]time.Time
	for i, v := range tabs {
		v.mu.Lock()
		initial[i] = v.lastSent
		v.mu.Unlock()
	}
	checkNothing := func(p [2]CompareTarget) {
		t.Helper()
		out, err := CompareSessions(t.Context(), a, p, nil)
		if err == nil || out[0] != nil || out[1] != nil {
			t.Fatal("accepted invalid sessions", err)
		}
		for i, v := range tabs {
			v.mu.Lock()
			sent := v.lastSent != initial[i]
			v.mu.Unlock()
			if sent {
				t.Fatal("sent input before checking both targets")
			}
		}
	}
	bad := pair
	bad[1] = bad[0]
	checkNothing(bad)
	bad = pair
	bad[1].Generation++
	checkNothing(bad)
	bad = pair
	bad[1].Guarded = !bad[1].Guarded
	checkNothing(bad)
	bad = pair
	bad[1].Commands = "\x03"
	checkNothing(bad)
	tabs[1].sendMu.Lock()
	checkNothing(pair)
	tabs[1].sendMu.Unlock()
	tabs[1].mu.Lock()
	tabs[1].begun = "show"
	tabs[1].begunAt = tabs[1].stream.Mark().Line
	tabs[1].mu.Unlock()
	checkNothing(pair)
	tabs[1].mu.Lock()
	tabs[1].begun = ""
	tabs[1].mu.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := CompareSessions(ctx, a, pair, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	text, err := CompareSessions(t.Context(), a, pair, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, replies := range text {
		if len(replies) != 1 {
			t.Fatal("missing response", i, replies)
		}
		v := replies[0]
		if !strings.Contains(v, []string{"vlan 10", "vlan 20"}[i]) || !strings.Contains(v, "Gi1/0/40") || strings.Contains(v, "More") || strings.Contains(v, "sw-01#") || strings.Contains(v, "show running-config") {
			t.Fatal("incorrect capture", v)
		}
	}
	// A single-side refresh must not even acquire the other sender.
	for i := range 2 {
		one := [2]CompareTarget{}
		one[i] = pair[i]
		one[i].Commands += "\nshow running-config"
		tabs[1-i].sendMu.Lock()
		parts, err := CompareSessions(t.Context(), a, one, nil)
		tabs[1-i].sendMu.Unlock()
		if err != nil || len(parts[i]) != 2 || parts[1-i] != nil || parts[i][0] == parts[i][1] {
			t.Fatalf("side %d did not return two distinct command replies: %v", i, err)
		}
	}
	bad = pair
	bad[0].Commands = "invalid-private-argument\nshow running-config"
	bad[1].Commands = "slow\nshow running-config"
	var steps int
	text, err = CompareSessions(t.Context(), a, bad, func(i, n int) { steps++ })
	if err == nil || text[0] != nil || text[1] != nil || strings.Contains(err.Error(), "private-argument") || steps != 1 {
		t.Fatal("error did not stop both captures", err, steps)
	}
	if _, err = os.Stat(a.configFolder()); !os.IsNotExist(err) {
		t.Fatal("created config output", err)
	}
}

func TestCompareOutputExport(t *testing.T) {
	a, _ := open(t)
	dst := filepath.Join(t.TempDir(), "result.txt")
	if err := ExportOutput(a, dst, "one\n two"); err != nil {
		t.Fatal(err)
	}
	if err := ExportOutput(a, dst, "three"); err == nil {
		t.Fatal("overwrote an existing file")
	}
	b, err := os.ReadFile(dst)
	if err != nil || string(b) != "one\n two" {
		t.Fatal(string(b), err)
	}
	if err := ExportOutput(a, filepath.Join(a.store.Dir, "export.txt"), "no"); err == nil && a.store.Profile != nil {
		t.Fatal("plaintext inside protected profile")
	}
	a.security = Security{Mode: StrictSecurity}
	if err := ExportOutput(a, dst+"2", "no"); err == nil {
		t.Fatal("STIG export")
	}
	if _, err := CompareSessions(t.Context(), a, [2]CompareTarget{}, nil); err == nil || !strings.Contains(err.Error(), "STIG") {
		t.Fatal("STIG run", err)
	}
	a.security = Security{Mode: CustomSecurity, Off: []string{"automation"}}
	if _, err := CompareSessions(t.Context(), a, [2]CompareTarget{}, nil); err == nil || !strings.Contains(strings.ToLower(err.Error()), "automation") {
		t.Fatal("policy", err)
	}
}

func TestCompareSessionsNoBlindInput(t *testing.T) {
	for _, command := range []string{"login", "reload"} {
		t.Run(command, func(t *testing.T) {
			a, w := open(t)
			w.reply["secret"] = map[string]any{"value": "pw"}
			var targets [2]CompareTarget
			for i := range targets {
				var extra atomic.Value
				extra.Store("vlan 10")
				id := connect(t, a, w, model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: router(t, &extra), Username: "admin"})
				tab, _ := a.tab(id)
				w.wait("ready", func() bool { return strings.Contains(w.text(id), "sw-01#") })
				targets[i] = CompareTarget{Tab: id, Generation: tab.info().Generation, Guarded: tab.info().Guarded(), Commands: command + "\nshow running-config"}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if text, err := CompareSessions(ctx, a, targets, nil); err == nil || text[0] != nil || text[1] != nil || !strings.Contains(err.Error(), "input requested") {
				t.Fatal("missed interactive question", err)
			}
			if _, err := CompareSessions(ctx, a, targets, nil); err == nil {
				t.Fatal("accepted a login question")
			}
			for _, dest := range targets {
				if s := w.text(dest.Tab); strings.Contains(s, "show running-config") || strings.Contains(s, "#\r\n") {
					t.Fatal("probed or sent next command", s)
				}
			}
		})
	}
}
