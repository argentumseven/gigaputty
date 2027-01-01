package automation

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"text/template"
)

// kubeFake answers like the programs would and notes what was asked.
type kubeFake struct {
	asked []string
	reply func(command string) (out, errs string, code int)
}

func (f *kubeFake) Run(_ context.Context, _ string, _, args []string, out, errs io.Writer) error {
	command := strings.Join(args, " ")
	f.asked = append(f.asked, command)
	o, e, code := f.reply(command)
	io.WriteString(out, o)
	io.WriteString(errs, e)
	if code != 0 {
		return &ExitError{Program: args[0], Code: code}
	}
	return nil
}
func (*kubeFake) Files(context.Context, string, ...string) ([]File, error) { return nil, nil }
func (*kubeFake) Remove(context.Context, string, string) error             { return nil }
func (*kubeFake) Folder(context.Context, string, string) error             { return nil }
func (*kubeFake) Where() string                                            { return "a server" }

// This is what a cluster of k3s 1.37 printed, with some lines added.
const kubeAnswer = "Deployment\tshop\tweb\tnginx,\tapp=web,\t\t\tteam=store,\n" +
	"StatefulSet\tdata\tdb\tmain,sidecar,\tapp=db,\t\t\ttier=storage,\n" +
	"DaemonSet\tdata\tagent\tagent,\tapp=agent,\t\t\t\n" +
	"Pod\tshop\tweb-79bdcc98f5-bvcg7\tnginx,\t\tRunning\tReplicaSet/web-79bdcc98f5\tapp=web,\n" +
	"Pod\tshop\trollout-5d8f-x2k4q\tapp,\t\tRunning\tReplicaSet/rollout-5d8f\tapp=rollout,\n" +
	"Pod\tdata\tdb-0\tmain,sidecar,\t\tRunning\tStatefulSet/db\tapp=db,\n" +
	"Pod\tdata\tkafka-0\tkafka,\t\tRunning\tStrimziPodSet/kafka\t\n" +
	"Pod\tdata\tonce-zxddp\tonce,\t\tRunning\tJob/once\t\n" +
	"Pod\tshop\tcrasher\tc,\t\tRunning\t\t\n" +
	"Pod\tshop\tdone\tc,\t\tSucceeded\t\t\n" +
	"Pod\tshop\t--kubeconfig=x\tc,\t\tRunning\t\t\n"

func TestKubeHosts(t *testing.T) {
	f := &kubeFake{reply: func(c string) (string, string, int) {
		if strings.Contains(c, "current-context") {
			return "lab\n", "", 0
		}
		return kubeAnswer, "", 0
	}}
	k := &Kube{Run: f}
	all, err := k.Hosts(t.Context(), func(h *Host) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range all {
		got = append(got, h.Below+" "+h.Addr["workload"]+" "+strings.Join(h.Attrs["container"], "+")+" "+h.Addr["selector"])
	}
	want := []string{"shop deployment/web nginx app=web", "data statefulset/db main+sidecar app=db", "data daemonset/agent agent app=agent", "shop pod/rollout-5d8f-x2k4q app ", "data pod/kafka-0 kafka ", "shop pod/crasher c "}
	if !slices.Equal(got, want) {
		t.Errorf("found\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Someone who switches to another cluster in a terminal must not move this.
	if k.Context != "lab" || !strings.HasPrefix(f.asked[1], "kubectl --context=lab get ") {
		t.Errorf("not tied to the cluster: %q", f.asked)
	}
	some, _ := ParseFilter("namespace=data, kind!=pod, label=tier=storage")
	if list, _ := k.Hosts(t.Context(), some.Match); len(list) != 1 || list[0].Name != "db" {
		t.Errorf("the filter finds %v", list)
	}
	k = &Kube{Run: f, Context: "lab", Namespaces: []string{"shop", "--all"}}
	if _, err := k.Hosts(t.Context(), some.Match); err == nil {
		t.Error("an option is taken for a namespace")
	}
}

// A list with a part missing would remove sessions.
func TestKubeHostsAllOrNothing(t *testing.T) {
	f := &kubeFake{reply: func(c string) (string, string, int) {
		return kubeAnswer, `Error from server (Forbidden): pods is forbidden: User "x" cannot list resource "pods" in API group "" at the cluster scope`, 1
	}}
	list, err := (&Kube{Run: f, Context: "lab"}).Hosts(t.Context(), func(*Host) bool { return true })
	if list != nil || err == nil || !strings.Contains(err.Error(), "Enter those that it may use") {
		t.Errorf("%v, %v", list, err)
	}
}

func TestKubeCommand(t *testing.T) {
	for _, tc := range []struct {
		tool, config, cluster string
		ask                   bool
		want                  string
	}{
		{"", "", "", true, "kubectl"},
		{"sudo k3s kubectl", "", "prod", false, "sudo|-n|k3s|kubectl|--context=prod"},
		{"sudo k3s kubectl", "", "prod", true, "sudo|k3s|kubectl|--context=prod"},
		{`"C:\Program Files\k\kubectl.exe"`, "~/.kube/lab", "a b", false, `C:\Program Files\k\kubectl.exe|--kubeconfig=.kube/lab|--context=a b`},
	} {
		if got := strings.Join(KubeCommand(tc.tool, tc.config, tc.cluster, tc.ask), "|"); got != tc.want {
			t.Errorf("%q: %s", tc.tool, got)
		}
	}
}

func TestKubePods(t *testing.T) {
	list := readPods("NAME                    READY   STATUS             RESTARTS      AGE\n" +
		"web-79bdcc98f5-bvcg7    1/1     Running            0             6m8s\n" +
		"web-79bdcc98f5-ftgzc    0/1     CrashLoopBackOff   12 (3m ago)   41m\n")
	if !slices.Equal(list, []Pod{{"web-79bdcc98f5-bvcg7", "1/1", "Running"}, {"web-79bdcc98f5-ftgzc", "0/1", "CrashLoopBackOff"}}) {
		t.Errorf("%+v", list)
	}
	if list := readPods(""); len(list) != 0 {
		t.Errorf("%+v", list)
	}
}

// Without a selector kubectl means every pod of the namespace.
func TestKubeNeverTakesOtherPods(t *testing.T) {
	f := &kubeFake{reply: func(string) (string, string, int) { return "", "", 0 }}
	k := &Kube{Run: f, Context: "lab"}
	for _, w := range []string{"deployment/web", "statefulset/db", "web", "deployment/--all"} {
		if _, err := k.Pods(t.Context(), "shop", w, ""); err == nil {
			t.Errorf("lists pods for %s", w)
		}
		if _, err := k.Crash(t.Context(), "shop", w, ""); err == nil {
			t.Errorf("looks for a crash in %s", w)
		}
	}
	if len(f.asked) != 0 {
		t.Errorf("asked %q", f.asked)
	}
	k.Pods(t.Context(), "shop", "pod/one", "")
	k.Pods(t.Context(), "shop", "deployment/web", "app=web,tier in (a,b)")
	if want := []string{"kubectl --context=lab get pods -n shop --field-selector=metadata.name=one", "kubectl --context=lab get pods -n shop --selector=app=web,tier in (a,b)"}; !slices.Equal(f.asked, want) {
		t.Errorf("asked %q", f.asked)
	}
}

// printed is what kubectl makes of an answer of a cluster.
func printed(t *testing.T, layout, answer string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(answer), &v); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := template.Must(template.New("").Parse(layout)).Execute(&b, v); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestKubeSelector(t *testing.T) {
	got := printed(t, kubeList, `{"items": [{"kind": "Deployment", "metadata": {"name": "web", "namespace": "shop"}, "spec": {
		"selector": {"matchLabels": {"app": "web"}, "matchExpressions": [{"key": "tier", "operator": "In", "values": ["a", "b"]},
			{"key": "zone", "operator": "NotIn", "values": ["x"]}, {"key": "own", "operator": "Exists"}, {"key": "old", "operator": "DoesNotExist"}]},
		"template": {"spec": {"containers": [{"name": "nginx"}]}}}}]}`)
	f := &kubeFake{reply: func(string) (string, string, int) { return got, "", 0 }}
	list, err := (&Kube{Run: f, Context: "lab"}).Hosts(t.Context(), func(*Host) bool { return true })
	if err != nil || len(list) != 1 || list[0].Addr["selector"] != "app=web,tier in (a,b),zone notin (x),own,!old" {
		t.Errorf("%+v, %v from %q", list, err, got)
	}
}

func TestKubeCrash(t *testing.T) {
	ended := func(code, at, why string) string {
		return `{"terminated": {"exitCode": ` + code + `, "finishedAt": "` + at + `", "reason": "` + why + `"}}`
	}
	pod := func(name string, containers ...string) string {
		return `{"metadata": {"name": "` + name + `"}, "status": {"containerStatuses": [` + strings.Join(containers, ",") + `]}}`
	}
	one := func(name, runs, state, before string) string {
		return `{"name": "` + name + `", "restartCount": ` + runs + `, "state": ` + state + `, "lastState": ` + before + `}`
	}
	const running = `{"running": {"startedAt": "2027-01-01T09:00:00Z"}}`
	for _, tc := range []struct {
		name, want, log string
		pods            []string
	}{
		{name: "nothing", pods: []string{pod("a", one("c", "0", running, "{}")), `{"metadata": {"name": "b"}, "status": {"phase": "Pending"}}`}},
		{name: "a job that is done", pods: []string{pod("a", one("c", "0", ended("0", "2027-01-01T10:00:00Z", "Completed"), "{}"))}},
		{name: "the latest of several", want: "b, container eater, ended with 137 (OOMKilled) at 2027-01-01 10:05:00 UTC. It was started again 4 times.", log: "logs --tail=5000 -n shop b -c eater --previous", pods: []string{
			pod("a", one("eater", "1", running, ended("1", "2027-01-01T10:00:00Z", "Error"))),
			pod("b", one("side", "0", running, "{}"), one("eater", "4", `{"waiting": {"reason": "CrashLoopBackOff"}}`, ended("137", "2027-01-01T10:05:00Z", "OOMKilled")))}},
		{name: "one that did not start again yet", want: "a, container c, ended with 2 (Error) at 2027-01-01 10:09:00 UTC. It was started again once.", log: "logs --tail=5000 -n shop a -c c",
			pods: []string{pod("a", one("c", "1", ended("2", "2027-01-01T10:09:00Z", "Error"), ended("1", "2027-01-01T10:08:00Z", "Error")))}},
		{name: "one without a time", want: "a, container c, ended with 255.", log: "logs --tail=5000 -n shop a -c c",
			pods: []string{pod("a", one("c", "0", `{"terminated": {"exitCode": 255, "finishedAt": null}}`, "{}"))}},
		{name: "before the start", want: "a, container schema, ended with 7 (Error) at 2027-01-01 10:00:00 UTC. It was started again 2 times.", log: "logs --tail=5000 -n shop a -c schema --previous",
			pods: []string{`{"metadata": {"name": "a"}, "status": {"initContainerStatuses": [` + one("schema", "2", `{"waiting": {}}`, ended("7", "2027-01-01T10:00:00Z", "Error")) + `], "containerStatuses": [` + one("c", "0", `{"waiting": {"reason": "PodInitializing"}}`, "{}") + `]}}`}},
	} {
		f := &kubeFake{reply: func(string) (string, string, int) {
			return printed(t, kubeCrash, `{"items": [`+strings.Join(tc.pods, ",")+`]}`), "", 0
		}}
		c, err := (&Kube{Run: f, Context: "lab"}).Crash(t.Context(), "shop", "deployment/web", "app=web")
		switch {
		case err != nil:
			t.Error(tc.name, err)
		case c == nil && tc.want != "" || c != nil && (c.String() != tc.want || strings.Join(c.Log("shop"), " ") != tc.log):
			t.Errorf("%s: %v", tc.name, c)
		}
	}
}

func TestKubeServices(t *testing.T) {
	f := &kubeFake{reply: func(string) (string, string, int) {
		return "cache\t10.43.1.9\t6379/TCP/,\tapp=cache,\nweb\t10.43.95.215\t53/UDP/dns,80/TCP/http,\tapp=web,\ndb\tNone\t5432/TCP/,\tapp=db,\nout\t<no value>\t\t\n", "", 0
	}}
	list, err := (&Kube{Run: f}).Services(t.Context(), "shop", "app=web,team=store")
	if err != nil || len(list) != 3 || list[0].Name != "web" || !list[0].Fits || list[0].Ports[0] != (ServicePort{80, "http"}) || list[2].Name != "db" || list[2].IP != "" {
		t.Errorf("%+v, %v", list, err)
	}
}
