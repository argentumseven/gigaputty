package vault

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const passphrase = good

// A crash can leave only a part of the last record.
func TestLogCutShort(t *testing.T) {
	p, err := CreateUser(t.TempDir(), "Operator", "", ring())
	must(t, err)
	defer p.Close()
	dir := filepath.Join(p.Directory(), "logs")
	must(t, os.Mkdir(dir, 0700))
	name := filepath.Join(dir, "test.log")
	add := func(text string) error {
		f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
		must(t, err)
		defer f.Close()
		st, err := f.Stat()
		must(t, err)
		w, err := p.Log(f, st.Size())
		if err != nil {
			return err
		}
		defer w.Close()
		_, err = w.Write([]byte(text))
		must(t, err)
		st, err = f.Stat()
		must(t, err)
		if st.Size() != w.Size() {
			t.Errorf("size %d, not %d", w.Size(), st.Size())
		}
		return nil
	}
	read := func() string {
		b, err := p.ReadSelected(name)
		must(t, err)
		return string(b)
	}
	must(t, add("first\n"))
	one, err := os.ReadFile(name)
	must(t, err)
	must(t, add("second\n"))
	good, err := os.ReadFile(name)
	must(t, err)
	if read() != "first\nsecond\n" {
		t.Fatal(read())
	}
	zero := func(b []byte, from int) []byte {
		b = bytes.Clone(b)
		clear(b[from:])
		return b
	}
	for what, b := range map[string][]byte{
		"cut in the text": good[:len(good)-5], "cut in the length": good[:len(one)+2],
		"no data": zero(good, len(one)), "half of the data": zero(good, len(good)-9), "much room": append(zero(good, len(good)-9), make([]byte, 9000)...),
	} {
		must(t, os.WriteFile(name, b, 0600))
		if got := read(); got != "first\n"+cutNote {
			t.Errorf("%s: %q", what, got)
		}
		dst := filepath.Join(t.TempDir(), "copy.txt")
		must(t, p.ExportCopy(name, dst))
		if got, _ := os.ReadFile(dst); string(got) != "first\n"+cutNote {
			t.Errorf("%s: exported %q", what, got)
		}
		must(t, add("third\n"))
		if got := read(); got != "first\n"+cutNote+"third\n" {
			t.Errorf("%s: went on with %q", what, got)
		}
	}
	// Damage before good records is no crash.
	bad := bytes.Clone(good)
	bad[len(one)-3] ^= 1
	must(t, os.WriteFile(name, bad, 0600))
	if _, err := p.ReadSelected(name); err == nil {
		t.Error("read a damaged log")
	}
	if err := add("more"); err == nil {
		t.Error("went on with a damaged log")
	}
	if b, _ := os.ReadFile(name); !bytes.Equal(b, bad) {
		t.Error("changed a damaged log")
	}
	// One such log does not stop the export of the user.
	must(t, os.WriteFile(name, good[:len(good)-5], 0600))
	must(t, p.Write(filepath.Join(p.Directory(), "logs.json"), []byte(`{"items":[{"path":"logs/test.log"}]}`)))
	usb, err := p.ExportUser(t.TempDir(), passphrase, nil)
	must(t, err)
	q, err := OpenInstance(usb, passphrase, false, noRing{})
	must(t, err)
	defer q.Close()
	b, err := q.ReadSelected(filepath.Join(usb, "logs", "test.log"))
	if err != nil || !strings.HasPrefix(string(b), "first\n") {
		t.Errorf("%v %q", err, b)
	}
}
