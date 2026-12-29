package disk

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Several windows count in one file while others read it.
func TestMany(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "count")
	const windows, each = 4, 25
	var write, read sync.WaitGroup
	over := make(chan struct{})
	for range 3 {
		read.Go(func() {
			for {
				select {
				case <-over:
					return
				case <-time.After(time.Millisecond): // still far more often than the program
				}
				data, err := Read(path)
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if _, bad := strconv.Atoi(string(data)); err != nil || bad != nil {
					t.Errorf("%q %v", data, err)
					return
				}
			}
		})
	}
	for range windows {
		write.Go(func() {
			for range each {
				if err := Update(path, func(old []byte) ([]byte, error) {
					n, _ := strconv.Atoi(string(old))
					return []byte(strconv.Itoa(n + 1)), nil
				}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	write.Wait()
	close(over)
	read.Wait()
	if data, err := Read(path); err != nil || string(data) != strconv.Itoa(windows*each) {
		t.Errorf("%q %v", data, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

// Another program holds the file for a while, or for good.
func TestHeld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	os.WriteFile(path, []byte("old"), 0o600)
	to := func(s string) func([]byte) ([]byte, error) {
		return func([]byte) ([]byte, error) { return []byte(s), nil }
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, func() { f.Close() })
	if err := Update(path, to("new")); err != nil {
		t.Error(err)
	}
	if data, _ := Read(path); string(data) != "new" {
		t.Errorf("%q", data)
	}
	if err := Update(path, func([]byte) ([]byte, error) { return nil, os.ErrInvalid }); err != os.ErrInvalid {
		t.Error(err)
	}
	if data, _ := Read(path); string(data) != "new" {
		t.Errorf("%q", data)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

func TestInterruptedReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Write(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	interrupted := errors.New("interrupted before commit")
	err := Update(path, func([]byte) ([]byte, error) { return []byte("incomplete"), interrupted })
	if !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	if err := ReplaceIf(path, []byte("first"), []byte("second")); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceIf(path, []byte("first"), nil); err == nil {
		t.Fatal("stale restore removed newer data")
	}
	if got, err := Read(path); err != nil || string(got) != "second" {
		t.Fatal(string(got), err)
	}
	if err := ReplaceIf(path, []byte("second"), nil); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) > 0 {
		t.Fatal("temporary file or lock remains", files, err)
	}
}

func TestGlobLiteralFolder(t *testing.T) {
	parent := t.TempDir()
	for _, name := range []string{"USB [1]", "USB 1"} {
		dir := filepath.Join(parent, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "file.ini"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(parent, "USB [1]")
	got, err := Glob(dir, "*.ini")
	if err != nil || len(got) != 1 || got[0] != filepath.Join(dir, "file.ini") {
		t.Fatalf("wrong profile %v, %v", got, err)
	}
}

// Slow is not dead: nobody takes the lock of a window that still writes.
func TestSlowWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	os.WriteFile(path, []byte("0"), 0o600)
	in, on, done := make(chan bool), make(chan bool), make(chan error, 1)
	go func() {
		done <- Update(path, func(old []byte) ([]byte, error) { close(in); <-on; return append(old, 'A'), nil })
	}()
	<-in
	// As if it had begun long ago.
	long := time.Now().Add(-time.Hour)
	os.Chtimes(path+".lock", long, long)
	add := func() error { return Update(path, func(old []byte) ([]byte, error) { return append(old, 'B'), nil }) }
	if err := add(); err == nil {
		t.Error("two wrote at the same time")
	}
	close(on)
	if err := <-done; err != nil {
		t.Error(err)
	}
	if err := add(); err != nil {
		t.Error(err)
	}
	if data, _ := Read(path); string(data) != "0AB" {
		t.Errorf("%q", data)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

// What a crash, or an earlier version, has left does not keep anybody waiting.
func TestOldLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	os.WriteFile(path+".lock", nil, 0o600)
	begin := time.Now()
	if err := Write(path, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(begin); d > time.Second {
		t.Error("waited", d)
	}
}
