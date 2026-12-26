package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"gioui.org/io/key"
)

// Everything that the files pane does on a server, done as a person does it.
func TestFileWork(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	p.command("files")
	p.look()
	p.click("Open its files")
	p.wait("the files", func() bool { return v.files.there.read })
	id := v.info.ID
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("one\r\ntwo\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.a.Upload(id, []string{src}, "/", "rename"); err != nil {
		t.Fatal(err)
	}
	p.wait("the new file", func() bool { return p.sees("notes.txt") })

	p.menu("notes.txt")
	p.click("Edit…")
	p.wait("the text", func() bool { return p.reads("with the line breaks of Windows") })
	p.key("A", key.ModShortcut)
	p.write("one\nthree\n")
	p.click("Save on Switch")
	p.wait("saving", func() bool { return p.top() == nil })
	if got, err := p.a.ReadRemote(id, "/notes.txt"); err != nil || got != "one\r\nthree\r\n" {
		t.Fatalf("%q, %v", got, err)
	}

	p.menu("notes.txt")
	p.click("Rename…")
	p.write("plan") // the ending stays
	p.click("Rename")
	p.wait("the new name", func() bool { return p.sees("plan.txt") && !p.sees("notes.txt") })

	p.menuOf("New folder…", v)
	p.write("old")
	p.key(key.NameReturn, 0)
	p.wait("the folder", func() bool { return p.sees("old") })

	p.click("plan.txt")
	p.key(key.NameDeleteForward, 0)
	p.expect("Delete plan.txt?")
	p.click("Cancel")
	p.menu("plan.txt")
	p.click("Delete…")
	p.click("Delete")
	p.wait("the file to go", func() bool { return !p.sees("plan.txt") && p.sees("old") })
	if list, err := p.a.ListRemote(id, "/"); err != nil || len(list.Entries) != 1 {
		t.Fatal(list, err)
	}
}

// menuOf chooses from the menu of the server's side.
func (p *person) menuOf(entry string, v *tab) {
	p.t.Helper()
	v.files.menu(&v.files.there)
	p.look()
	p.click(entry)
}

func TestPermissions(t *testing.T) {
	for text, want := range map[string]int{"-rw-r--r--": 0o644, "drwxrwxrwt": 0o1777, "-rwsr-xr-x": 0o4755, "-rwSr-Sr-T": 0o7644, "drwxrws---": 0o2770, "": 0} {
		if got := fileMode(text); got != want {
			t.Errorf("%s: %o, not %o", text, got, want)
		}
	}
}
