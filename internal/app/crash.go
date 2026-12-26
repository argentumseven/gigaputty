package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// WatchCrashes surfaces legacy reports. Runtime panic output may contain
// credentials or terminal data, so new reports are not copied to disk.
func WatchCrashes(a *App) {
	path := filepath.Join(a.store.Dir, "crash.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		old := filepath.Join(a.store.Dir, st.ModTime().Format("crash-2006-01-02-150405.log"))
		if os.Rename(path, old) == nil {
			a.mu.Lock()
			a.crash = fmt.Sprintf("GigaPuTTY ended on its own last time. The report is in %s. It stays in this profile.", old)
			a.mu.Unlock()
		}
	}
	if all := a.crashes(); len(all) > 5 {
		slices.Sort(all)
		for _, p := range all[:len(all)-5] {
			os.Remove(p)
		}
	}
}
