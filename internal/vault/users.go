package vault

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/argentumseven/gigaputty/internal/disk"
)

const userSpace = "local-users"
const originalUser = "Original profile"

// A User is a sign-in choice. It contains no unlocked profile or credentials.
type User struct {
	Dir, Name           string
	Automatic, Portable bool
	ID                  string // of a portable profile
	Preset              string // of security, empty while it is not known
	Problem             string
}

// Matches checks the authenticated name or portable ID again after the
// picker has been displayed. Reject unexpected changes of protection mode.
func (u User) Matches(p *Profile) bool {
	if p == nil || p.Directory() != u.Dir || p.Automatic() != u.Automatic || p.Portable() != u.Portable {
		return false
	}
	if u.Portable {
		return u.ID == p.PortableID() // the name may be another one by now
	}
	return u.Name == p.UserName()
}

func (p *Profile) Portable() bool { return p != nil && p.portableID.Load() != nil }
func (p *Profile) PortableID() string {
	if p.Portable() {
		return *p.portableID.Load()
	}
	return ""
}

func (p *Profile) UserName() string {
	if p == nil || p.Temporary() {
		return ""
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.name == "" {
		return originalUser
	}
	return p.name
}

// UserName takes any name. It is a label in the sign-in list, not a
// credential: what cannot be shown is left out instead of refused. Only a
// name that the list could mistake for another entry is turned down.
func UserName(name string, existing []User) (string, error) {
	name = label(name)
	if name == "" {
		return "", errors.New("enter a profile name")
	}
	if len(name) > nameSize {
		return "", errors.New("this profile name is too long to store. Shorten it a little")
	}
	lower := strings.ToLower(name)
	if strings.EqualFold(name, originalUser) || strings.HasPrefix(lower, "portable · ") || strings.HasPrefix(lower, "unavailable · ") {
		return "", errors.New("GigaPuTTY uses this name for its own entries. Choose another profile name")
	}
	for _, u := range existing {
		if strings.EqualFold(name, u.Name) {
			return "", errors.New("another profile already has this name")
		}
	}
	return name, nil
}

// label is a name on one line, without anything invisible.
func label(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == '\u200d' || r == '\u200c': // joiners in emoji and some scripts
			return r
		case r == utf8.RuneError || !unicode.IsPrint(r):
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(norm.NFC.String(name)), " ")
	if strings.Trim(name, "\u200c\u200d") == "" {
		return ""
	}
	return name
}

// FreeName is a name that nobody has yet, close to the wanted one.
func FreeName(want string, existing []User) string {
	want = label(want)
	if _, err := UserName(want, nil); err != nil {
		want = "My profile"
	}
	name := want
	for i := 2; ; i++ {
		if _, err := UserName(name, existing); err == nil {
			return name
		}
		if i > len(existing)+2 { // only a name at the limit gets here
			want, name, i = "My profile", "My profile", 1
			continue
		}
		name = fmt.Sprintf("%s %d", want, i)
	}
}

// Rename changes the signed-in user's encrypted display name. A local
// profile's outer key protects the name separately from the passphrase.
// For a portable profile we must derive it again from the passphrase.
func (p *Profile) Rename(root, name, portablePass string) error {
	if p == nil || p.Temporary() || p.ring == nil {
		return ErrSetup
	}
	p.auth.Lock()
	defer p.auth.Unlock()
	if p.ScreenLocked() {
		return errScreenLocked
	}
	if err := p.CheckDir(p.dir); err != nil {
		return err
	}
	users, err := Users(root, p.ring)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(users, func(u User) bool { return u.Dir == p.dir })
	if i < 0 {
		return errors.New("the active user is no longer in this profile folder")
	}
	name, err = UserName(name, slices.Delete(users, i, i+1))
	if err != nil {
		return err
	}
	if name == p.UserName() {
		return errors.New("this is already the name of the profile")
	}
	if err := p.relabel(name, p.preset, portablePass); err != nil {
		return err
	}
	p.remember()
	return nil
}

// ShowPreset puts the security preset next to the name, for the sign-in list.
// The setting itself is inside the profile.
func (p *Profile) ShowPreset(preset string) error {
	if p == nil || p.Temporary() || p.ring == nil {
		return nil
	}
	p.auth.Lock()
	defer p.auth.Unlock()
	if p.Portable() {
		p.preset = preset
		p.remember()
		return nil
	}
	if preset == p.preset {
		return nil
	}
	if p.ScreenLocked() {
		return errScreenLocked
	}
	return p.relabel(p.name, preset, "")
}

// relabel is called with auth held.
func (p *Profile) relabel(name, preset, portablePass string) error {
	raw, err := p.currentKey()
	if err != nil {
		return err
	}
	b, inner, err := openInstanceKey(p.dir, raw, p.ring, portablePass)
	if err != nil {
		return err
	}
	defer clear(b.key)
	defer clear(inner)
	// The name is authenticated with the inner envelope. Re-seal both
	// together, preserving the original header, keys and portable ID.
	b.name, b.preset = name, preset
	next, err := b.wrap(inner)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.private == nil || p.ScreenLocked() {
		return ErrLocked
	}
	if err := disk.ReplaceIf(filepath.Join(p.dir, profileFile), raw, next); err != nil {
		return err
	}
	p.keyVersion = sha256.Sum256(next)
	p.name, p.preset = name, preset
	return nil
}

// New users always get random directory names. No file path is derived
// from a display name or read from a mutable user index.
func CreateUser(root, name, pass string, ring Keyring) (*Profile, error) {
	return createUser(root, name, pass, ring, false)
}

func CreatePortableUser(root, name, pass string, ring Keyring) (*Profile, error) {
	return createUser(root, name, pass, ring, true)
}

func createUser(root, name, pass string, ring Keyring, portable bool) (*Profile, error) {
	users, err := Users(root, ring)
	if err != nil {
		return nil, err
	}
	name, err = UserName(name, users)
	if err != nil {
		return nil, err
	}
	if ring == nil {
		ring = osKeyring{}
	}
	dir, err := newUserDir(root)
	if err != nil {
		return nil, err
	}
	p, err := openProfile(dir, pass, true, ring, "", name, portable)
	if err != nil {
		_ = os.Remove(dir)
	} // only if still empty
	return p, err
}

// userBase makes the folder of the users, unless it is there.
func userBase(base string) error {
	if err := os.Mkdir(base, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if info, err := os.Lstat(base); err != nil || !info.IsDir() {
		return errors.New("local user storage must be a regular folder")
	}
	return nil
}

func newUserDir(root string) (string, error) {
	base := filepath.Join(root, userSpace)
	if err := userBase(base); err != nil {
		return "", err
	}
	dir := filepath.Join(base, rand.Text())
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	return dir, nil
}

func userDirs(root string) ([]string, error) {
	base := filepath.Join(root, userSpace)
	info, err := os.Lstat(base)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("local user storage must be a regular folder")
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		d := filepath.Join(base, e.Name())
		if _, asked, err := ProfileState(d); asked || err != nil {
			out = append(out, d)
		}
	}
	return out, nil
}

// Users reads only the separately authenticated display names. A missing
// key never falls through to setup on top of an existing user's data.
func Users(root string, ring Keyring) ([]User, error) {
	if ring == nil {
		ring = osKeyring{}
	}
	dirs, err := userDirs(root)
	if err != nil {
		return nil, err
	}
	if _, asked, err := ProfileState(root); asked || err != nil || hasPreviousData(root) {
		dirs = append(dirs, root)
	}
	var users []User
	for _, dir := range dirs {
		u := User{Dir: dir, Name: originalUser}
		protected, asked, err := ProfileState(dir)
		if err == nil && protected {
			var raw []byte
			raw, err = disk.Read(filepath.Join(dir, profileFile))
			if err == nil && portableFormat(raw) {
				// Portable names have no independently accessible local key.
				u.Portable, u.ID = true, portableID(raw)
				u.Name = "Portable · " + u.ID
				u.recall(ring)
			} else if err == nil && !bytes.HasPrefix(raw, []byte(keyMagic)) {
				var b *instance
				b, err = identify(dir, raw, ring, "")
				if err == nil {
					clear(b.key)
					if b.name != "" {
						u.Name = b.name
					}
					u.Automatic, u.Preset = b.automatic(), b.preset
				}
			}
		} else if err == nil {
			u.Automatic = asked && !PreviousVault(dir)
		}
		if err != nil {
			u.Problem = err.Error()
			if dir != root {
				id := filepath.Base(dir)
				u.Name = "Unavailable · " + id[:min(8, len(id))]
			}
		}
		users = append(users, u)
	}
	slices.SortFunc(users, func(a, b User) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return users, nil
}

func hasPreviousData(dir string) bool {
	for _, name := range strings.Fields(profileDocuments) {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}
