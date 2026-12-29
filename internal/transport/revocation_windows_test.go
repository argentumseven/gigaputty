package transport

import (
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// A list that another program has open is read again later.
func TestLockedRevocations(t *testing.T) {
	ca := (*party)(nil).issue(t, "Lab Root", "p256", isCA)
	p := put(t, filepath.Join(t.TempDir(), "a.crl"), ca.revoke(t, time.Hour, nil))
	name, _ := windows.UTF16PtrFromString(p)
	f, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := readRevocations(p); err != nil || len(r) != 1 || r[0].err == nil {
		t.Error("read a locked file", err)
	}
	windows.CloseHandle(f)
	if r, err := readRevocations(p); err != nil || len(r) != 1 || r[0].err != nil {
		t.Error("could not read the released file", r, err)
	}
}
