package automation

import (
	"errors"
	"strings"
	"testing"
)

func TestKubeHelp(t *testing.T) {
	for text, want := range map[string]string{
		"bash: line 1: sudo: command not found":     "sign in as root",
		"sh: 1: sudo: not found":                    "sign in as root",
		"ops is not in the sudoers file.":           "sudo does not allow",
		"sudo: a password is required":              "without one",
		"error: open admin.conf: permission denied": "a kubeconfig of its own",
	} {
		if err := kubeHelp(&ExitError{"sudo kubectl", 1, text}); !strings.Contains(err.Error(), text) || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gives %q", text, err)
		}
	}
	if err := errors.New("sudo: not found"); kubeHelp(err) != err {
		t.Error("an error of another kind has changed")
	}
}
