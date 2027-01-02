package automation

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKubeHelp(t *testing.T) {
	for text, want := range map[string]string{
		"bash: line 1: sudo: command not found": "sign in as root",
		"sh: 1: sudo: not found":                "sign in as root",
		"ops is not in the sudoers file.":       "sudo does not allow",
		"Sorry, user ops is not allowed to execute '/usr/bin/kubectl get pods' as root on web.": "sudo does not allow",
		"sudo: I'm sorry ops. I'm afraid I can't do that":                                       "sudo does not allow",
		"The connection to the server localhost:8080 was refused":                               "knows no cluster",
		"sudo: a password is required":                                                          "without one",
		"sudo: interactive authentication is required":                                          "without one",
		"error: open admin.conf: permission denied":                                             "a kubeconfig of its own",
	} {
		if err := kubeHelp(&ExitError{"sudo kubectl", 1, text}); !KubeClosed(err) || !strings.Contains(err.Error(), text) || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gives %q", text, err)
		}
	}
	for _, text := range []string{"Error from server (Forbidden): pods is forbidden: User \"viewer\" cannot list resource \"pods\" in API group \"\" at the cluster scope", "Unable to connect to the server: dial tcp 10.0.0.1:6443: i/o timeout"} {
		if err := kubeHelp(&ExitError{"kubectl", 1, text}); KubeClosed(err) {
			t.Errorf("%q is taken for a missing access", err)
		}
	}
	if !KubeClosed(&ExitError{"sudo", 127, "env: 'sudo': No such file or directory"}) {
		t.Error("a server without sudo")
	}
	if err := errors.New("sudo: not found"); kubeHelp(err) != err {
		t.Error("an error of another kind has changed")
	}
}

// What only a terminal reads tells which cluster kubectl asks there.
func TestKubeOwnConfig(t *testing.T) {
	for said, want := range map[string]string{
		"Welcome\n\n==/home/ops/.kube/lab==\n": "/home/ops/.kube/lab",
		"==/home/o p/.kube/lab==\r\n":          "/home/o p/.kube/lab",
		"====\n":                               "",
		"==/a:/b==\n":                          "",
		"==--token==\n":                        "",
		"command not found\n":                  "",
	} {
		got := ""
		if m := ownConfig.FindStringSubmatch(said); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q is read as %q", said, got)
		}
		if runtime.GOOS == "windows" { // the shell is always that of a server
			continue
		}
		shell := filepath.Join(t.TempDir(), "shell")
		os.WriteFile(shell+".out", []byte(said), 0o600)
		os.WriteFile(shell, []byte("#!/bin/sh\n[ \"$1\" = -ic ] && cat \"$0.out\"\n"), 0o700)
		t.Setenv("SHELL", shell)
		if got := (&Kube{Run: here(t, nil)}).OwnConfig(t.Context()); got != want {
			t.Errorf("%q gives %q", said, got)
		}
	}
}
