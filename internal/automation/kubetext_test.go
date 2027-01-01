package automation

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func short(list []KubeThing) string {
	var out []string
	for _, x := range list {
		s := x.Kind + " " + x.Namespace + "/" + x.Name
		if x.State != "" {
			s += fmt.Sprintf(" %s %d %d", x.State, x.Ready, x.Restarts)
		}
		if len(x.Ports) > 0 {
			s += fmt.Sprint(" ", x.Ports)
		}
		if len(x.Hosts) > 0 {
			s += fmt.Sprint(" ", x.Hosts)
		}
		if x.Want > 0 && x.Kind != "pod" {
			s += fmt.Sprintf(" %d of %d", x.Ready, x.Want)
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

// Most of these lines were printed by kubectl 1.37.
func TestKubeLine(t *testing.T) {
	for _, tc := range []struct{ line, want, asked string }{ // asked = what it is when kubectl was seen to run, if that changes it
		{line: "web-79bdcc98f5-8s6gg      1/1     Running            0               3m46s", want: "pod /web-79bdcc98f5-8s6gg Running 1 0"},
		{line: "hungry-8844788d6-8zncg    1/2     CrashLoopBackOff   5 (2m21s ago)   4m", want: "pod /hungry-8844788d6-8zncg CrashLoopBackOff 1 5"},
		{line: "migrate-b676b5bc8-zc7lm   0/1     Init:0/1           0               4m", want: "pod /migrate-b676b5bc8-zc7lm Init:0/1 0 0"},
		{line: "data          db-0        2/2     Running            0             91s", want: "pod data/db-0 Running 2 0"},
		{line: "shop          pod/toobig  0/1     Pending            0             88s   <none>       <none>         <none>           <none>", want: "pod shop/toobig Pending 0 0"},
		{line: "web   ClusterIP   10.43.181.80   <none>        80/TCP   95s", want: "service /web [80]"},
		{line: "kube-system   service/kube-dns     ClusterIP   10.43.0.10     <none>        53/UDP,53/TCP,9153/TCP   103s   k8s-app=kube-dns", want: "service kube-system/kube-dns [53 9153]"},
		{line: "front  LoadBalancer  10.43.1.2  192.0.2.7,192.0.2.8  80:30080/TCP,443:30443/TCP  5d2h", want: "service /front [80 443]"},
		{line: "db    ClusterIP   None           <none>        5432/TCP   92s", want: "service /db [5432]"},
		{line: "node-1   Ready    control-plane   104s   v1.37.4+k3s1   172.17.0.2    <none>        K3s v1.37.4+k3s1   6.18 (amd64)   containerd://2.3.8", want: "node /node-1 Ready 0 0"},
		{line: "node-2   NotReady,SchedulingDisabled   <none>   5d2h   v1.37.4", want: "node /node-2 NotReady,SchedulingDisabled 0 0"},
		{line: "shop          deployment.apps/web                      2/2     2            2           95s    nginx   docker.io/library/nginx:alpine   app=web", want: "deployment shop/web 2 of 2"},
		{line: "web       2/2     2            2           4m44s", asked: "deployment /web 2 of 2"},
		{line: "db    1/2     92s", asked: "statefulset /db 1 of 2"},
		{line: "data   db    2/2     92s   main,sidecar   busybox:stable,busybox:stable", asked: "statefulset data/db 2 of 2"},
		{line: "once   1/1   4s   92s", want: ""}, // a job
		{line: "data        daemonset.apps/agent   3         3         1       3            1           <none>          92s", want: "daemonset data/agent 1 of 3"},
		{line: "db-login   Opaque   3      14s", want: "secret /db-login"},
		{line: "shop   secret/web-tls   kubernetes.io/tls   2   40d", want: "secret shop/web-tls"},
		{line: "empty   Opaque   0      14s", want: ""},
		{line: "node.k3s   k3s.cattle.io/node-password   1      24m", asked: "secret /node.k3s"},
		{line: "shop        web    <none>   shop.example.com             80, 443   14s", want: "ingress shop/web [https://shop.example.com]"},
		{line: "web    nginx   a.example.com,*.example.com,localhost + 1 more...   192.0.2.1   80   14s", want: "ingress /web [http://a.example.com]"},
		{line: "db-0                   3m           12Mi", asked: "pod /db-0"},
		{line: "web-79bdcc98f5-8s6gg   1m   5Mi", want: "pod /web-79bdcc98f5-8s6gg"},
		{line: "90s         Normal    Created             pod/web-79bdcc98f5-8s6gg       Container created", want: "pod /web-79bdcc98f5-8s6gg"},
		{line: "91s         Normal    SuccessfulCreate    replicaset/web-79bdcc98f5      Created pod: web-79bdcc98f5-5zvng", want: "pod /web-79bdcc98f5-5zvng"},
		{line: "91s         Normal    ScalingReplicaSet   deployment/web                 Scaled up replica set web-79bdcc98f5 from 0 to 2", asked: "deployment /web"},
		{line: "3m Warning BackOff pod/db-0 Back-off restarting failed container", asked: "pod /db-0"},
		{line: "[pod/web-79bdcc98f5-5zvng/nginx] GET / 200", want: "pod /web-79bdcc98f5-5zvng"},
		{line: "deployment.apps/web restarted", want: "deployment /web"},
		{line: "── web-79bdcc98f5-5zvng started", want: "pod /web-79bdcc98f5-5zvng"},
		{line: "error in pod web-79bdcc98f5-5zvng.", want: "pod /web-79bdcc98f5-5zvng"},
	} {
		want := tc.want
		if got := short(KubeLine(tc.line, false, -1, 0)); got != want {
			t.Errorf("%s\n is %q, not %q", tc.line, got, want)
		}
		if tc.asked != "" {
			want = tc.asked
		}
		if got := short(KubeLine(tc.line, true, -1, 0)); got != want {
			t.Errorf("%s\n of kubectl is %q, not %q", tc.line, got, want)
		}
	}
}

// A menu that offers this for anything else would only be in the way.
func TestKubeLineLeavesOthersAlone(t *testing.T) {
	for _, line := range []string{
		"NAME                      READY   STATUS       RESTARTS        AGE",
		"drwxr-xr-x  2 root root   4096 Jan  1 14:11 shots2",
		"/dev/sda1        40G   12G   26G  32% /",
		"CONTAINER ID   IMAGE     COMMAND   CREATED         STATUS         PORTS     NAMES",
		"8f3b2c1d4e5f   nginx     \"/dock…\"  2 hours ago     Up 2 hours     80/tcp    web-1",
		"Filesystem      Size  Used Avail Use% Mounted on",
		"   Active: active (running) since Fri 2027-01-01 10:00:00 UTC; 5min ago",
		"curl http://example.com/service/web and /etc/service/web",
		"deployment/web", "service/web", "pod/db-0", // also folders
		"GigabitEthernet1/0/1   10.0.0.1  YES NVRAM  up   up",
		"Gi1/0/1  desk 12  connected  10  a-full a-1000 10/100/1000BaseTX",
		"commit 5f2d1c9b7f6a4c3e2d1b0a9f8e7d6c5b4a392817",
		"6ba7b810-9dad-11d1-80b4-00c04fd430c8",
		"pytest 2/2 5s", "1/1 done in 5m",
		"", "   ", "-", "pod/", "/pod/", "a/b/c",
	} {
		if got := KubeLine(line, false, 0, 1); len(got) != 0 {
			t.Errorf("%q is taken for %s", line, short(got))
		}
	}
}

func TestKubeLineChoosesWhatIsMeant(t *testing.T) {
	const line = "moved from web-79bdcc98f5-5zvng to web-79bdcc98f5-8s6gg now"
	for _, tc := range []struct {
		from, to int
		want     string
	}{{0, 1, ""}, {15, 16, "pod /web-79bdcc98f5-5zvng"}, {40, 41, "pod /web-79bdcc98f5-8s6gg"}, {20, 45, "pod /web-79bdcc98f5-5zvng, pod /web-79bdcc98f5-8s6gg"}} {
		if got := short(KubeLine(line, false, tc.from, tc.to)); got != tc.want {
			t.Errorf("%d to %d is %q", tc.from, tc.to, got)
		}
	}
}

func TestReadKubeCommand(t *testing.T) {
	for line, want := range map[string]KubeAsked{
		"admin@node-1:~$ kubectl get pods":                                           {Asked: true, Tool: "kubectl"},
		"[admin@node-1 ~]$ kubectl get pods -n shop | grep -n web":                   {Asked: true, Tool: "kubectl", Namespace: "shop"},
		"root@node-1:~# sudo k3s kubectl -nshop get po":                              {Asked: true, Tool: "sudo k3s kubectl", Namespace: "shop"},
		"$ cd /srv && /usr/local/bin/kubectl --namespace=shop --context lab get svc": {Asked: true, Tool: "kubectl", Namespace: "shop", Context: "lab"},
		"$ k get po -A": {Asked: true, All: true},
		"$ watch -n 2 kubectl get pods --namespace data":      {Asked: true, Tool: "kubectl", Namespace: "data"},
		`PS C:\Users\me> kubectl.exe get pods`:                {Asked: true, Tool: "kubectl"},
		"$ oc get pods":                                       {Asked: true, Tool: "oc"},
		"$ kubectl exec web -- ls -n other":                   {Asked: true, Tool: "kubectl"},
		"$ kubectl --kubeconfig=/tmp/x get pods":              {Asked: true, Tool: "kubectl", Other: true},
		"$ KUBECONFIG=/tmp/x kubectl get pods":                {Asked: true, Tool: "kubectl", Other: true},
		"$ kubectl get pods -n --kubeconfig=/tmp/x":           {Asked: true, Tool: "kubectl"},
		"$ kubectl get pods --context=--kubeconfig=/tmp/x -n": {Asked: true, Tool: "kubectl"},
		"$ ls kubectl-plugins":                                {}, "$ ps | grep kube": {}, "": {},
	} {
		got := ReadKubeCommand(line)
		if got != want {
			t.Errorf("%s\n is %+v", line, got)
		}
	}
}

func TestKubeFind(t *testing.T) {
	row := func(kind, space, name, selector string) string {
		return kind + "\t" + space + "\t" + name + "\tc,\t" + selector + "\t\t\t\n"
	}
	f := &kubeFake{reply: func(c string) (string, string, int) {
		switch {
		case strings.Contains(c, "current-context"):
			return "lab\n", "", 0
		case strings.Contains(c, "pods --field-selector=metadata.name=db-0") && strings.HasSuffix(c, " -A"):
			return row("Pod", "data", "db-0", "") + row("Pod", "test", "db-0", ""), "", 0
		case strings.Contains(c, "deployments --field-selector=metadata.name=web") && (strings.HasSuffix(c, " -A") || strings.HasSuffix(c, "-n shop")):
			return row("Deployment", "shop", "web", "app=web,"), "", 0
		case strings.Contains(c, "-A") && strings.Contains(c, "=mine"):
			return "", "pods is forbidden", 1
		case strings.Contains(c, "=mine"):
			return row("Pod", "home", "mine", ""), "", 0
		}
		return "", "", 0
	}}
	for _, tc := range []struct {
		asked      KubeAsked
		x          KubeThing
		want, fail string
	}{
		{x: KubeThing{Kind: "deployment", Name: "web"}, want: "{shop deployment/web web app=web}"},
		{x: KubeThing{Kind: "deployment", Name: "web", Namespace: "shop"}, want: "{shop deployment/web web app=web}"},
		{asked: KubeAsked{Tool: "kubectl"}, x: KubeThing{Kind: "deployment", Name: "web"}, want: "{shop deployment/web web app=web}"},
		{x: KubeThing{Kind: "deployment", Name: "web", Namespace: "other"}, fail: "has no deployment web now (context lab)"},
		{x: KubeThing{Kind: "pod", Name: "db-0"}, fail: "in data and test"},
		{x: KubeThing{Kind: "pod", Name: "mine"}, want: "{home pod/mine mine }"},
		{x: KubeThing{Kind: "pod", Name: "gone"}, fail: "has no pod gone"},
		{x: KubeThing{Kind: "pod", Name: "--all"}, fail: "no name"},
	} {
		got, err := (&Kube{Run: f}).Find(t.Context(), tc.asked, tc.x)
		switch {
		case tc.fail != "" && (err == nil || !strings.Contains(err.Error(), tc.fail)):
			t.Errorf("%+v: %v, %v", tc.x, got, err)
		case tc.fail == "" && (err != nil || fmt.Sprint(*got) != tc.want):
			t.Errorf("%+v: %v, %v", tc.x, got, err)
		}
	}
	// What was typed first looks where that looked.
	f.asked = nil
	(&Kube{Run: f}).Find(t.Context(), KubeAsked{Tool: "kubectl", Context: "prod"}, KubeThing{Kind: "pod", Name: "gone"})
	if len(f.asked) != 2 || !strings.HasPrefix(f.asked[0], "kubectl --context=prod get pods") || strings.Contains(f.asked[0], "-A") || !strings.HasSuffix(f.asked[1], "-A") {
		t.Errorf("asked %q", f.asked)
	}
}

func FuzzKubeText(f *testing.F) {
	f.Add("shop   pod/web-79bdcc98f5-8s6gg   1/1   Running   0   5m", 3, 9)
	f.Add("$ sudo kubectl -n shop --context=x get pods | grep y", 0, 0)
	f.Fuzz(func(t *testing.T, line string, from, to int) {
		for _, x := range KubeLine(line, true, from, to) {
			if !KubeSafe(x.Name) || x.Namespace != "" && !KubeSafe(x.Namespace) || !slices.Contains([]string{"pod", "deployment", "statefulset", "daemonset", "service", "node", "secret", "ingress"}, x.Kind) {
				t.Errorf("%q gives %+v", line, x)
			}
		}
		x := ReadKubeCommand(line)
		if x.Namespace != "" && !KubeSafe(x.Namespace) || strings.HasPrefix(x.Context, "-") || x.Tool != "" && !slices.Contains(KubeTools, x.Tool) {
			t.Errorf("%q gives %+v", line, x)
		}
	})
}
