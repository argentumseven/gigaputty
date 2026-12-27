package transport

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/md5"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/knownhosts"
)

// HostStore remembers server identities in OpenSSH known_hosts format. The
// user's own ~/.ssh/known_hosts is consulted but never written.
type HostStore struct {
	Profile     *vault.Profile
	Path        string
	System      string
	Authorities string // folder of the X.509 authorities that the user added
	mu          sync.Mutex
}

// KnownHost is one stored entry.
type KnownHost struct {
	Line    int    `json:"line"`
	Hosts   string `json:"hosts"`
	KeyType string `json:"keyType"`
	SHA256  string `json:"sha256"`
	// Authority signs the keys of servers, so that they need no question.
	Authority bool `json:"authority,omitempty"`
	Revoked   bool `json:"revoked,omitempty"`
}

// Fingerprints of a key blob.
func fingerprintSHA256(blob []byte) string {
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

func fingerprintMD5(blob []byte) string {
	sum := md5.Sum(blob)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = hex.EncodeToString([]byte{b})
	}
	return strings.Join(parts, ":")
}

func (h *HostStore) files() (out []string) {
	for _, f := range []string{h.Path, h.System} {
		if f == "" {
			continue
		}
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			out = append(out, f)
		}
	}
	return out
}

// lookup returns the trusted keys for addr. It reads line by line so that one
// malformed or unsupported line does not disable host key checking. A file that
// cannot be read is an error, because a changed key would look like a new one.
func (h *HostStore) lookup(addr string, key ssh.PublicKey) (trusted bool, known []ssh.PublicKey, revoked bool, failed error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = addr, "22"
	}
	remote := &net.TCPAddr{IP: net.IPv4zero}
	fmt.Sscan(port, &remote.Port)
	probe := key
	if probe == nil {
		probe = placeholderKey{}
	}
	for _, f := range h.files() {
		cb, err := h.callback(f)
		if err != nil {
			return false, nil, false, fmt.Errorf("the known hosts cannot be read: %w", err)
		}
		err = cb(net.JoinHostPort(host, port), remote, probe)
		var ke *knownhosts.KeyError
		var re *knownhosts.RevokedError
		switch {
		case err == nil:
			trusted = true
		case errors.As(err, &re):
			revoked = true
		case errors.As(err, &ke):
			for _, w := range ke.Want {
				known = append(known, w.Key)
			}
		}
	}
	return trusted, known, revoked, nil
}

func (h *HostStore) callback(file string) (ssh.HostKeyCallback, error) {
	read := os.ReadFile
	if file == h.Path {
		read = h.Profile.Read
	}
	data, err := read(file)
	if err != nil {
		return nil, err
	}
	if cb, err := knownhosts.NewReader(bytes.NewReader(data), file); err == nil {
		return cb, nil
	}
	// Preserve support for OpenSSH files containing unsupported key types,
	// without materializing a decrypted copy in the system temp directory.
	var valid bytes.Buffer
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		if _, _, _, _, _, err := ssh.ParseKnownHosts(line); err == nil {
			valid.Write(line)
			valid.WriteByte('\n')
		}
	}
	return knownhosts.NewReader(&valid, file)
}

type placeholderKey struct{}

func (placeholderKey) Type() string                        { return "none" }
func (placeholderKey) Marshal() []byte                     { return []byte("none") }
func (placeholderKey) Verify([]byte, *ssh.Signature) error { return errors.New("placeholder") }

func (h *HostStore) append(addr string, key ssh.PublicKey) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.appendLine(knownhosts.Line([]string{addr}, key))
}

func (h *HostStore) appendLine(line string) error {
	return h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
		// A file that was edited by hand may lack the last line break.
		if len(old) > 0 && old[len(old)-1] != '\n' {
			old = append(old, '\n')
		}
		return append(append(old, line...), '\n'), nil
	})
}

// Add stores a line of a known_hosts file, unless it is there already. A key
// that contradicts a stored one is refused.
func (h *HostStore) Add(line string) error {
	marker, hosts, key, _, _, err := ssh.ParseKnownHosts([]byte(line))
	if err != nil || marker != "" {
		return errors.New("cannot read the entry")
	}
	for _, host := range hosts {
		addr := host
		if _, _, err := net.SplitHostPort(host); err != nil {
			addr = net.JoinHostPort(strings.Trim(host, "[]"), "22")
		}
		trusted, known, revoked, err := h.lookup(addr, key)
		if err != nil {
			return err
		}
		if trusted {
			continue
		}
		if revoked || slices.ContainsFunc(known, func(k ssh.PublicKey) bool { return k.Type() == key.Type() }) {
			return errors.New("another key is stored already")
		}
		if err := h.append(addr, key); err != nil {
			return err
		}
	}
	return nil
}

// forget drops all plain entries for addr from our own file.
func (h *HostStore) forget(addr string) error {
	want := knownhosts.Normalize(addr)
	return h.rewrite(func(_ int, hosts []string) bool { return !slices.Contains(hosts, want) })
}

func (h *HostStore) rewrite(keep func(line int, hosts []string) bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := os.Stat(h.Path); os.IsNotExist(err) {
		return nil
	}
	return h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
		var out bytes.Buffer
		for i, line := range strings.SplitAfter(string(old), "\n") {
			if _, hosts, _, _, _, err := ssh.ParseKnownHosts([]byte(line)); err == nil && !keep(i+1, hosts) {
				continue
			}
			out.WriteString(line)
		}
		return out.Bytes(), nil
	})
}

// List returns our own entries.
func (h *HostStore) List() ([]KnownHost, error) {
	data, err := h.Profile.Read(h.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return []KnownHost{}, nil
		}
		return nil, err
	}
	out := []KnownHost{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 1<<20)
	for n := 1; sc.Scan(); n++ {
		marker, hosts, key, _, _, err := ssh.ParseKnownHosts(sc.Bytes())
		if err != nil {
			continue
		}
		out = append(out, KnownHost{Line: n, Hosts: strings.Join(hosts, ","), KeyType: key.Type(), SHA256: fingerprintSHA256(key.Marshal()), Authority: marker == "cert-authority", Revoked: marker == "revoked"})
	}
	return out, sc.Err()
}

// Remove deletes the entry at line, if it still holds the given fingerprint.
func (h *HostStore) Remove(line int, sha256 string) error {
	list, err := h.List()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(k KnownHost) bool { return k.Line == line && k.SHA256 == sha256 }) {
		return errors.New("the entry has changed, reload the list")
	}
	return h.rewrite(func(n int, _ []string) bool { return n != line })
}

// Clear forgets all servers and returns how many entries there were. Revoked
// keys stay, because forgetting them would make them acceptable again.
func (h *HostStore) Clear(authorities bool) (int, error) {
	list, err := h.List()
	if err != nil {
		return 0, err
	}
	n := 0
	drop := map[int]bool{}
	for _, k := range list {
		if !k.Revoked && (authorities || !k.Authority) {
			drop[k.Line] = true
			n++
		}
	}
	if err := h.rewrite(func(line int, _ []string) bool { return !drop[line] }); err != nil || !authorities {
		return n, err
	}
	x509, err := h.ListX509()
	if err != nil {
		return n, err
	}
	for _, x := range x509 {
		if err := h.RemoveX509(x.ID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

var hostPatterns = regexp.MustCompile(`^!?[\w.:*?\[\]-]+(,!?[\w.:*?\[\]-]+)*$`)

// AddAuthority trusts the servers that match the patterns as soon as their key
// is signed by this one. Patterns are like *.example.com,10.0.*.
func (h *HostStore) AddAuthority(patterns, key string) error {
	patterns = strings.Join(strings.FieldsFunc(patterns, func(r rune) bool { return r == ',' || r == ' ' }), ",")
	if !hostPatterns.MatchString(patterns) {
		return errors.New("enter the servers this authority may vouch for, for example *.example.com")
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(key)))
	if err != nil {
		return errors.New("this is not a public key. It starts with its type, for example ssh-ed25519")
	}
	if _, ok := pub.(*ssh.Certificate); ok {
		return errors.New("this is a certificate, but the public key of the authority is needed")
	}
	// A plain name only stands for port 22.
	for _, p := range strings.Split(patterns, ",") {
		if !strings.Contains(p, "[") {
			bare, no := strings.CutPrefix(p, "!")
			if no {
				patterns += ",![" + bare + "]:*"
			} else {
				patterns += ",[" + bare + "]:*"
			}
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.appendLine("@cert-authority " + patterns + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))))
}

// hasAuthority reports whether any authority is trusted.
func (h *HostStore) hasAuthority() bool {
	for _, f := range h.files() {
		read := os.ReadFile
		if f == h.Path {
			read = h.Profile.Read
		}
		if data, err := read(f); err == nil && bytes.Contains(data, []byte("@cert-authority")) {
			return true
		}
	}
	return false
}

func keyBits(key ssh.PublicKey) int {
	if ck, ok := key.(ssh.CryptoPublicKey); ok {
		switch k := ck.CryptoPublicKey().(type) {
		case *rsa.PublicKey:
			return k.N.BitLen()
		case *ecdsa.PublicKey:
			return k.Curve.Params().BitSize
		}
	}
	switch key.Type() {
	case ssh.KeyAlgoED25519:
		return 256
	case ssh.KeyAlgoED448:
		return 456
	case ssh.InsecureKeyAlgoDSA:
		return 1024
	}
	return 0
}

var errKeyRevoked = errors.New("the server's host key is marked as revoked")

// check verifies key for addr, asking the user when it is not known.
func (h *HostStore) check(ctx context.Context, o *Options, addr string, key ssh.PublicKey) error {
	var shown *ServerCertificate
	if x, ok := key.(*ssh.X509Key); ok {
		key = x.Key()
		_, _, revoked, err := h.lookup(addr, key)
		if err != nil {
			return err
		}
		if revoked {
			return errKeyRevoked
		}
		if shown, err = h.checkX509(o.Settings, addr, x); err != nil {
			return err
		}
		if shown == nil {
			return nil
		}
	}
	if cert, ok := key.(*ssh.Certificate); ok {
		_, _, revoked, err := h.lookup(addr, cert.SignatureKey)
		if err != nil {
			return err
		}
		if revoked {
			return errors.New("the authority behind the server's host key is marked as revoked")
		}
		if _, _, revoked, err = h.lookup(addr, cert.Key); err != nil {
			return err
		}
		if trusted, _, _, err := h.lookup(addr, key); err != nil {
			return err
		} else if trusted && !revoked {
			return nil
		}
		key = cert.Key // without a trusted authority only the key itself counts
	}
	trusted, known, revoked, err := h.lookup(addr, key)
	if err != nil {
		return err
	}
	if revoked {
		return errKeyRevoked
	}
	if trusted {
		return nil
	}
	q := HostKeyQuestion{
		Host: addr, KeyType: key.Type(), Bits: keyBits(key),
		SHA256: fingerprintSHA256(key.Marshal()), MD5: fingerprintMD5(key.Marshal()),
		Changed: len(known) > 0, Certificate: shown,
	}
	for _, k := range known {
		q.Known = append(q.Known, k.Type()+" "+fingerprintSHA256(k.Marshal()))
	}
	if key.Type() == ssh.InsecureKeyAlgoDSA {
		q.Weak = "DSA keys are obsolete"
	} else if key.Type() == ssh.KeyAlgoRSA && q.Bits < 2048 {
		q.Weak = fmt.Sprintf("a %d-bit RSA key can be forged by a determined attacker", q.Bits)
	}
	d, err := o.Prompter.HostKey(ctx, q)
	if err != nil {
		return err
	}
	switch d {
	case Always:
		if q.Changed {
			if err := h.forget(addr); err != nil {
				return err
			}
		}
		return h.append(addr, key)
	case Once:
		return nil
	}
	return errors.New("the host key was not accepted")
}

// preferKnown moves the algorithms of already trusted keys to the front, so a
// server with several keys presents the one that can be verified.
func (h *HostStore) preferKnown(settings *model.Settings, addr string, algos []string) []string {
	_, known, _, _ := h.lookup(addr, nil) // check tells what is wrong
	signed, x509 := h.hasAuthority(), h.usesX509(settings)
	if len(known) == 0 && !signed && !x509 {
		return algos
	}
	match := func(a string) bool {
		if signed && strings.Contains(a, "-cert-") || x509 && ssh.IsX509(a) {
			return true
		}
		return slices.ContainsFunc(known, func(k ssh.PublicKey) bool {
			t := k.Type()
			return a == t || t == ssh.KeyAlgoRSA && (a == ssh.KeyAlgoRSASHA256 || a == ssh.KeyAlgoRSASHA512)
		})
	}
	var first, rest []string
	for _, a := range algos {
		if match(a) {
			first = append(first, a)
		} else {
			rest = append(rest, a)
		}
	}
	return append(first, rest...)
}

func (h *HostStore) checkCertificate(ctx context.Context, o *Options, cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("no certificate")
	}
	t, err := h.trustFor(o.Settings, true)
	if err != nil {
		return err
	}
	var stapled [][]byte
	if len(cs.OCSPResponse) > 0 {
		stapled = append(stapled, cs.OCSPResponse)
	}
	var revoked errRevoked
	if err = t.check(o.Session.Host, cs.PeerCertificates, stapled, time.Now()); err == nil {
		return nil
	} else if errors.As(err, &revoked) {
		return Failure{revoked.text, err}
	}
	key, err := ssh.NewPublicKey(cs.PeerCertificates[0].PublicKey)
	if err != nil {
		return err
	}
	return h.check(ctx, o, sessionAddr(o.Session), key)
}
