package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/argentumseven/gigaputty/internal/disk"
)

// A marker contains only the location of one locally owned, random plan.
// Never run a tool or contact an SSH host while recovering from a crash.
var planName = regexp.MustCompile(`^plan-[A-Z2-7]{26}$`)

func (a *App) trackPlan(dir string) func(string, bool) error {
	return func(file string, pending bool) error {
		base := filepath.Base(file)
		if !planName.MatchString(base) {
			return errors.New("invalid plan filename")
		}
		marker := filepath.Join(a.store.Dir, "pending-plans", base)
		if !pending {
			err := os.Remove(marker)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		full, err := filepath.Abs(filepath.Join(localDir(dir), filepath.FromSlash(file)))
		if err != nil {
			return err
		}
		if err := planDirectory(full); err != nil {
			return err
		}
		return disk.Write(marker, []byte(fmt.Sprintf("pid=%d\n%s", os.Getpid(), full)))
	}
}

// Do not follow a replacement .terraform or gigaputty symlink on recovery.
func planDirectory(file string) error {
	dir := filepath.Dir(file)
	for _, p := range []string{filepath.Dir(dir), dir} {
		st, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return errors.New("plan location is not a directory")
		}
	}
	return nil
}

// Be conservative on access errors and PID reuse. Another running instance
// can legitimately have a pending plan in the same configuration directory.
func planOwnerLive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return errors.Is(err, os.ErrPermission)
	}
	defer p.Release()
	if runtime.GOOS == "windows" {
		return true
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH)
}

func (a *App) recoverPlans() {
	dir := filepath.Join(a.store.Dir, "pending-plans")
	list, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var problem error
	for _, entry := range list {
		name := entry.Name()
		if !entry.Type().IsRegular() || !planName.MatchString(name) {
			continue
		}
		marker := filepath.Join(dir, name)
		data, e := os.ReadFile(marker)
		if e == nil {
			file := string(data)
			if strings.HasPrefix(file, "pid=") {
				header, rest, _ := strings.Cut(file, "\n")
				pid, err := strconv.Atoi(strings.TrimPrefix(header, "pid="))
				if err != nil || pid <= 0 {
					problem = errors.Join(problem, errors.New("invalid plan owner"))
					continue
				}
				if planOwnerLive(pid) {
					continue
				}
				file = rest
			}
			if !filepath.IsAbs(file) || filepath.Clean(file) != file || !strings.HasSuffix(filepath.ToSlash(file), "/.terraform/gigaputty/"+name) {
				e = fmt.Errorf("invalid plan marker %s", marker)
			} else if e = planDirectory(file); e == nil {
				if e = os.Remove(file); e == nil || errors.Is(e, os.ErrNotExist) {
					e = os.Remove(marker)
				}
			}
		}
		problem = errors.Join(problem, e)
	}
	if problem = errors.Join(problem, err); problem != nil {
		a.crash = "Temporary plan cleanup failed. Inspect pending-plans: " + problem.Error()
	}
}
