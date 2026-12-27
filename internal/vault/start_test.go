package vault

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpensAtStart(t *testing.T) {
	root, r := t.TempDir(), ring()
	user := func(name, pass string) string {
		p, err := CreateUser(root, name, pass, r)
		must(t, err)
		defer p.Close()
		return p.Directory()
	}
	open, closed := user("open", ""), user("closed", good)
	at := func() string {
		users, err := Users(root, r)
		must(t, err)
		u, _ := OpensAtStart(root, users)
		return u.Dir
	}
	if at() != "" {
		t.Fatal("chosen by nobody")
	}
	must(t, SetOpensAtStart(root, open))
	if at() != open {
		t.Fatal("not chosen")
	}
	must(t, SetOpensAtStart(root, closed))
	if at() != "" {
		t.Fatal("a passphrase was passed over")
	}
	file := filepath.Join(root, userSpace, startFile)
	for _, s := range []string{"", ".", "..", "../" + userSpace + "/" + filepath.Base(open), open, "nobody"} {
		must(t, os.WriteFile(file, []byte(s), 0600))
		if at() != "" {
			t.Errorf("%q leads to a user", s)
		}
	}
	must(t, SetOpensAtStart(root, open))
	must(t, SetOpensAtStart(root, ""))
	must(t, SetOpensAtStart(root, ""))
	if at() != "" {
		t.Fatal("still chosen")
	}
}
