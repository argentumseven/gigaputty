package automation

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// told answers with the first of the pairs whose key is in the command.
func told(pairs ...string) *kubeFake {
	return &kubeFake{reply: func(c string) (string, string, int) {
		for i := 0; i < len(pairs); i += 2 {
			if strings.Contains(c, pairs[i]) {
				return pairs[i+1], "", 0
			}
		}
		return "", "nothing known of " + c, 1
	}}
}

func TestKubeWhy(t *testing.T) {
	said := func(list []Trouble) string {
		var out []string
		for _, t := range list {
			s := strings.Join(t.Pods, "+") + ":"
			for _, r := range t.Reasons {
				s += " [" + r.Title + "] " + r.Text
			}
			out = append(out, s)
		}
		return strings.Join(out, "\n")
	}
	for name, tc := range map[string]struct {
		workload, pods, events, state, want string
	}{
		"well":           {"deployment/web", `pod|web-1|Running|0|""|""`, "", "", ""},
		"done":           {"pod/job", `pod|job|Succeeded|0|""|""`, "", "", ""},
		"no room":        {"pod/big", "pod|big|Pending|0|\"\"|\"\"\nwaiting||0|0|\"Unschedulable\"|\"0/3 nodes are available\"", `big|2027-01-01T10:00:00Z|||"FailedScheduling"|"0/3 nodes are available"`, "", "big: [Unschedulable] 0/3 nodes are available"},
		"the same twice": {"deployment/web", "pod|web-1|Pending|0|\"\"|\"\"\nwaiting|c|0|0|\"ImagePullBackOff\"|\"Back-off pulling image \\\"x\\\"\"\npod|web-2|Pending|0|\"\"|\"\"\nwaiting|c|0|0|\"ImagePullBackOff\"|\"Back-off pulling image \\\"x\\\"\"", "", "", `web-1+web-2: [Container c: ImagePullBackOff] Back-off pulling image "x"`},
		"not ready yet":  {"pod/a", `pod|a|Running|0|""|""`, "a|2027-01-01T10:00:00Z|||\"Unhealthy\"|\"old\"\na|2027-01-01T11:00:00Z|||\"Unhealthy\"|\"Readiness probe failed\"\nb|2027-01-01T11:00:00Z|||\"Unhealthy\"|\"of another\"", "", "a: [Unhealthy] Readiness probe failed"},
		"starting":       {"pod/a", "pod|a|Pending|0|\"\"|\"\"\nwaiting|c|0|0|\"ContainerCreating\"|\"\"", "", "", "a: [It is being prepared] The cluster reports no trouble so far."},
		"evicted":        {"pod/a", `pod|a|Failed|0|"Evicted"|"The node was low on resource: memory."`, "", "", "a: [Evicted] The node was low on resource: memory."},
		"none made":      {"deployment/web", "", `web|2027-01-01T10:00:00Z|||"x"|"y"`, `ReplicaFailure|True|2|0|"FailedCreate"|"exceeded quota"`, ": [x] y [FailedCreate] exceeded quota"},
		"none wanted":    {"deployment/web", "", "", `Available|True|0|0|"a"|"b"`, ": [It is scaled to 0] "},
		"colors":         {"pod/a", "pod|a|Pending|0|\"\"|\"\"\nwaiting|c|0|0|\"Bad\"|\"\\x1b[31mred\\x1b[0m\\x1b]0;t\\a\\nnext\"", "", "", "a: [Container c: Bad] red\nnext"},
	} {
		f := told("get events", tc.events, "{{range .items}}pod|", tc.pods, "status.conditions", tc.state)
		list, err := (&Kube{Run: f, Context: "lab"}).Why(t.Context(), "shop", tc.workload, "app=web")
		if got := said(list); err != nil || got != tc.want {
			t.Errorf("%s: %q, %v\nnot %q", name, got, err, tc.want)
		}
	}
	// Without the right to see events the rest is told all the same.
	f := told("{{range .items}}pod|", "pod|a|Pending|0|\"\"|\"\"\nwaiting|c|0|0|\"Bad\"|\"b\"")
	if list, err := (&Kube{Run: f, Context: "lab"}).Why(t.Context(), "shop", "pod/a", ""); err != nil || said(list) != "a: [Container c: Bad] b" {
		t.Error(said(list), err)
	}
	if _, err := (&Kube{Run: f, Context: "lab"}).Why(t.Context(), "shop", "pod/--all", ""); err == nil {
		t.Error("an option is taken for a pod")
	}
}

func TestPodTemplate(t *testing.T) {
	const pod = `      metadata:
        creationTimestamp: null
        labels:
          app: web
          pod-template-hash: 59f6fc96b8
      spec:
        containers:
        - args:
          - |
            line one

            template: not this
          image: nginx
`
	want := "metadata:\n  labels:\n    app: web\nspec:\n  containers:\n  - args:\n    - |\n      line one\n\n      template: not this\n    image: nginx\n"
	set := "apiVersion: apps/v1\nkind: ReplicaSet\nspec:\n  replicas: 2\n  template:\n" + strings.ReplaceAll("\n"+pod, "\n  ", "\n")[1:] + "status:\n  template:\n    x: y\n"
	if got := podTemplate(set); got != want {
		t.Errorf("of a replicaset\n%s\nnot\n%s", got, want)
	}
	revision := "data:\n  spec:\n    template:\n      $patch: replace\n" + pod + "kind: ControllerRevision\n"
	if got := podTemplate(revision); got != want {
		t.Errorf("of a revision\n%s\nnot\n%s", got, want)
	}
	if got := podTemplate("kind: List\nitems: []\n"); got != "" {
		t.Errorf("of nothing %q", got)
	}
}

func TestKubeSecrets(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	f := told("get secret db", "password|"+b64([]byte("p@ss|w0rd\n"))+"\nblob|"+b64([]byte{0, 1, 2})+"\nbroken|%%%\n\x1b[31mx|"+b64([]byte("y"))+"\n", "get secret empty", "")
	k := &Kube{Run: f, Context: "lab"}
	list, err := k.Secrets(t.Context(), "shop", "db")
	if err != nil || len(list) != 2 || list[0] != (Secret{"password", "p@ss|w0rd\n", 10, true}) || list[1] != (Secret{"blob", "", 3, false}) {
		t.Errorf("%+v, %v", list, err)
	}
	for _, c := range f.asked {
		if strings.Contains(c, "p@ss") {
			t.Errorf("a value is on a command line: %s", c)
		}
	}
	if _, err := k.Secrets(t.Context(), "shop", "empty"); err == nil {
		t.Error("an empty one has no error")
	}
	if _, err := k.Secrets(t.Context(), "shop", "-A"); err == nil {
		t.Error("an option is taken for a secret")
	}
}

func TestKubeVersions(t *testing.T) {
	if _, err := (&Kube{Run: told("get", ""), Context: "lab"}).Versions(t.Context(), "shop", "deployment/web", "app=web"); !errors.Is(err, ErrOneVersion) {
		t.Error(err)
	}
	if _, err := (&Kube{Run: told("get", ""), Context: "lab"}).Versions(t.Context(), "shop", "pod/web", ""); err == nil {
		t.Error("a pod has no versions")
	}
}

func TestKubeContainer(t *testing.T) {
	for answer, want := range map[string]string{"|app": "app", "main|app": "main", "": "", "|--x": ""} {
		if got, err := (&Kube{Run: told("get pod", answer), Context: "lab"}).Container(t.Context(), "shop", "web"); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", answer, got, err)
		}
	}
}
