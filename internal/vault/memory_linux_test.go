package vault

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/blake2b"
	"golang.org/x/sys/unix"
)

// found counts how often the memory of this program contains a text whose
// bytes are all inverted, so that the search does not find itself.
func found(t *testing.T, inverted []byte) (n int) {
	t.Helper()
	maps, err := os.ReadFile("/proc/self/maps")
	must(t, err)
	mem, err := os.Open("/proc/self/mem")
	must(t, err)
	defer mem.Close()
	buf := make([]byte, 1<<20)
	defer clear(buf)
	first := ^inverted[0]
	lines := bufio.NewScanner(bytes.NewReader(maps))
	for lines.Scan() {
		var from, to int64
		var mode string
		fmt.Sscanf(lines.Text(), "%x-%x %s", &from, &to, &mode)
		if !strings.HasPrefix(mode, "rw") {
			continue
		}
		for at := from; at < to; at += int64(len(buf) - len(inverted)) {
			k, _ := mem.ReadAt(buf[:min(int64(len(buf)), to-at)], at)
			if at < addr(buf)+int64(len(buf)) && at+int64(k) > addr(buf) {
				continue // the buffer itself
			}
		next:
			for i := 0; i+len(inverted) <= k; i++ {
				if buf[i] != first {
					continue
				}
				for j, c := range inverted {
					if buf[i+j] != ^c {
						continue next
					}
				}
				n++
			}
		}
	}
	return n
}

func invert(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = ^c
	}
	return out
}

// The key of the vault is in one place while the vault is open, in memory
// that is locked and not dumped, and nowhere after it was locked. Nor is
// anything that leads to it.
func TestKeyInMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	v := Open(path, ring())
	must(t, v.Protect("", Protection{Passphrase: good}))
	for i := range 20 {
		must(t, v.Set(fmt.Sprint(i), "a secret that is long enough to find"))
		v.Get(fmt.Sprint(i))
	}
	v.Lock()
	must(t, v.Unlock(good))
	v.Get("3")
	f, _ := onDisk(t, path)
	secrets := map[string][]byte{"the key": invert(v.key.bytes()), "the passphrase": invert([]byte("otter climbs 47 fj"))}
	must(t, v.outer(&f, good, func(k []byte) error { secrets["the key that opens it"] = invert(k); return nil }))
	apart(func() {
		h, _ := blake2b.New512(nil)
		for _, n := range []uint32{uint32(f.Threads), 32, f.Memory, f.Time, argon2.Version, 2, uint32(len(good))} {
			binary.Write(h, binary.LittleEndian, n)
		}
		h.Write([]byte(good))
		binary.Write(h, binary.LittleEndian, uint32(len(f.Salt)))
		h.Write(f.Salt)
		h.Write(make([]byte, 8))
		first := h.Sum(nil)
		secrets["the first hash of Argon2"] = invert(first)
		clear(first)
		h.Reset()
	})
	Scrub()
	if n := found(t, secrets["the key"]); n != 1 {
		t.Errorf("the key is in memory %d times", n)
	}
	flags := smaps(t, addr(v.key.page))
	if !strings.Contains(flags, " dd") || !strings.Contains(flags, " lo") {
		t.Errorf("the page of the key may be swapped or dumped: %q", flags)
	}
	v.Lock()
	for what, s := range secrets {
		if n := found(t, s); n != 0 {
			t.Errorf("%s is still in memory %d times after locking", what, n)
		}
	}
	t.Logf("copies of passwords left: %d", found(t, invert([]byte("that is long enough"))))
}

func smaps(t *testing.T, at int64) string {
	b, err := os.ReadFile("/proc/self/smaps")
	must(t, err)
	in := false
	for l := range strings.Lines(string(b)) {
		var from, to int64
		if n, _ := fmt.Sscanf(l, "%x-%x ", &from, &to); n == 2 {
			in = from <= at && at < to
		}
		if in && strings.HasPrefix(l, "VmFlags:") {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

func TestHarden(t *testing.T) {
	was, _ := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
	defer unix.Prctl(unix.PR_SET_DUMPABLE, uintptr(was), 0, 0, 0)
	Harden()
	if n, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0); n != 0 || err != nil {
		t.Errorf("%d %v", n, err)
	}
}
