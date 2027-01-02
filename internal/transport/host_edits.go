package transport

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/knownhosts"
)

var errTrustChanged = errors.New("the known hosts changed. Refresh and review the key again")

// Parse one physical line at a time. Never let a malformed line shift the
// line numbers used to identify an entry in the review window.
func hostEntry(n int, line []byte) (KnownHost, ssh.PublicKey) {
	if fp, note, ok := digestBlock(line); ok && validFingerprint(fp) {
		return KnownHost{Line: n, Hosts: "*", KeyType: "Fingerprint", SHA256: fp, Revoked: true, Note: note}, nil
	}
	marker, hosts, key, comment, _, err := ssh.ParseKnownHosts(line)
	if err != nil || marker != "" && marker != "cert-authority" && marker != "revoked" {
		return KnownHost{}, nil
	}
	if c, ok := key.(*ssh.Certificate); ok {
		key = c.Key
	}
	item := KnownHost{Line: n, Hosts: strings.Join(hosts, ","), KeyType: key.Type(), SHA256: fingerprintSHA256(key.Marshal()), Authority: marker == "cert-authority", Revoked: marker == "revoked"}
	if item.Revoked {
		item.Note = comment
	}
	return item, key
}

// Keep comments, blank lines and unrecognized entries in their original form.
func editHosts(data []byte, edit func(KnownHost, ssh.PublicKey, string) string) []byte {
	var out strings.Builder
	n := 0
	for raw := range bytes.SplitAfterSeq(data, []byte{'\n'}) {
		n++
		row, key := hostEntry(n, raw)
		if row.Line == 0 {
			out.Write(raw)
			continue
		}
		out.WriteString(edit(row, key, string(raw)))
	}
	return []byte(out.String())
}

func withLine(data []byte, line string) []byte {
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	return append(append(data, line...), '\n')
}

// Update holds the cross-window file lock. Compare the reviewed entry inside
// that transaction, including its role, addresses and fingerprint.
func (h *HostStore) changeEntry(want KnownHost, action, reason string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
		var selected ssh.PublicKey
		found := false
		out := editHosts(old, func(row KnownHost, key ssh.PublicKey, line string) string {
			if row == want {
				selected = key
				found = true
				return ""
			}
			return line
		})
		if !found {
			return nil, errTrustChanged
		}
		switch action {
		case "forget":
			if want.Revoked {
				return nil, errors.New("use Remove block to remove a revocation")
			}
		case "unblock":
			if !want.Revoked {
				return nil, errTrustChanged
			}
		case "revoke":
			if want.Revoked {
				return nil, errTrustChanged
			}
			return blockKey(old, want.Hosts, selected, reason)
		default:
			return nil, errors.New("unknown host key action")
		}
		return out, nil
	})
}

// OpenSSH revocations apply to the key everywhere, even when the line names
// one host. Remove every local grant for that key. Lifting a block later must
// not silently restore those grants.
func blockKey(old []byte, source string, key ssh.PublicKey, reason string) ([]byte, error) {
	note, err := blockNote(reason)
	if err != nil {
		return nil, err
	}
	if source == "" || strings.ContainsAny(source, " \t\r\n") {
		return nil, errors.New("invalid host name")
	}
	already := false
	fp := fingerprintSHA256(key.Marshal())
	out := editHosts(old, func(row KnownHost, _ ssh.PublicKey, line string) string {
		if row.SHA256 == fp {
			already = already || row.Revoked
			return ""
		}
		return line
	})
	if already {
		return nil, errors.New("this public key is already revoked in this profile")
	}
	return withLine(out, blockLine(source, key, note)), nil
}

func (h *HostStore) Revoke(row KnownHost, reason string) error {
	return h.changeEntry(row, "revoke", reason)
}
func (h *HostStore) Unblock(row KnownHost) error { return h.changeEntry(row, "unblock", "") }
func (h *HostStore) Forget(row KnownHost) error  { return h.changeEntry(row, "forget", "") }

// ClearSSH leaves X.509 authorities and revocations alone.
func (h *HostStore) ClearSSH(authorities bool) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	err := h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
		return editHosts(old, func(row KnownHost, _ ssh.PublicKey, line string) string {
			if row.Revoked || row.Authority && !authorities {
				return line
			}
			n++
			return ""
		}), nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

func reviewedKeys(keys []ssh.PublicKey) []string {
	var ids []string
	for _, k := range keys {
		// The same key can stand in both files.
		if id := k.Type() + " " + fingerprintSHA256(k.Marshal()); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// A profile can change in another window while the prompt is on screen.
// Check the reviewed identities again, even for a one-time decision.
func (h *HostStore) recheck(addr string, key ssh.PublicKey, before []string) error {
	source, current, block, err := h.inspectHost(addr, key)
	if err != nil {
		return err
	}
	if block != nil {
		return block.failure()
	}
	if source != "" || !slices.Equal(before, reviewedKeys(current)) {
		return errTrustChanged
	}
	return nil
}

// Replace just one literal address and algorithm in one transaction. A second
// key of the same type and patterns need an explicit review. What stands in the
// user's own ~/.ssh/known_hosts stays there, and the question says so.
func (h *HostStore) remember(addr string, key ssh.PublicKey, before []string) error {
	host := knownhosts.Normalize(addr)
	if strings.ContainsAny(host, "*?!,|# \t\r\n") {
		return errors.New("cannot store a host pattern as a server")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
		if err := h.recheck(addr, key, before); err != nil {
			return nil, err
		}
		_, own, _, err := (&HostStore{Profile: h.Profile, Path: h.Path}).inspectHost(addr, key)
		if err != nil {
			return nil, err
		}
		var previous string
		for _, id := range reviewedKeys(own) {
			if strings.HasPrefix(id, key.Type()+" ") {
				if previous != "" && id != previous {
					return nil, errors.New("several keys match this address. Review them in Known hosts before replacing a key")
				}
				previous = id
			}
		}
		replaced := false
		if previous != "" {
			old = editHosts(old, func(row KnownHost, k ssh.PublicKey, line string) string {
				if row.Authority || row.Revoked || row.KeyType != key.Type() {
					return line
				}
				names := strings.Split(row.Hosts, ",")
				if !slices.Contains(names, host) {
					return line
				}

				if row.KeyType+" "+row.SHA256 != previous {
					return line
				}
				replaced = true
				names = slices.DeleteFunc(names, func(v string) bool { return v == host })
				if len(names) == 0 {
					return ""
				}
				return strings.Replace(line, row.Hosts, strings.Join(names, ","), 1)
			})
			if !replaced {
				return nil, fmt.Errorf("the old key for %s cannot be replaced here. Check known_hosts and any matching patterns", addr)
			}
		}

		return withLine(old, knownhosts.Line([]string{addr}, key)), nil
	})
}

// ReadBlockKey accepts a single public key. Options, private keys and
// certificates require separate handling. The comment never enters storage.
func ReadBlockKey(text string) (KnownHost, error) {
	k, err := parseSSHPublicKey(text)
	if err != nil {
		return KnownHost{}, err
	}
	return KnownHost{KeyType: k.Type(), SHA256: fingerprintSHA256(k.Marshal())}, nil
}

func parseSSHPublicKey(text string) (ssh.PublicKey, error) {
	text = strings.TrimSpace(text)
	if len(text) > 16<<10 || strings.ContainsAny(text, "\r\n") {
		return nil, errors.New("paste one OpenSSH public key on a single line")
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(text))
	if err != nil || len(options) != 0 || len(rest) > 0 {
		return nil, errors.New("paste one public key beginning with its type, such as ssh-ed25519")
	}
	if _, ok := key.(*ssh.Certificate); ok {
		return nil, errors.New("use the underlying public key or the public key of the issuing authority")
	}
	if _, ok := key.(*ssh.X509Key); ok {
		return nil, errors.New("manage X.509 revocation lists in Certificates")
	}
	return key, nil
}

// RevokePublic works before the first connection, without first granting trust.
func (h *HostStore) RevokePublic(text, fingerprint, reason string) error {
	key, err := parseSSHPublicKey(text)
	if err != nil {
		return err
	}
	if fingerprintSHA256(key.Marshal()) != fingerprint {
		return errTrustChanged
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
		return blockKey(old, "*", key, reason)
	})
}
