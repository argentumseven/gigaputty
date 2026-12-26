package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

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
		return disk.Write(marker, []byte(full))
	}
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
			if !filepath.IsAbs(file) || filepath.Clean(file) != file || !strings.HasSuffix(filepath.ToSlash(file), "/.terraform/gigaputty/"+name) {
				e = fmt.Errorf("invalid plan marker %s", marker)
			} else if e = os.Remove(file); e == nil || errors.Is(e, os.ErrNotExist) {
				e = os.Remove(marker)
			}
		}
		problem = errors.Join(problem, e)
	}
	if problem = errors.Join(problem, err); problem != nil {
		a.crash = "Temporary plan cleanup failed. Inspect pending-plans: " + problem.Error()
	}
}
