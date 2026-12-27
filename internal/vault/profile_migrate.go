package vault

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/argentumseven/gigaputty/internal/disk"
)

// Include leftovers from a crash during an atomic save. They can still
// hold the previous plaintext long after the main file has been converted.
var profileTemp = regexp.MustCompile(`\.\d+\.tmp$`)

const profileDocuments = "security.json settings.json sessions.json credentials.json buttons.json snippets.json triggers.json state.json automation.json found.json configs.json logs.json vault.json known_hosts server_ed25519 server_rsa activity.log activity.log.1 crash.log"

// Only visit GigaPuTTY-owned paths. Leave Python environments, the file
// server share, graphics caches and arbitrary export folders alone.
func profilePaths(dir string, visit func(path string, log bool) error) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("choose a regular profile folder")
	}
	known := map[string]bool{}
	for _, s := range strings.Fields(profileDocuments) {
		known[s] = true
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir || strings.HasSuffix(d.Name(), ".lock") && !d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !d.IsDir() {
			rel = profileTemp.ReplaceAllString(rel, "")
		}
		top, _, nested := strings.Cut(rel, "/")
		log := top == "logs" && !profileTemp.MatchString(path)
		mine := known[rel] || !nested && strings.HasPrefix(rel, "crash-") && strings.HasSuffix(rel, ".log")
		tree := false
		switch top {
		case "logs", "configurations", "pending-plans":
			tree = true
			mine = nested
		case "scripts":
			tree = true
			ext := strings.ToLower(filepath.Ext(rel))
			mine = ext == ".py" || ext == ".js"
		case "highlight":
			tree = true
			mine = rel == "highlight/highlight.json" || strings.HasPrefix(rel, "highlight/keywords/") && strings.HasSuffix(rel, ".ini")
		case "authorities":
			tree = true
			mine = strings.HasSuffix(rel, ".pem")
		}
		if d.IsDir() {
			if !tree {
				return filepath.SkipDir
			}
			return nil
		}
		if (mine || tree) && !d.Type().IsRegular() {
			return fmt.Errorf("move the link or special file %s out of the profile before converting", rel)
		}
		if !mine {
			return nil
		}
		return visit(path, log)
	})
}

func checkUnsealed(dir string, converting, importVault bool) error {
	return profilePaths(dir, func(path string, log bool) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		if converting && !importVault && path == filepath.Join(dir, "vault.json") {
			return errors.New("this folder has a separate password vault. Back up the folder and move vault.json out of it before enabling profile encryption. You will need to save your passwords again")
		}
		if converting && !log {
			if st, err := f.Stat(); err != nil {
				return err
			} else if st.Size() > 256<<20 {
				return fmt.Errorf("move %s outside this profile before converting files larger than 256 MiB", path)
			}
		}
		header, err := io.ReadAll(io.LimitReader(f, 64))
		if err != nil {
			return err
		}
		if sealedData(header) {
			return errors.New("encrypted data found without profile.key. Restore the matching key file from your backup")
		}
		return nil
	})
}

// Convert one file at a time. The original survives a failed write, and a
// restart authenticates previously converted files before skipping them.
func (p *Profile) migrate() error {
	return profilePaths(p.dir, func(path string, log bool) error {
		st, err := os.Stat(path)
		if err != nil {
			return err
		}
		if log {
			err = disk.Convert(path, func(in io.Reader, out io.Writer) (bool, error) {
				prefix, err := io.ReadAll(io.LimitReader(in, int64(len(streamMagic))))
				if err != nil {
					return false, err
				}
				src := io.MultiReader(bytes.NewReader(prefix), in)
				if string(prefix) == streamMagic {
					return false, p.readLog(path, src, io.Discard)
				}
				writer, err := p.newLog(path, out)
				if err != nil {
					return false, err
				}
				defer writer.Close()
				_, err = io.Copy(writer, src)
				return true, err
			})
			if err != nil {
				return fmt.Errorf("%s: %w", filepath.Base(path), err)
			}
			return os.Chtimes(path, st.ModTime(), st.ModTime())
		}
		if st.Size() > (256<<20)+8192 {
			return fmt.Errorf("move %s outside this profile before converting files larger than 256 MiB", path)
		}
		err = disk.Update(path, func(old []byte) ([]byte, error) {
			if old == nil {
				return nil, os.ErrNotExist
			}
			if bytes.HasPrefix(old, []byte(docMagic)) {
				data, err := p.decrypt(p.label(path), old)
				clear(data)
				if err == nil || !profileTemp.MatchString(path) {
					return old, err
				}
				// An interrupted conversion can itself leave partial encrypted
				// output. Preserve that temporary file as opaque bytes.
			}
			defer clear(old)
			return p.encrypt(p.label(path), old)
		})
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		return os.Chtimes(path, st.ModTime(), st.ModTime())
	})
}
