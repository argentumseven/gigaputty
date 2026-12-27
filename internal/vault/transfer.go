package vault

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/argentumseven/gigaputty/internal/disk"
)

// Command history has its own format and private key. The history package
// supplies this operation so the vault never needs to interpret a command.
type TransferHistory func(source, target *os.Root, oldKey string) (string, error)

const HistoryKey = "history:key"

// ExportUser creates a new self-contained directory. The current passphrase
// authenticates an existing protected user. Automatic users must supply a
// new passphrase for the copy. Never copy the source profile's private key.
func (p *Profile) ExportUser(parent, pass string, history TransferHistory) (string, error) {
	if p == nil || p.Temporary() || p.ScreenLocked() {
		return "", ErrLocked
	}
	p.auth.Lock()
	defer p.auth.Unlock()
	current := pass
	if p.Automatic() {
		current = ""
		if r := Rate(pass); !r.OK {
			return "", errors.New(r.Text)
		}
	}
	_, secret, err := p.verify(current)
	clear(secret)
	if err != nil {
		return "", err
	}
	root, err := p.exportDir(parent)
	if err != nil {
		return "", err
	}
	defer root.Close()
	name := "GigaPuTTY-" + rand.Text()
	if err := root.Mkdir(name, 0700); err != nil {
		return "", err
	}
	dir := filepath.Join(root.Name(), name)
	if err := p.transfer(dir, p.name, pass, nil, history); err != nil {
		return "", errors.Join(err, root.RemoveAll(name))
	}
	return dir, nil
}

// ImportUser reads only a ready portable profile, never a local or legacy
// folder. A fresh local user must be explicitly named before import.
// Opening the source for import never upgrades it or starts a workspace.
func ImportUser(root, dir, name, pass string, ring Keyring, history TransferHistory) (string, error) {
	users, err := Users(root, ring)
	if err != nil {
		return "", err
	}
	name, err = UserName(name, users)
	if err != nil {
		return "", err
	}
	protected, _, err := ProfileState(dir)
	if err != nil {
		return "", err
	}
	if !protected {
		return "", errors.New("choose the portable folder containing profile.key")
	}
	raw, err := disk.Read(filepath.Join(dir, profileFile))
	if err != nil {
		return "", err
	}
	if !portableFormat(raw) {
		return "", errors.New("choose a portable profile. For a local user, export a portable copy on the original computer first")
	}
	b, inner, err := openInstanceKey(dir, raw, nil, pass)
	if err != nil {
		return "", err
	}
	clear(b.key)
	defer clear(inner)
	if inner[0] != 'R' {
		return "", errProfile
	}
	priv, err := profileKEM.NewPrivateKey(inner[1:])
	if err != nil {
		return "", errProfile
	}
	source := &Profile{dir: filepath.Clean(dir), private: hide(inner[1:]), public: priv.PublicKey()}
	defer source.Close()
	if ring == nil {
		ring = osKeyring{}
	}
	dst, err := newUserDir(root)
	if err != nil {
		return "", err
	}
	if err := source.transfer(dst, name, pass, ring, history); err != nil {
		return "", errors.Join(err, os.RemoveAll(dst))
	}
	return dst, nil
}

// Only managed records cross the boundary. Ignore transient plans, atomic
// save remnants, external files, package caches, arbitrary exports and shares.
// Nothing becomes selectable until the key file is committed last.
func (p *Profile) transfer(dir, name, pass string, ring Keyring, history TransferHistory) error {
	src, err := os.OpenRoot(p.dir)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer dst.Close()
	priv, err := profileKEM.GenerateKey()
	if err != nil {
		return err
	}
	secret, err := priv.Bytes()
	if err != nil {
		return err
	}
	defer clear(secret)
	target := &Profile{dir: dir, private: hide(bytes.Clone(secret)), public: priv.PublicKey()}
	defer target.Close()
	err = profilePaths(p.dir, func(path string, log bool) error {
		if p.ScreenLocked() {
			return ErrLocked
		}
		rel, err := filepath.Rel(p.dir, path)
		if err != nil {
			return err
		}
		if !filepath.IsLocal(rel) {
			return errSealed
		}
		if profileTemp.MatchString(rel) || strings.HasPrefix(filepath.ToSlash(rel), "pending-plans/") {
			return nil
		}
		if err := p.transferFile(src, dst, target, rel, log, history); err != nil {
			return fmt.Errorf("could not transfer %s: %w", rel, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	salt := random()
	key := profileWrap(pass, salt)
	defer clear(key)
	if pass == "" || p.ScreenLocked() {
		return ErrLocked
	}
	b := createPortable(name, key, salt)
	if ring != nil {
		b, err = createInstance(dir, false, ring, name)
		if err != nil {
			return err
		}
		defer clear(b.key)
	}
	raw, err := encodedProfile(b, secret, key, salt, 'R')
	if err == nil {
		err = disk.ReplaceIf(filepath.Join(dir, profileFile), nil, raw)
	}
	if err != nil {
		return errors.Join(err, b.remove())
	}
	return nil
}

func (p *Profile) transferFile(src, dst *os.Root, target *Profile, rel string, log bool, history TransferHistory) error {
	in, err := src.Open(rel)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errSealed
	}
	if err := dst.MkdirAll(filepath.Dir(rel), 0700); err != nil {
		return err
	}
	out, err := dst.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	path := filepath.Join(p.dir, rel)
	r := io.NewSectionReader(in, 0, st.Size())
	if log {
		w, err := target.newLog(filepath.Join(target.dir, rel), out)
		if err != nil {
			return err
		}
		defer w.Close()
		if err := p.readLog(path, r, w); err != nil {
			return err
		}
	} else {
		if st.Size() > (256<<20)+8192 {
			return errors.New("record exceeds 256 MiB")
		}
		raw, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		plain, err := p.decrypt(p.label(path), raw)
		if err != nil {
			return err
		}
		defer clear(plain)
		switch rel {
		case "logs.json", "configs.json":
			plain, err = managedIndex(rel, plain)
			if err != nil {
				return err
			}
			defer clear(plain)
		case "vault.json":
			plain, err = p.transferVault(plain, target, src, dst, history)
			if err != nil {
				return err
			}
			defer clear(plain)
		}
		record, err := target.encrypt(target.label(filepath.Join(target.dir, rel)), plain)
		if err != nil {
			return err
		}
		if _, err = out.Write(record); err != nil {
			return err
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return dst.Chtimes(rel, st.ModTime(), st.ModTime())
}

// Files outside the profile neither travel with it nor belong to the
// destination. Never register an absolute path there as a deletable log.
func managedIndex(name string, data []byte) ([]byte, error) {
	folder := "logs/"
	if name == "configs.json" {
		folder = "configurations/"
	}
	var index struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, err
	}
	keep := index.Items[:0]
	for _, item := range index.Items {
		var record struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(item, &record); err != nil {
			return nil, err
		}
		rel, ok := strings.CutPrefix(record.Path, folder)
		if !ok {
			continue
		}
		local, err := filepath.Localize(rel)
		if err != nil || local == "." || !filepath.IsLocal(local) {
			return nil, errors.New("invalid managed file path")
		}
		keep = append(keep, item)
	}
	index.Items = keep
	return json.Marshal(index)
}

func (p *Profile) transferVault(data []byte, target *Profile, src, dst *os.Root, history TransferHistory) ([]byte, error) {
	f, err := parse(data)
	if err != nil {
		return nil, err
	}
	if f.Mode == ModeNone {
		return data, nil
	}
	if f.Mode != ModeProfile {
		return nil, errSeparate
	}
	key, err := p.decrypt(vaultKeyLabel, f.Wrapped)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	if len(key) != 32 {
		return nil, errDamaged
	}
	list, err := f.list(key)
	if err != nil {
		return nil, err
	}
	next := random()
	defer clear(next)
	for name, entry := range list {
		if name == HistoryKey {
			if history == nil {
				return nil, errors.New("command history transfer unavailable")
			}
			old, err := openEntry(key, name, entry)
			if err != nil {
				return nil, err
			}
			fresh, err := history(src, dst, old)
			if err != nil {
				return nil, err
			}
			list[name], err = sealEntry(next, name, fresh)
			if err != nil {
				return nil, err
			}
			continue
		}
		plain, err := unseal(key, entry, entryLabel(name))
		if err != nil {
			return nil, err
		}
		list[name], err = seal(next, plain, entryLabel(name))
		clear(plain)
		if err != nil {
			return nil, err
		}
	}
	f.Wrapped, err = target.encrypt(vaultKeyLabel, next)
	if err != nil {
		return nil, err
	}
	if err := f.setList(next, list); err != nil {
		return nil, err
	}
	return json.Marshal(f)
}
