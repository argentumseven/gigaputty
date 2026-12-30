package app

import (
	"os/exec"
	"strings"
	"testing"
)

// A tool may leave a program running. That is no failure of the tool.
func TestRunnerLeavesProgram(t *testing.T) {
	t.Parallel()
	bin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	var out, errs strings.Builder
	c := exec.Command(bin, "-c", "import subprocess, sys; subprocess.Popen([sys.executable, '-c', 'import time; time.sleep(13)']); print('done')")
	if err := start(c, &out, &errs); err != nil || strings.TrimSpace(out.String()) != "done" || !strings.Contains(errs.String(), "may be missing") {
		t.Error(err, out.String(), errs.String())
	}
}
