package vault

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Never open a half-cleared profile after a crash or an interrupted deletion.
const resetMarker = ".gigaputty-reset"

// ResetPlan is only used by the native startup screen, while the application
// holds .window.lock and before any backend writers have started.
type ResetPlan struct {
	dir            string
	info           os.FileInfo
	files, folders []string
	key            []byte // sealed profile key reviewed at startup
}

func (p *ResetPlan) Folders() []string { return slices.Clone(p.folders) }

// A user can point -dir at an existing folder. Limit deletion to the app's
// own names, never the whole directory or any path read from its settings.
func PlanReset(dir string) (*ResetPlan, error) {
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(dir) || filepath.Dir(dir) == dir || !info.IsDir() {
		return nil, errors.New("choose a dedicated GigaPuTTY profile folder")
	}
	if home, err := os.UserHomeDir(); err == nil {
		if h, err := os.Stat(home); err == nil && os.SameFile(h, info) {
			return nil, errors.New("cannot reset the home directory")
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return reviewReset(root, info)
}

func reviewReset(root *os.Root, info os.FileInfo) (*ResetPlan, error) {
	current, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	if !os.SameFile(current, info) {
		return nil, errors.New("the profile folder changed. Reopen GigaPuTTY")
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	files := strings.Fields(profileDocuments + " " + profileFile + " " + plainChoice + " python.moved cache.clear webview.clear")
	folders := strings.Fields("logs configurations pending-plans commands scripts highlight authorities shared python cache webview")
	p := &ResetPlan{dir: root.Name(), info: info}

	for _, e := range entries {
		name := e.Name()
		if name == resetMarker {
			if !e.Type().IsRegular() {
				return nil, errors.New("invalid profile reset marker")
			}
			continue
		}
		if slices.Contains(folders, name) {
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
				p.folders = append(p.folders, name)
			}
			continue
		}
		base := profileTemp.ReplaceAllString(strings.TrimSuffix(name, ".lock"), "")
		if !slices.Contains(files, base) && !(strings.HasPrefix(base, "crash-") && strings.HasSuffix(base, ".log")) {
			continue
		}
		if e.IsDir() {
			return nil, fmt.Errorf("expected a file at %s. Move that folder before resetting", name)
		}
		if name == profileFile {
			if !e.Type().IsRegular() {
				return nil, errProfile
			}
			st, err := e.Info()
			if err != nil || st.Size() > 8192 {
				return nil, errProfile
			}
			p.key, err = root.ReadFile(name)
			if err != nil {
				return nil, err
			}
		}
		p.files = append(p.files, name)
	}
	if !bytes.HasPrefix(p.key, []byte(keyMagic)) {
		return nil, errors.New("a valid profile.key and the master passphrase are required to erase a profile")
	}
	return p, nil
}

// Reset keeps the window lock and removes the key last. os.Root keeps
// operations inside the reviewed directory, even for a linked subfolder.
func (p *ResetPlan) Reset(pass string) error {
	// Authorize before writing even the recovery marker. Opening the profile
	// here could resume conversion and change the files under review.
	secret, key, err := unwrapProfile(p.key, pass)
	clear(key)
	if err != nil {
		return err
	}
	_, err = profileKEM.NewPrivateKey(secret)
	clear(secret)
	if err != nil {
		return errProfile
	}

	root, err := os.OpenRoot(p.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	now, err := reviewReset(root, p.info)
	if err != nil {
		return err
	}
	if !bytes.Equal(now.key, p.key) || !slices.Equal(now.files, p.files) || !slices.Equal(now.folders, p.folders) {
		return errors.New("the profile changed. Cancel and review the reset again")
	}
	marker, err := root.OpenFile(resetMarker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if err = marker.Close(); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	for _, name := range p.folders {
		if err := root.RemoveAll(name); err != nil {
			return err
		}
	}
	for _, name := range p.files {
		if name != profileFile {
			if err := root.Remove(name); err != nil {
				return err
			}
		}
	}
	if err := root.Remove(profileFile); err != nil {
		return err
	}
	return root.Remove(resetMarker)
}
