package automation

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestExactInventoryTargets(t *testing.T) {
	hosts := []Known{{"sw1", "10.0.0.1"}, {"sw2", "10.0.0.2"}}
	for _, name := range []string{"region", "unknown", "sw1"} {
		if _, err := resolveTargets([]string{name}, hosts, map[string]bool{"region": true, "sw1": true}); err == nil {
			t.Error("accepted", name)
		}
	}
	for _, arg := range []string{"all", "ungrouped", "sw1 ", "group*", "sw1,sw2"} {
		if _, err := (&Launch{Hosts: []string{arg}}).limit(); err == nil {
			t.Error(arg)
		}
	}
	names := []string{"sw1", "sw2"}
	for _, list := range []string{"", "hosts (2):\nsw1", "hosts (3):\nsw1\nsw2\nother", "hosts (2):\nsw1\nother", "hosts (1):\nsw1"} {
		if verifyHostList([]byte(list), names) == nil {
			t.Errorf("accepted %q", list)
		}
	}
	if err := verifyHostList([]byte("play #1\n hosts (1):\n sw2\nplay #2\n hosts (2):\n sw1\n sw2"), names); err != nil {
		t.Fatal(err)
	}
}

func TestAWXScopeBeforeLaunch(t *testing.T) {
	for _, test := range []struct{ name, path, response string }{
		{"no inventory", "inventories/3/hosts/", "{\"results\":[]}"},
		{"group collision", "inventories/3/groups/", "{\"results\":[{\"name\":\"core-sw-01\"}]}"},
		{"missing groups", "inventories/3/groups/", "{}"},
		{"empty password name", "job_templates/7/launch/", "{\"passwords_needed_to_start\":[\"\"]}"},
	} {
		t.Run(test.name, func(t *testing.T) {
			routes := awxRoutes(true)
			routes["GET /api/v2/"+test.path] = text(test.response)
			f := serve(t, "", routes)
			in := Launch{Template: "7", Hosts: []string{"core-sw-01"}, Answers: map[string]string{"servers": "x", "ssh_password": "pw"}}
			if _, err := NewAWX(client(t, f), "", "tok").Launch(t.Context(), in, new(log).watch()); err == nil || f.called("POST") != 0 {
				t.Fatal(err, f.calls)
			}
		})
	}
}

func TestAWXCancelVerification(t *testing.T) {
	for _, tc := range []struct {
		name, status, want string
		refused            bool
	}{
		{"confirmed", "canceled", "cancellation confirmed", false},
		{"still running", "running", "requested but unconfirmed", false},
		{"already finished", "successful", "ended with status successful", false},
		{"refused", "running", "cancellation failed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			routes := awxRoutes(true)
			routes["POST /api/v2/job_templates/7/launch/"] = text("{\"job\":4821,\"limit\":\"other\",\"job_type\":\"check\"}")
			routes["GET /api/v2/jobs/4821/"] = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
				json.NewEncoder(w).Encode(map[string]string{"status": tc.status})
			}
			if tc.refused {
				routes["POST /api/v2/jobs/4821/cancel/"] = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { w.WriteHeader(http.StatusForbidden) }
			}
			f := serve(t, "", routes)
			a := NewAWX(client(t, f), "", "tok")
			a.every = time.Millisecond
			in := Launch{Template: "7", Hosts: []string{"core-sw-01"}, DryRun: true, Answers: map[string]string{"servers": "x", "ssh_password": "pw"}}
			res, err := a.Launch(t.Context(), in, new(log).watch())
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "4821") || (res.State == "stopped") != (tc.status == "canceled") {
				t.Fatalf("%v %v", res, err)
			}
		})
	}
}
