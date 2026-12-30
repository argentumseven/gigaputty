package transport

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Full keys use standard @revoked records. For a fingerprint without a known
// key blob keep a profile-only extension in a comment. Never interpret an
// arbitrary comment in the user's external OpenSSH file as a local decision.
const digestMarker = "# gigaputty-revoked "

func validFingerprint(fp string) bool {
	raw, ok := strings.CutPrefix(fp, "SHA256:")
	if !ok || len(raw) != 43 {
		return false
	}
	b, err := base64.RawStdEncoding.Strict().DecodeString(raw)
	return err == nil && len(b) == 32
}

func digestBlock(line []byte) (fp, note string, ok bool) {
	line = bytes.TrimSpace(line)
	if !bytes.HasPrefix(line, []byte(digestMarker)) {
		return "", "", false
	}
	fp, note, _ = strings.Cut(string(line[len(digestMarker):]), " ")
	return fp, note, true
}

// BlockTarget carries the exact fingerprint displayed at confirmation.
// Prefer a full public key when one is available.
type BlockTarget struct {
	SHA256, PublicKey string
}

// RevocationCandidate is display metadata only. Imported host patterns and
// comments never become grants, block scope or notes.
type RevocationCandidate struct {
	BlockTarget
	Origin, KeyType string
	Unmarked        bool
}

// ParseRevocations is all-or-nothing. Unknown lines must never quietly turn
// a partial list into an apparent success. Avoid echoing pasted secrets.
func ParseRevocations(text string) ([]RevocationCandidate, error) {
	if len(text) > 1<<20 || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, errors.New("use a UTF-8 text list up to 1 MiB")
	}
	var out []RevocationCandidate
	n := 0
	for line := range strings.SplitSeq(strings.TrimPrefix(text, "\ufeff"), "\n") {
		n++
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(out) >= 2048 || len(line) > 16<<10 {
			return nil, errors.New("use up to 2,048 entries with at most 16 KiB per line")
		}
		if strings.Contains(line, "PRIVATE KEY") {
			return nil, fmt.Errorf("line %d contains private key material. Use public keys only", n)
		}
		if validFingerprint(line) {
			out = append(out, RevocationCandidate{BlockTarget: BlockTarget{SHA256: line}, Origin: "Fingerprint", KeyType: "Unknown"})
			continue
		}
		origin, unmarked := "Public key", false
		key, err := parseSSHPublicKey(line)
		if err != nil {
			marker, hosts, k, _, _, e := ssh.ParseKnownHosts([]byte(line))
			_, cert := k.(*ssh.Certificate)
			_, x509 := k.(*ssh.X509Key)
			if e != nil || cert || x509 || marker != "" && marker != "revoked" && marker != "cert-authority" {
				return nil, fmt.Errorf("line %d needs a full SHA256: fingerprint, OpenSSH public key or known_hosts entry", n)
			}
			origin = strings.Join(hosts, ",")
			if !hostPatterns.MatchString(origin) && !strings.HasPrefix(origin, "|1|") {
				return nil, fmt.Errorf("line %d has an unsupported host pattern or key options", n)
			}
			unmarked = marker != "revoked"
			if marker == "cert-authority" {
				origin = "CA · " + origin
			}
			key = k
		}
		out = append(out, RevocationCandidate{
			BlockTarget: BlockTarget{SHA256: fingerprintSHA256(key.Marshal()), PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))},
			Origin:      origin, KeyType: key.Type(), Unmarked: unmarked,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("no keys to review. Use one public key or full SHA256: fingerprint per line")
	}
	return out, nil
}

// HostEdit allows just one kind of change. Deletion and removal of blocks
// are row-scoped. Only revocation expands to every grant for a fingerprint.
type HostEdit struct {
	Delete, Unblock []KnownHost
	Revoke          []BlockTarget
	Reason          string
}

func blockNote(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) > 256 || strings.IndexFunc(reason, unicode.IsControl) >= 0 {
		return "", errors.New("use one line of at most 256 bytes for the reason")
	}
	note := time.Now().UTC().Format(time.RFC3339)
	if reason != "" {
		note += " " + reason
	}
	return note, nil
}

func blockLine(source string, key ssh.PublicKey, note string) string {
	return "@revoked " + source + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + " " + note
}

// Edit compares the exact reviewed snapshot inside the cross-window file lock.
// Even Forget all must not delete a grant saved after the confirmation opened.
func (h *HostStore) Edit(reviewed []KnownHost, edit HostEdit) error {
	removing := len(edit.Unblock) > 0
	rows := edit.Delete
	if removing {
		if len(rows) > 0 {
			return errors.New("remove blocks separately from deleting keys")
		}
		rows = edit.Unblock
	}
	if (len(rows) > 0) == (len(edit.Revoke) > 0) {
		return errors.New("choose one host key action")
	}
	selected := make(map[KnownHost]bool, len(rows))
	for _, row := range rows {
		if row.Revoked != removing || selected[row] {
			return errTrustChanged
		}
		selected[row] = true
	}
	note, err := blockNote(edit.Reason)
	if err != nil {
		return err
	}
	keys := make(map[string]ssh.PublicKey, len(edit.Revoke))
	for _, b := range edit.Revoke {
		if _, dup := keys[b.SHA256]; dup || !validFingerprint(b.SHA256) {
			return errTrustChanged
		}
		var k ssh.PublicKey
		if b.PublicKey != "" {
			k, err = parseSSHPublicKey(b.PublicKey)
			if err != nil || fingerprintSHA256(k.Marshal()) != b.SHA256 {
				return errTrustChanged
			}
		}
		keys[b.SHA256] = k
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
		sources := make(map[string]string)
		var current []KnownHost
		already := false
		out := editHosts(old, func(row KnownHost, key ssh.PublicKey, line string) string {
			current = append(current, row)
			if selected[row] {
				delete(selected, row)
				return ""
			}
			if _, hit := keys[row.SHA256]; hit {
				if row.Revoked {
					already = true
				}
				keys[row.SHA256] = key
				if sources[row.SHA256] == "" {
					sources[row.SHA256] = row.Hosts
				}
				return ""
			}
			return line
		})
		if !slices.Equal(current, reviewed) || len(selected) > 0 || already {
			return nil, errTrustChanged
		}
		for _, b := range edit.Revoke {
			line := digestMarker + b.SHA256 + " " + note
			if k := keys[b.SHA256]; k != nil {
				source := sources[b.SHA256]
				if source == "" {
					source = "*"
				}
				line = blockLine(source, k, note)
			}
			out = withLine(out, line)
		}
		return out, nil
	})
}
