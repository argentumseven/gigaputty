package transport

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ocsp"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// X.509 certificates of servers. Everything is checked with what is on this
// computer: nothing is fetched, whatever a certificate says.

// X509Authority may vouch for servers with X.509 certificates.
type X509Authority struct {
	ID      string `json:"id"` // SHA-256 of the certificate
	Subject string `json:"subject"`
	Issuer  string `json:"issuer"`
	Until   int64  `json:"until"`
	Expired bool   `json:"expired,omitempty"`
}

// RevocationList is a file that names certificates which do not count any more.
type RevocationList struct {
	SHA256  string `json:"sha256,omitempty"`
	File    string `json:"file"`
	Issuer  string `json:"issuer,omitempty"`
	Entries int    `json:"entries"`
	Until   int64  `json:"until,omitempty"` // when the next one is due
	Old     bool   `json:"old,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// ServerCertificate is what the user sees of a certificate that nobody trusted
// has signed.
type ServerCertificate struct {
	Subject string   `json:"subject"`
	Issuer  string   `json:"issuer"`
	Names   []string `json:"names,omitempty"`
	From    int64    `json:"from"`
	Until   int64    `json:"until"`
	SHA256  string   `json:"sha256"`
	Problem string   `json:"problem"` // why it does not count by itself
}

const (
	maxCertificateFile = 1 << 20
	maxRevocationFile  = 256 << 20
)

func certID(x *x509.Certificate) string {
	sum := sha256.Sum256(x.Raw)
	return hex.EncodeToString(sum[:])
}

// The names in a certificate can come from an unknown server.
func subjectOf(x *x509.Certificate) string {
	return printable(or(x.Subject.CommonName, x.Subject.String()), 120)
}

func issuerOf(x *x509.Certificate) string {
	return printable(or(x.Issuer.CommonName, x.Issuer.String()), 120)
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var errNoCertificate = errors.New("this file holds no certificate")

// bundle reads the certificates of a PKCS #7 file, which authorities like to
// hand out. Its signature, if any, means nothing here.
func bundle(der []byte) ([]*x509.Certificate, error) {
	// The reader takes a RawValue as it comes, so the tags are compared here.
	var info struct {
		Type    asn1.ObjectIdentifier
		Content asn1.RawValue
	}
	var signed struct {
		Version               int
		Digests, Content, Set asn1.RawValue
	}
	tagged := func(v asn1.RawValue) bool { return v.Class == asn1.ClassContextSpecific && v.Tag == 0 && v.IsCompound }
	if _, err := asn1.Unmarshal(der, &info); err != nil || !info.Type.Equal(asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}) || !tagged(info.Content) {
		return nil, errNoCertificate
	}
	if _, err := asn1.Unmarshal(info.Content.Bytes, &signed); err != nil || !tagged(signed.Set) {
		return nil, errNoCertificate
	}
	return x509.ParseCertificates(signed.Set.Bytes)
}

// parseCertificates reads one or more certificates, as PEM, DER or PKCS #7.
func parseCertificates(data []byte) (out []*x509.Certificate, err error) {
	if !bytes.Contains(data, []byte("-----BEGIN ")) {
		if out, err = x509.ParseCertificates(data); err == nil && len(out) > 0 {
			return out, nil
		}
		if out, err = bundle(data); err == nil && len(out) > 0 {
			return out, nil
		}
		if len(data) > 0 && data[0] == 0x30 {
			return nil, errors.New("this is not a plain certificate. A PFX or P12 file has to be imported into Windows, or split into its key and its certificate")
		}
		return nil, errNoCertificate
	}
	for {
		var b *pem.Block
		if b, data = pem.Decode(data); b == nil {
			break
		}
		if b.Type == "PKCS7" || b.Type == "CMS" {
			list, err := bundle(b.Bytes)
			if err != nil {
				return nil, err
			}
			out = append(out, list...)
			continue
		}
		if b.Type != "CERTIFICATE" && b.Type != "X509 CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, fmt.Errorf("cannot read the certificate: %w", err)
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errNoCertificate
	}
	return out, nil
}

func readLimited(path string, limit int64) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("this is not a file")
	}
	if st.Size() > limit {
		return nil, errors.New("the file is too large")
	}
	return os.ReadFile(path)
}

// authorities are the X.509 authorities that the user added.
func (h *HostStore) authorities() (out []*x509.Certificate, err error) {
	if h.Authorities == "" {
		return nil, nil
	}
	files, err := disk.Glob(h.Authorities, "*.pem")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() || st.Size() > maxCertificateFile+8192 {
			return nil, errors.New("invalid authority file")
		}
		data, err := h.Profile.Read(f)
		if err != nil {
			return nil, err
		}
		list, err := parseCertificates(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out = append(out, list...)
	}
	return out, nil
}

// ListX509 returns the authorities that the user added.
func (h *HostStore) ListX509() ([]X509Authority, error) {
	list, err := h.authorities()
	out := []X509Authority{}
	now := time.Now()
	for _, c := range list {
		out = append(out, X509Authority{ID: certID(c), Subject: subjectOf(c), Issuer: issuerOf(c), Until: c.NotAfter.Unix(), Expired: now.After(c.NotAfter)})
	}
	slices.SortStableFunc(out, func(a, b X509Authority) int {
		return strings.Compare(strings.ToLower(a.Subject), strings.ToLower(b.Subject))
	})
	return out, err
}

// AddX509 trusts the authorities in a file, and returns how many were new.
func (h *HostStore) AddX509(file string) (int, error) {
	data, err := readLimited(expandHome(file), maxCertificateFile)
	if err != nil {
		return 0, err
	}
	list, err := parseCertificates(data)
	if err != nil {
		return 0, err
	}
	for _, c := range list {
		if !c.BasicConstraintsValid || !c.IsCA {
			return 0, fmt.Errorf("%s is not an authority, its certificate does not allow it to sign others", subjectOf(c))
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := os.MkdirAll(h.Authorities, 0o700); err != nil {
		return 0, err
	}
	n := 0
	for _, c := range list {
		f := filepath.Join(h.Authorities, certID(c)+".pem")
		if _, err := os.Stat(f); err == nil {
			continue
		}
		if err := h.Profile.Write(f, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// RemoveX509 takes the trust in an authority back.
func (h *HostStore) RemoveX509(id string) error {
	if len(id) != 64 || strings.Trim(id, "0123456789abcdef") != "" {
		return errors.New("no such authority")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return os.Remove(filepath.Join(h.Authorities, id+".pem"))
}

// trust is what the user believes about X.509 certificates.
type trust struct {
	roots         *x509.CertPool
	intermediates []*x509.Certificate // of this computer
	distrusted    map[string]bool
	lists         []*revocations
	needList      bool
}

// trustFor collects the authorities. TLS connections always believe those of
// this computer too.
func (h *HostStore) trustFor(settings *model.Settings, tls bool) (*trust, error) {
	t := &trust{roots: x509.NewCertPool(), distrusted: map[string]bool{}}
	var o model.AuthorityOptions
	if settings != nil {
		o = settings.Authorities
	}
	own, err := h.authorities()
	if err != nil {
		return nil, fmt.Errorf("cannot read the authorities: %w", err)
	}
	if o.System || tls {
		if t.roots, t.intermediates, t.distrusted, err = systemTrust(); err != nil {
			return nil, fmt.Errorf("cannot read the authorities of this computer: %w", err)
		}
	}
	for _, c := range own {
		t.roots.AddCert(c)
	}
	t.needList = o.NeedList && !tls
	if o.Lists != "" {
		if t.lists, err = readRevocations(o.Lists); err != nil {
			return nil, fmt.Errorf("cannot read the revocation lists: %w", err)
		}
		// A list that cannot be read may name the very certificate that counts.
		for _, l := range t.lists {
			if l.err != nil {
				return nil, fmt.Errorf("the revocation list %s cannot be used: %w", l.file, l.err)
			}
		}
	}
	return t, nil
}

// usesX509 reports whether X.509 certificates of servers can be trusted at all.
func (h *HostStore) usesX509(settings *model.Settings) bool {
	if settings != nil && settings.Authorities.System {
		return true
	}
	list, _ := h.authorities()
	return len(list) > 0
}

// errRevoked ends a connection. Nobody is asked.
type errRevoked struct {
	text string
	leaf bool // the certificate of the server itself
}

func (e errRevoked) Error() string { return e.text }

var (
	oidServerSSH = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 22}
	oidCRLScope  = asn1.ObjectIdentifier{2, 5, 29, 28}
	oidCRLIssuer = asn1.ObjectIdentifier{2, 5, 29, 29}
)

// allowsServer follows RFC 6187 2.2.2. The purpose of web servers counts as
// well, because that is what most authorities issue.
func allowsServer(c *x509.Certificate) bool {
	if len(c.ExtKeyUsage) == 0 && len(c.UnknownExtKeyUsage) == 0 {
		return true
	}
	return slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageAny) || slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageServerAuth) ||
		slices.ContainsFunc(c.UnknownExtKeyUsage, func(o asn1.ObjectIdentifier) bool { return o.Equal(oidServerSSH) })
}

func day(t time.Time) string { return t.Local().Format("2 Jan 2006") }

// check tells why a certificate does not prove that a server is the wanted
// one. An errRevoked must end the connection.
func (t *trust) check(host string, chain []*x509.Certificate, stapled [][]byte, now time.Time) error {
	leaf := chain[0]
	for _, c := range chain {
		if t.distrusted[certID(c)] {
			return errRevoked{fmt.Sprintf("The certificate of %s is marked as not trusted on this computer.", subjectOf(c)), c == leaf}
		}
	}
	pool := x509.NewCertPool()
	for _, c := range slices.Concat(chain[1:], t.intermediates) {
		pool.AddCert(c)
	}
	chains, err := leaf.Verify(x509.VerifyOptions{Roots: t.roots, Intermediates: pool, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}})
	if err != nil {
		var bad x509.CertificateInvalidError
		var unknown x509.UnknownAuthorityError
		switch {
		case errors.As(err, &bad) && bad.Reason == x509.Expired && now.After(bad.Cert.NotAfter):
			return fmt.Errorf("The certificate of %s expired on %s.", subjectOf(bad.Cert), day(bad.Cert.NotAfter))
		case errors.As(err, &bad) && bad.Reason == x509.Expired:
			return fmt.Errorf("The certificate of %s is not valid before %s.", subjectOf(bad.Cert), day(bad.Cert.NotBefore))
		case errors.As(err, &unknown):
			return fmt.Errorf("No authority that you trust has signed it. It names %s.", issuerOf(leaf))
		}
		return fmt.Errorf("It cannot be verified: %s.", strings.TrimPrefix(err.Error(), "x509: "))
	}
	// One good way to a trusted authority is enough.
	var problem error
	for _, c := range chains {
		if problem = t.path(c, stapled, now); problem == nil {
			break
		}
		var r errRevoked
		if errors.As(problem, &r) && r.leaf {
			return problem
		}
	}
	if problem != nil {
		return problem
	}
	if leaf.KeyUsage != 0 && leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return errors.New("It is not made for signatures.")
	}
	if i := strings.IndexByte(host, '%'); i > 0 { // the zone of an IPv6 address
		host = host[:i]
	}
	if err := leaf.VerifyHostname(host); err != nil {
		if names := namesOf(leaf); len(names) > 0 {
			return fmt.Errorf("It is for %s, not for %s.", strings.Join(names, ", "), host)
		}
		return errors.New("It names no server, so it does not tell which one it belongs to.")
	}
	return nil
}

// path tells what is wrong with one way from a certificate to an authority.
func (t *trust) path(chain []*x509.Certificate, stapled [][]byte, now time.Time) error {
	known := true
	for i, c := range chain[:len(chain)-1] {
		issuer := chain[i+1]
		if t.distrusted[certID(issuer)] {
			return errRevoked{fmt.Sprintf("The authority %s is marked as not trusted on this computer.", subjectOf(issuer)), false}
		}
		revoked, sure := t.revoked(c, issuer, stapled, now)
		if revoked {
			return errRevoked{fmt.Sprintf("The certificate of %s was revoked by %s.", subjectOf(c), subjectOf(issuer)), i == 0}
		}
		known = known && sure
	}
	if slices.ContainsFunc(chain[:len(chain)-1], func(c *x509.Certificate) bool { return !allowsServer(c) }) {
		return errors.New("It is not made for servers.")
	}
	if t.needList && !known {
		return errors.New("There is no current revocation list for it.")
	}
	return nil
}

func namesOf(c *x509.Certificate) []string {
	var out []string
	for _, n := range c.DNSNames {
		out = append(out, printable(n, 120))
	}
	for _, ip := range c.IPAddresses {
		out = append(out, ip.String())
	}
	if len(out) > 8 {
		out = append(out[:8], "…")
	}
	return out
}

// revoked looks for a certificate in the lists and in the statements that the
// server sent along. It is sure when one of them is current and covers it.
func (t *trust) revoked(c, issuer *x509.Certificate, statements [][]byte, now time.Time) (revoked, sure bool) {
	for _, raw := range statements {
		r, err := ocsp.ParseResponseForCert(raw, c, issuer)
		if err != nil {
			continue
		}
		// Somebody other than the authority needs its permission for this.
		if r.Certificate != nil && !bytes.Equal(r.Certificate.Raw, issuer.Raw) &&
			(!slices.Contains(r.Certificate.ExtKeyUsage, x509.ExtKeyUsageOCSPSigning) || now.After(r.Certificate.NotAfter) || now.Before(r.Certificate.NotBefore)) {
			continue
		}
		if r.Status == ocsp.Revoked {
			return true, true
		}
		if r.Status == ocsp.Good && !now.Before(r.ThisUpdate) && now.Before(r.NextUpdate) {
			sure = true
		}
	}
	for _, l := range t.lists {
		if l.list == nil || !bytes.Equal(l.list.RawIssuer, c.RawIssuer) || !l.signedBy(issuer) {
			continue
		}
		if l.has(c) {
			return true, true
		}
		sure = sure || l.whole && !now.Before(l.list.ThisUpdate) && now.Before(l.list.NextUpdate)
	}
	return false, sure
}

type revocations struct {
	file    string
	list    *x509.RevocationList
	old     *pkix.CertificateList // set when the list is one of version 1
	serials map[string]bool
	whole   bool // it covers everything that its authority issued
	err     error
}

func (r *revocations) has(c *x509.Certificate) bool { return r.serials[string(c.SerialNumber.Bytes())] }

// signedBy verifies the signature of the list.
func (r *revocations) signedBy(issuer *x509.Certificate) bool {
	if r.old == nil {
		return r.list.CheckSignatureFrom(issuer) == nil
	}
	return (issuer.KeyUsage == 0 || issuer.KeyUsage&x509.KeyUsageCRLSign != 0) && issuer.CheckCRLSignature(r.old) == nil
}

var errNoList = errors.New("this is not a revocation list")

// parseOldList reads a list of version 1, which OpenSSL makes unless it is told
// otherwise. The library leaves these to its older functions.
func parseOldList(der []byte) (*x509.RevocationList, *pkix.CertificateList, error) {
	old, err := x509.ParseDERCRL(der)
	if err != nil || old.TBSCertList.Version != 0 {
		return nil, nil, errNoList
	}
	var head struct {
		Signature pkix.AlgorithmIdentifier
		Issuer    asn1.RawValue
	}
	if _, err := asn1.Unmarshal(old.TBSCertList.Raw, &head); err != nil {
		return nil, nil, errNoList
	}
	l := &x509.RevocationList{Raw: der, RawIssuer: head.Issuer.FullBytes, ThisUpdate: old.TBSCertList.ThisUpdate, NextUpdate: old.TBSCertList.NextUpdate, Extensions: old.TBSCertList.Extensions}
	l.Issuer.FillFromRDNSequence(&old.TBSCertList.Issuer)
	for _, e := range old.TBSCertList.RevokedCertificates {
		l.RevokedCertificateEntries = append(l.RevokedCertificateEntries, x509.RevocationListEntry{SerialNumber: e.SerialNumber, RevocationTime: e.RevocationTime, Extensions: e.Extensions})
	}
	return l, old, nil
}

func parseRevocations(data []byte) (*revocations, error) {
	if b, _ := pem.Decode(data); b != nil {
		if b.Type != "X509 CRL" {
			return nil, errNoList
		}
		data = b.Bytes
	}
	var old *pkix.CertificateList
	l, err := x509.ParseRevocationList(data)
	if err != nil {
		if l, old, err = parseOldList(data); err != nil {
			return nil, err
		}
	}
	r := &revocations{list: l, old: old, serials: make(map[string]bool, len(l.RevokedCertificateEntries)), whole: true}
	for _, e := range l.Extensions {
		// Such a list names revoked certificates, but only some of them.
		if e.Critical || e.Id.Equal(oidCRLScope) {
			r.whole = false
		}
	}
entries:
	for _, e := range l.RevokedCertificateEntries {
		if e.ReasonCode == 8 { // taken off the list again
			continue
		}
		for _, x := range e.Extensions {
			if x.Id.Equal(oidCRLIssuer) { // it belongs to another authority
				r.whole = false
				continue entries
			}
		}
		r.serials[string(e.SerialNumber.Bytes())] = true
	}
	return r, nil
}

// Large lists are read once, and again when the file changes.
var (
	revocationMu    sync.Mutex
	revocationFiles = map[string]cachedRevocations{}
)

type cachedRevocations struct {
	time time.Time
	size int64
	r    *revocations
}

// readRevocations reads a list, or all of them in a folder. Files in a folder
// that are something else do not matter, but a list that is broken does.
func readRevocations(path string) ([]*revocations, error) {
	return loadRevocations(path, false)
}

// A manual review must re-read the file even if its size and timestamp
// match the previous copy, e.g. a list restored from removable media.
func loadRevocations(path string, fresh bool) ([]*revocations, error) {
	path = expandHome(path)
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	files := []string{path}
	if st.IsDir() {
		files = nil
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if ext := strings.ToLower(filepath.Ext(e.Name())); e.Type()&fs.ModeDir == 0 && (ext == ".crl" || ext == ".pem") {
				files = append(files, filepath.Join(path, e.Name()))
			}
		}
	}
	revocationMu.Lock()
	defer revocationMu.Unlock()
	out := []*revocations{}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			out = append(out, &revocations{file: f, err: err})
			continue
		}
		if fresh {
			delete(revocationFiles, f)
		}
		if c, ok := revocationFiles[f]; ok && c.time.Equal(st.ModTime()) && c.size == st.Size() {
			out = append(out, c.r)
			continue
		}
		data, err := readLimited(f, maxRevocationFile)
		read := err == nil
		var r *revocations
		if read {
			r, err = parseRevocations(data)
		}
		if err != nil {
			if read && len(files) > 1 && strings.EqualFold(filepath.Ext(f), ".pem") && !bytes.Contains(data, []byte("BEGIN X509 CRL")) {
				continue // a certificate, for example
			}
			r = &revocations{err: err}
		}
		r.file = f
		if read { // a file that is locked now can be read later
			revocationFiles[f] = cachedRevocations{st.ModTime(), st.Size(), r}
		}
		out = append(out, r)
	}
	return out, nil
}

// RevocationLists describes what a file or folder holds.
func RevocationLists(path string) ([]RevocationList, error) {
	list, err := loadRevocations(path, true)
	if err != nil {
		return nil, err
	}
	out := []RevocationList{}
	now := time.Now()
	for _, r := range list {
		x := RevocationList{File: filepath.Base(r.file)}
		if r.err != nil {
			x.Problem = strings.ToUpper(r.err.Error()[:1]) + r.err.Error()[1:]
		} else {
			sum := sha256.Sum256(r.list.Raw)
			x.SHA256 = hex.EncodeToString(sum[:])
			x.Issuer, x.Entries, x.Until = or(r.list.Issuer.CommonName, r.list.Issuer.String()), len(r.serials), r.list.NextUpdate.Unix()
			x.Old = !now.Before(r.list.NextUpdate)
			if !r.whole {
				x.Problem = "It covers only part of what this authority issued."
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// checkX509 decides about the certificate of a server. Without a verdict in its
// favor only its key counts, like that of any other server.
func (h *HostStore) checkX509(settings *model.Settings, addr string, key *ssh.X509Key) (*ServerCertificate, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	leaf := key.Chain[0]
	sum := sha256.Sum256(leaf.Raw)
	out := &ServerCertificate{
		Subject: subjectOf(leaf), Issuer: issuerOf(leaf), Names: namesOf(leaf), From: leaf.NotBefore.Unix(), Until: leaf.NotAfter.Unix(), SHA256: hex.EncodeToString(sum[:]),
	}
	t, err := h.trustFor(settings, false)
	if err != nil {
		return nil, Failure{fmt.Sprintf("The certificate of %s cannot be checked: %v.", host, err), err}
	}
	if err := t.check(host, key.Chain, key.OCSP, time.Now()); err != nil {
		var r errRevoked
		if errors.As(err, &r) {
			return nil, Failure{r.text, err}
		}
		out.Problem = err.Error()
		return out, nil
	}
	return nil, nil
}

// known are certificates of authorities that can complete the chain of a user.
func (h *HostStore) known() []*x509.Certificate {
	own, _ := h.authorities()
	_, more, _, _ := systemTrust()
	return slices.Concat(own, more)
}
