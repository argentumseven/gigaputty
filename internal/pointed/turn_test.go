package pointed

import (
	"fmt"
	"testing"
)

func TestBecame(t *testing.T) {
	for command, want := range map[string]string{
		"su": "{su root false}", "su -": "{su root true}", "su -l": "{su root true}", "su --login": "{su root true}", "su - root": "{su root true}", "su root": "{su root false}", "su -s /bin/bash -": "{su root true}",
		"/bin/su -": "{su root true}", "LANG=C su -": "{su root true}", "cd /tmp && su -": "{su root true}", "exec su -": "{su root true}", "su - ;": "{su root true}", "su -; exit": "{ root false}",
		"sudo -i": "{sudo root true}", "sudo -s": "{sudo root false}", "sudo bash": "{sudo root false}", "sudo -E bash -l": "{sudo root false}", "sudo su": "{sudo su root false}", "sudo su -": "{sudo su root true}", "sudo -S su -l": "{sudo su root true}",
		"sudo --login": "{sudo root true}", "sudo -iu root": "{sudo root true}", "sudo -u root -i": "{sudo root true}", "sudo -p hi -s": "{sudo root false}",
		"doas -s": "{doas root false}", "doas sh": "{doas root false}", "doas su -": "{doas root false}", "doas": "{doas root false}",
		"./admin": "{ root false}", "ssh root@localhost": "{ root false}", "": "{ root false}", "sudo": "{sudo root false}", "-": "{ root false}", "sudo -": "{sudo root false}",
	} {
		if got := fmt.Sprint(Became(command, "root")); got != want {
			t.Errorf("%q is %s, not %s", command, got, want)
		}
	}
}

func TestRowToolAndUser(t *testing.T) {
	const row = `8f3b2c1d4e5f   nginx   "x"   2 hours ago   Up 2 hours   80/tcp   web-1`
	for command, want := range map[string]string{
		"docker ps": "docker -", "dk": "docker -", "sudo docker ps": "sudo docker -", "sudo -E docker ps": "sudo docker -", "doas docker ps": "doas docker -", "/usr/bin/docker ps": "docker -",
		"sudo -u deploy podman ps": "sudo -u deploy podman -", "sudo -udeploy podman ps": "sudo -u deploy podman -", "sudo --user=deploy podman ps": "sudo -u deploy podman -", "sudo -u root docker ps": "sudo docker -",
		"cd x && sudo docker ps": "sudo docker -", "sudo true; docker ps": "docker -", "docker ps | grep web": "docker -", "watch docker ps": "docker -", "watch sudo docker ps": "sudo docker -",
		"su -c 'docker ps'": "docker {su root false}", "su - -c 'docker ps'": "docker {su root true}", "su - root -c 'docker ps'": "docker {su root true}", "su deploy -c 'podman ps'": "podman {su deploy false}",
		`sudo sh -c "docker ps"`: "docker {sudo root false}", "sudo -u deploy bash -c 'podman ps'": "podman {sudo deploy false}",
		// These are on another computer, or of another engine.
		"docker -H tcp://db1 ps": "", "docker --context db1 ps": "", "DOCKER_HOST=tcp://db1 docker ps": "", "CONTAINER_HOST=ssh://db1 podman ps": "",
	} {
		got := ""
		if x, ok := at(row, "nginx", command, true).Row(); ok {
			if got = x.Tool + " -"; x.As != nil {
				got = fmt.Sprint(x.Tool, " ", *x.As)
			}
		}
		if got != want {
			t.Errorf("%q is %q, not %q", command, got, want)
		}
	}
}
