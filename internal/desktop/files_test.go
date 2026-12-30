package desktop

import (
	"os"
	"path/filepath"
	"strings"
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
	p.click("Browse files")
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
	// This server ignores chmod. Direct editing must be an explicit choice.
	p.wait("unsafe save confirmation", func() bool { return p.sees("Save in place") })
	p.click("Save in place")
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

// Enter pastes what is shown as it is. In the text it breaks the line, and for
// production it takes more than Enter alone.
func TestPasteKeys(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	received := func() string { return v.all() }
	p.pasteText(v, "show clock\nshow version\n")
	p.expect("Paste 2 lines")
	p.key(key.NameReturn, 0)
	p.wait("the first paste", func() bool { return p.top() == nil && strings.Contains(received(), "show version") })

	p.pasteText(v, "show users\nshow vlan\n")
	p.look()
	p.click("show users\nshow vlan")
	p.key(key.NameReturn, 0)
	p.write("show vrf")
	p.expect("Paste 3 lines")
	p.key(key.NameReturn, key.ModShortcut)
	p.wait("the second paste", func() bool { return p.top() == nil && strings.Contains(received(), "vrf") })

	v.info.Session.Production = true
	p.pasteText(v, "show ip route\nshow arp\n")
	p.look()
	p.key(key.NameReturn, 0)
	p.expect("This is production.")
	if strings.Contains(received(), "show ip route") {
		t.Fatal("Enter alone went to production")
	}
	p.key(key.NameReturn, key.ModShortcut)
	p.wait("the third paste", func() bool { return p.top() == nil && strings.Contains(received(), "show arp") })
}
