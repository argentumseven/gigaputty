package vault

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Never open a half-cleared profile after a crash or an interrupted deletion.
const resetMarker = ".gigaputty-reset"

// ResetPlan is only used by the native startup screen, while the application
// holds .window.lock and before any backend writers have started.
type ResetPlan struct {
	dir            string
	info           os.FileInfo
	files, folders []string
	key            []byte // sealed key for detecting changes, never unlocked
	interrupted    bool
	keepUsers      bool
}

func (p *ResetPlan) Count() int { return len(p.files) + len(p.folders) }

// A user can point -dir at an existing folder. Require evidence of an
// actual profile and reject common non-profile locations before review.
func PlanReset(dir string) (*ResetPlan, error) {
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(dir) || filepath.Dir(dir) == dir || !info.IsDir() {
		return nil, errors.New("choose a dedicated GigaPuTTY profile folder")
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(resolved) == resolved {
		return nil, errors.New("cannot delete a whole drive")
	}
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	for _, path := range []string{home, exe, os.TempDir()} {
		if path == "" {
			continue
		}
		if path, err = filepath.EvalSymlinks(path); err == nil {
			if rel, err := filepath.Rel(resolved, path); err == nil && filepath.IsLocal(rel) {
				return nil, errors.New("choose a dedicated profile folder outside shared locations and separate from the program")
			}
		}
	}
	if home != "" {
		for _, name := range []string{"Desktop", "Documents", "Downloads", ".config", ".local", "AppData", "Library"} {
			if d, err := os.Stat(filepath.Join(home, name)); err == nil && os.SameFile(d, info) {
				return nil, errors.New("cannot erase a shared user folder. Choose a dedicated profile folder")
			}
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
	p := &ResetPlan{dir: root.Name(), info: info}

	for _, e := range entries {
		name := e.Name()
		if name == resetMarker {
			if !e.Type().IsRegular() {
				return nil, errors.New("invalid profile reset marker")
			}
			p.interrupted = true
			continue
		}
		// A pre-user installation may live at the storage root. Its
		// reserved user directory belongs to the other profiles.
		if name == userSpace && e.IsDir() && filepath.Base(filepath.Dir(root.Name())) != userSpace {
			dirs, err := userDirs(root.Name())
			if err != nil {
				return nil, err
			}
			if len(dirs) > 0 {
				p.keepUsers = true
				continue
			}
		}
		if name == ".window.lock" {
			if !e.Type().IsRegular() {
				return nil, errors.New("invalid profile window lock")
			}
			continue
		}
		if (name == profileFile || name == plainChoice) && !e.Type().IsRegular() {
			return nil, fmt.Errorf("%s must be a regular file", name)
		}
		if name == profileFile {
			st, err := e.Info()
			if err != nil {
				return nil, err
			}
			if st.Size() > 8192 {
				return nil, errors.New("unrecognized profile.key file")
			}
			p.key, err = root.ReadFile(name)
			if err != nil {
				return nil, err
			}
		}
		if e.IsDir() {
			p.folders = append(p.folders, name)
		} else {
			p.files = append(p.files, name)
		}
	}
	// A reset interrupted just before clearing the marker may have already
	// removed the key or the unencrypted profile's opt-out file.
	if !p.interrupted && !slices.Contains(p.files, plainChoice) && !bytes.HasPrefix(p.key, []byte(keyMagic)) && !instanceFormat(p.key) {
		return nil, errors.New("no recognizable GigaPuTTY profile in this folder")
	}
	return p, nil
}

// Reset deletes the reviewed profile without opening or decrypting it.
// Keep the window lock and remove the key last. os.Root confines removal
// to the reviewed directory, even for a linked subfolder.
func (p *ResetPlan) Reset() error { return p.ResetWithKeyring(nil) }

func (p *ResetPlan) ResetWithKeyring(ring Keyring) error {
	root, err := os.OpenRoot(p.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	now, err := reviewReset(root, p.info)
	if err != nil {
		return err
	}
	if now.keepUsers != p.keepUsers || now.interrupted != p.interrupted || !bytes.Equal(now.key, p.key) ||
		!slices.Equal(now.files, p.files) || !slices.Equal(now.folders, p.folders) {
		return errors.New("the profile changed. Cancel and start again")
	}
	marker, err := root.OpenFile(resetMarker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if err = marker.Close(); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	// The directory is part of the service label. A reset of a moved copy
	// can never request deletion of the original directory's credential.
	if instanceFormat(p.key) {
		if ring == nil {
			ring = osKeyring{}
		}
		if portableFormat(p.key) {
			forget(portableID(p.key), ring)
		}
		b, err := instanceRef(p.dir, p.key, ring)
		if err != nil {
			return err
		}
		if err := b.remove(); err != nil {
			return err
		}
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
	if slices.Contains(p.files, profileFile) {
		if err := root.Remove(profileFile); err != nil {
			return err
		}
	}
	// Do not report success if a writer created anything during the reset.
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != resetMarker && e.Name() != ".window.lock" && !(p.keepUsers && e.Name() == userSpace) {
			return errors.New("something was written to the folder in the meantime. Delete the profile again to finish")
		}
	}
	return root.Remove(resetMarker)
}
