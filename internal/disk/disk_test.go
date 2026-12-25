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

func TestHold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "run")
	release, held, err := Hold(path)
	if err != nil || !held {
		t.Fatal(held, err)
	}
	if _, twice, err := Hold(path); twice || err != nil {
		t.Error("held twice", err)
	}
	release()
	release, held, err = Hold(path)
	if err != nil || !held {
		t.Fatal("not given back", err)
	}
	release()
}
