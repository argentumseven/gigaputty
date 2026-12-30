package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLogRecoveryRequiresVerifiedPrefix(t *testing.T) {
	p, err := CreateUser(t.TempDir(), "Operator", "", ring())
	must(t, err)
	defer p.Close()
	dir := filepath.Join(p.Directory(), "logs")
	must(t, os.MkdirAll(dir, 0700))
	src := filepath.Join(dir, "switch.cast")
	f, err := os.OpenFile(src, os.O_CREATE|os.O_EXCL|os.O_RDWR|os.O_APPEND, 0600)
	must(t, err)
	l, err := p.Log(f, 0)
	must(t, err)
	header := l.Size()
	_, err = l.Write([]byte("first\n"))
	must(t, err)
	first := l.Size()
	_, err = l.Write([]byte("second\n"))
	must(t, err)
	l.Close()
	must(t, f.Close())
	good, err := os.ReadFile(src)
	must(t, err)
	changed := func(i int) []byte { b := bytes.Clone(good); b[i] ^= 1; return b }
	for _, x := range []struct {
		name        string
		data        []byte
		recoverable bool
	}{
		{"partial length", good[:first+2], true},
		{"partial body", good[:len(good)-1], true},
		{"no complete entry", good[:header+6], false},
		{"bad first record", changed(int(first) - 1), false},
		{"bad complete final record", changed(len(good) - 1), false},
		{"bad header", changed(int(header) - 1), false},
		{"invalid frame size", append(bytes.Clone(good[:first]), 0, 0, 0, 0), false},
	} {
		t.Run(x.name, func(t *testing.T) {
			must(t, os.WriteFile(src, x.data, 0600))
			if b, err := p.ReadSelected(src); err == nil || len(b) > 0 || errors.Is(err, ErrIncompleteLog) != x.recoverable {
				t.Fatalf("normal read %v, length %d", err, len(b))
			}
			dst := filepath.Join(t.TempDir(), "recovered.txt")
			if err := p.ExportCopy(src, dst); err == nil || errors.Is(err, ErrIncompleteLog) != x.recoverable {
				t.Fatal("ordinary export", err)
			}
			if _, err := os.Stat(dst); !os.IsNotExist(err) {
				t.Fatal("ordinary export left plaintext")
			}
			f, err := os.OpenFile(src, os.O_RDWR|os.O_APPEND, 0600)
			must(t, err)
			w, err := p.Log(f, int64(len(x.data)))
			if err == nil || w != nil || errors.Is(err, ErrIncompleteLog) != x.recoverable {
				t.Error("append accepted damaged log", err)
			}
			must(t, f.Close())
			err = p.RecoverLog(src, dst)
			if x.recoverable {
				must(t, err)
				got, err := os.ReadFile(dst)
				must(t, err)
				if string(got) != recoveryNotice+"first\n" {
					t.Errorf("recovered %q", got)
				}
				if p.RecoverLog(src, dst) == nil || p.RecoverLog(src, dst+".cast") == nil || p.RecoverLog(src, filepath.Join(dir, "partial.txt")) == nil {
					t.Fatal("unsafe export destination accepted")
				}
			} else if err == nil {
				t.Fatal("accepted damaged log")
			} else if _, err := os.Stat(dst); !os.IsNotExist(err) {
				t.Fatal("left failed recovery")
			}
			after, err := os.ReadFile(src)
			must(t, err)
			if !bytes.Equal(x.data, after) {
				t.Error("source modified")
			}
		})
	}
	must(t, os.WriteFile(src, good, 0600))
	if p.RecoverLog(src, filepath.Join(t.TempDir(), "complete.txt")) == nil {
		t.Fatal("intact log treated as damaged")
	}
}
