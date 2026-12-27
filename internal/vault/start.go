package vault

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/disk"
)

// startFile names the user that is opened when the program starts. Whoever can
// write it could open that user anyway: only one without a passphrase counts.
// What it says is compared with the folders that exist and never used as a path.
const startFile = "start"

func startID(root, dir string) string {
	if dir == root {
		return "."
	}
	return filepath.Base(dir)
}

// OpensAtStart is the user that needs no question at the start of the program.
func OpensAtStart(root string, users []User) (User, bool) {
	raw, err := disk.Read(filepath.Join(root, userSpace, startFile))
	if err != nil {
		return User{}, false
	}
	id := strings.TrimSpace(string(raw))
	i := slices.IndexFunc(users, func(u User) bool { return startID(root, u.Dir) == id })
	if i < 0 || !users[i].MayOpenAtStart() {
		return User{}, false
	}
	return users[i], true
}

// MayOpenAtStart is only for a user without a passphrase whose folder needs no
// upgrade: that one is for the user to agree to.
func (u User) MayOpenAtStart() bool {
	if !u.Automatic || u.Portable || u.Problem != "" || PreviousVault(u.Dir) {
		return false
	}
	protected, _, err := ProfileState(u.Dir)
	return err == nil && protected
}

// SetOpensAtStart chooses that user. Without a folder the program asks again.
func SetOpensAtStart(root, dir string) error {
	base := filepath.Join(root, userSpace)
	if dir == "" {
		if err := os.Remove(filepath.Join(base, startFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := userBase(base); err != nil {
		return err
	}
	return disk.Write(filepath.Join(base, startFile), []byte(startID(root, dir)+"\n"))
}
