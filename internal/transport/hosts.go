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
	"crypto/x509"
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
	Profile       *vault.Profile
	Path          string
	System        string
	Authorities   string // folder of the X.509 authorities that the user added
	OnTrustChange func() // a connection saved or blocked a presented key
	mu            sync.Mutex
	asking        sync.Mutex
	open          map[*openQuestion]bool
}

// openQuestion is about a key that nobody has decided on yet.
type openQuestion struct {
	addr string
	key  ssh.PublicKey
	end  func()
}

// question returns the context to ask in. It ends when another tab trusts or
// blocks that very key, so that one answer does for all.
func (h *HostStore) question(ctx context.Context, addr string, key ssh.PublicKey) (context.Context, func()) {
	ctx, end := context.WithCancel(ctx)
	q := &openQuestion{addr, key, end}
	h.asking.Lock()
	defer h.asking.Unlock()
	if h.open == nil {
		h.open = map[*openQuestion]bool{}
	}
	h.open[q] = true
	return ctx, func() {
		end()
		h.asking.Lock()
		defer h.asking.Unlock()
		delete(h.open, q)
	}
}

func (h *HostStore) trustChanged() {
	if h.OnTrustChange != nil {
		h.OnTrustChange()
	}
	h.asking.Lock()
	defer h.asking.Unlock()
	for q := range h.open {
		if source, _, block, err := h.inspectHost(q.addr, q.key); err == nil && (source != "" || block != nil) {
			q.end()
		}
	}
}

// KnownHost is one stored entry.
type KnownHost struct {
	Line    int    `json:"line"`
	Hosts   string `json:"hosts"`
	KeyType string `json:"keyType"`
	SHA256  string `json:"sha256"`
	// Authority signs the keys of servers, so that they need no question.
	Authority bool   `json:"authority,omitempty"`
	Revoked   bool   `json:"revoked,omitempty"`
	Note      string `json:"note,omitempty"`
}

// HostSource records the decision made during this particular handshake.
// Only HostProfile implies a saved host entry in this profile.
type HostSource string

const (
	HostProfile   HostSource = "Profile"
	HostOpenSSH   HostSource = "OpenSSH"
	HostOnce      HostSource = "One-time"
	HostAuthority HostSource = "SSH CA"
	HostX509      HostSource = "X.509"
)

// SSHIdentity is the verified public key, independent of any certificate
// that carried it. It exists only in live connection metadata.
type SSHIdentity struct {
	Address, KeyType, SHA256, PublicKey string
	Source                              HostSource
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
	source, known, block, failed := h.inspectHost(addr, key)
	return source != "", known, block != nil, failed
}

// Report the source only from the trust database. Text supplied by a remote
// host must never be able to open a revocation dialog.
func (h *HostStore) inspectHost(addr string, key ssh.PublicKey) (source HostSource, known []ssh.PublicKey, block *RevokedHostKey, failed error) {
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
		cb, err := h.callback(f, probe)
		if err != nil {
			return "", nil, nil, fmt.Errorf("the known hosts cannot be read: %w", err)
		}
		err = cb(net.JoinHostPort(host, port), remote, probe)
		var ke *knownhosts.KeyError
		var re *knownhosts.RevokedError
		switch {
		case err == nil:
			if f == h.Path {
				source = HostProfile
			} else if source == "" {
				source = HostOpenSSH
			}
		case errors.As(err, &re):
			if block == nil {
				block = &RevokedHostKey{Address: addr, Fingerprint: fingerprintSHA256(probe.Marshal())}
			}
			if f == h.Path {
				block.InProfile = true
			} else {
				block.External = true
			}
		case errors.As(err, &ke):
			for _, w := range ke.Want {
				known = append(known, w.Key)
			}
		}
	}
	return source, known, block, nil
}

func (h *HostStore) callback(file string, probe ssh.PublicKey) (ssh.HostKeyCallback, error) {
	read := os.ReadFile
	if file == h.Path {
		read = h.Profile.Read
	}
	data, err := read(file)
	if err != nil {
		return nil, err
	}
	if file == h.Path && bytes.Contains(data, []byte(digestMarker)) {
		want := fingerprintSHA256(probe.Marshal())
		for line := range bytes.SplitSeq(data, []byte{'\n'}) {
			if fp, _, ok := digestBlock(line); ok {
				if !validFingerprint(fp) {
					return nil, errors.New("invalid fingerprint in the profile revocation list")
				}
				if fp == want {
					return func(string, net.Addr, ssh.PublicKey) error { return &knownhosts.RevokedError{} }, nil
				}
			}
		}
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

// Add stores a line of a known_hosts file, unless it is there already. A key
// that contradicts a stored one is refused.
func (h *HostStore) Add(line string) error {
	marker, hosts, key, _, _, err := ssh.ParseKnownHosts([]byte(line))
	if err != nil || marker != "" {
		return errors.New("cannot read the entry")
	}
	// The list also knows patterns. One key must never count for every server.
	if slices.ContainsFunc(hosts, func(host string) bool { return host == "" || strings.ContainsAny(host, "*?!") }) {
		return errors.New("the entry is not for one server")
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
		if revoked {
			return errKeyRevoked
		}
		if trusted {
			continue
		}
		if slices.ContainsFunc(known, func(k ssh.PublicKey) bool { return k.Type() == key.Type() }) {
			return errors.New("another key is stored already")
		}
		if err := h.remember(addr, key, reviewedKeys(known)); err != nil {
			return err
		}
	}
	return nil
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
		if row, _ := hostEntry(n, sc.Bytes()); row.Line != 0 {
			out = append(out, row)
		}
	}
	return out, sc.Err()
}

// Remove deletes the entry at line, if it still holds the given fingerprint.
func (h *HostStore) Remove(line int, sha256 string) error {
	list, err := h.List()
	if err != nil {
		return err
	}
	for _, row := range list {
		if row.Line == line && row.SHA256 == sha256 {
			return h.Forget(row)
		}
	}
	return errTrustChanged
}

// Clear also handles X.509 authorities during a full trust reset.
func (h *HostStore) Clear(authorities bool) (int, error) {
	n, err := h.ClearSSH(authorities)
	if err != nil || !authorities {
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
	pub, err := parseSSHPublicKey(key)
	if err != nil {
		return err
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
	return h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
		// An OpenSSH revocation applies to every address, even an
		// authority whose host patterns do not include localhost.
		if _, _, revoked, err := h.lookup("localhost:22", pub); err != nil {
			return nil, err
		} else if revoked {
			return nil, errKeyRevoked
		}
		return withLine(old, "@cert-authority "+patterns+" "+strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))), nil
	})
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

// strongEnough refuses keys that can be forged where obsolete encryption is off,
// even those that were trusted before.
func strongEnough(o *Options, key ssh.PublicKey) error {
	if !o.StrongOnly && !o.Maintenance {
		return nil
	}
	switch k := key.(type) {
	case *ssh.X509Key:
		return strongChain(o, k.Chain)
	case *ssh.Certificate:
		if err := strongEnough(o, k.SignatureKey); err != nil {
			return err
		}
		key = k.Key
	}
	if ck, ok := key.(ssh.CryptoPublicKey); ok {
		if r, ok := ck.CryptoPublicKey().(*rsa.PublicKey); ok {
			return strongRSA(r)
		}
	}
	return nil
}

func strongChain(o *Options, chain []*x509.Certificate) error {
	if !o.StrongOnly && !o.Maintenance {
		return nil
	}
	for _, c := range chain {
		if r, ok := c.PublicKey.(*rsa.PublicKey); ok {
			if err := strongRSA(r); err != nil {
				return err
			}
		}
	}
	return nil
}

func strongRSA(k *rsa.PublicKey) error {
	if n := k.N.BitLen(); n < 2048 {
		text := fmt.Sprintf("The server uses a %d-bit RSA key. The encryption policy needs at least 2048 bits.", n)
		return Failure{text, errors.New("the RSA key of the server is too small")}
	}
	return nil
}

var errKeyRevoked = errors.New("the server's host key is marked as revoked")

// RevokedHostKey carries only the public identity and local decision.
type RevokedHostKey struct {
	Address, Fingerprint                        string
	InProfile, External, Authority, JustBlocked bool
}

func (r *RevokedHostKey) Unwrap() error { return errKeyRevoked }

func (r *RevokedHostKey) Error() string {
	what := "SSH host key"
	if r.Authority {
		what = "SSH signing authority"
	}
	source := "this profile"
	if r.External {
		source = "your external ~/.ssh/known_hosts file"
		if r.InProfile {
			source = "both this profile and ~/.ssh/known_hosts"
		}
	}
	text := fmt.Sprintf("Connection blocked. The %s for %s is marked as revoked in %s.\n%s", what, r.Address, source, r.Fingerprint)
	if r.InProfile {
		text += "\nReview it in Settings → Known hosts → Revocation list. Verify the fingerprint independently before choosing Remove block."
	}
	if r.External {
		text += "\nGigaPuTTY cannot remove an external block. Check with the owner of that file."
	}
	return text
}

func (r *RevokedHostKey) failure() error { return Failure{r.Error(), r} }

func (h *HostStore) check(ctx context.Context, o *Options, addr string, key ssh.PublicKey) error {
	return h.checkIdentity(ctx, o, addr, key, nil)
}

func (h *HostStore) checkIdentity(ctx context.Context, o *Options, addr string, key ssh.PublicKey, identity *SSHIdentity) error {
	accept := func(source HostSource, public ssh.PublicKey) error {
		if identity != nil {
			*identity = SSHIdentity{Address: knownhosts.Normalize(addr), KeyType: public.Type(),
				SHA256: fingerprintSHA256(public.Marshal()), Source: source,
				PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public)))}
		}
		return nil
	}
	if err := strongEnough(o, key); err != nil {
		return err
	}
	var shown *ServerCertificate
	if x, ok := key.(*ssh.X509Key); ok {
		key = x.Key()
		_, _, block, err := h.inspectHost(addr, key)
		if err != nil {
			return err
		}
		if block != nil {
			return block.failure()
		}
		if shown, err = h.checkX509(o.Settings, addr, x); err != nil {
			return err
		}
		if shown == nil {
			return accept(HostX509, key)
		}
	}
	if cert, ok := key.(*ssh.Certificate); ok {
		_, _, block, err := h.inspectHost(addr, cert.SignatureKey)
		if err != nil {
			return err
		}
		if block != nil {
			block.Authority = true
			return block.failure()
		}
		if _, _, block, err = h.inspectHost(addr, cert.Key); err != nil {
			return err
		}
		if block != nil {
			return block.failure()
		}
		if trusted, _, _, err := h.lookup(addr, key); err != nil {
			return err
		} else if trusted {
			return accept(HostAuthority, cert.Key)
		}
		key = cert.Key // without a trusted authority only the key itself counts
	}
	source, known, block, err := h.inspectHost(addr, key)
	if err != nil {
		return err
	}
	if block != nil {
		return block.failure()
	}
	if source != "" {
		return accept(source, key)
	}
	q := HostKeyQuestion{
		Host: addr, KeyType: key.Type(), Bits: keyBits(key),
		SHA256: fingerprintSHA256(key.Marshal()), MD5: fingerprintMD5(key.Marshal()),
		Changed: len(known) > 0, Certificate: shown,
	}
	q.Known = reviewedKeys(known)
	if h.System != "" {
		_, outside, _, err := (&HostStore{System: h.System}).inspectHost(addr, key)
		if err != nil {
			return err
		}
		q.Outside = reviewedKeys(outside)
	}
	if identity != nil && !strings.HasPrefix(addr, "ssh1.") && shown == nil {
		q.Show = showKey(key.Type())
	}
	if key.Type() == ssh.InsecureKeyAlgoDSA {
		q.Weak = "DSA keys are obsolete"
	} else if key.Type() == ssh.KeyAlgoRSA && q.Bits < 2048 {
		q.Weak = fmt.Sprintf("a %d-bit RSA key can be forged by a determined attacker", q.Bits)
	}
	asked, over := h.question(ctx, addr, key)
	d, err := o.Prompter.HostKey(asked, q)
	decided := asked.Err() != nil
	over()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && decided {
		source, _, block, err := h.inspectHost(addr, key)
		switch {
		case err != nil:
			return err
		case block != nil:
			return block.failure()
		case source != "":
			return accept(source, key)
		}
	}
	if err != nil {
		return err
	}
	if d == Always || d == Once {
		// Another tab may have asked the same, and this very key is trusted now.
		if source, _, block, err := h.inspectHost(addr, key); err == nil && block == nil && source != "" {
			return accept(source, key)
		}
	}
	switch d {
	case Always:
		if err := h.remember(addr, key, q.Known); err != nil {
			return err
		}
		h.trustChanged()
		return accept(HostProfile, key)
	case Once:
		if err := h.recheck(addr, key, q.Known); err != nil {
			return err
		}
		return accept(HostOnce, key)
	case Revoke:
		h.mu.Lock()
		err := h.Profile.Update(h.Path, func(old []byte) ([]byte, error) {
			if err := h.recheck(addr, key, q.Known); err != nil {
				return nil, err
			}
			return blockKey(old, knownhosts.Normalize(addr), key, "Blocked at connection")
		})
		h.mu.Unlock()
		if err != nil {
			return err
		}
		h.trustChanged()
		return (&RevokedHostKey{Address: addr, Fingerprint: q.SHA256, InProfile: true, JustBlocked: true}).failure()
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
	if err := strongChain(o, cs.PeerCertificates); err != nil {
		return err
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
