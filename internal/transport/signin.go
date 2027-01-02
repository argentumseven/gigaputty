package transport

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/otp"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/agent"
)

// login makes sure that the session has a user name and asks for it otherwise.
func (o *Options) login(ctx context.Context, password bool) (a LoginAnswer, err error) {
	s := o.Session
	if s.Username != "" {
		return a, nil
	}
	q := LoginQuestion{Host: sessionAddr(s), Password: password, CanSave: keeps(s)}
	if a, err = o.Prompter.Login(ctx, q); err != nil {
		return a, err
	}
	if a.Username = strings.TrimSpace(a.Username); a.Username == "" {
		return a, errors.New("a user name is needed to sign in")
	}
	s.Username = a.Username
	if o.Named != nil {
		o.Named(s, a.Username, a.SaveName && q.CanSave)
	}
	return a, nil
}

var (
	passwordPrompt = regexp.MustCompile(`(?i)\bpass(word|phrase)?\s*(for .*)?:?\s*$`)
	codePrompt     = regexp.MustCompile(`(?i)one.?time|\botp\b|token|passcode|verification|authenticat|\b[2m]fa\b|(two|multi).?factor|second factor|\bpin\b|\bcode\b|\bduo\b|securid`)
)

// asksPassword tells whether a question wants the password of the account. A
// question for a code never gets it.
func asksPassword(text string) bool {
	text = strings.TrimSpace(text)
	return passwordPrompt.MatchString(text) && !codePrompt.MatchString(text)
}

type authenticator struct {
	network *time.Timer // active only during SSH-2 connection setup
	o       *Options
	ctx     context.Context
	strong  bool // no signatures with SHA-1
	closers []io.Closer

	// The password and where it came from.
	tries    int
	password string
	given    bool // typed together with the name
	save     bool
	typed    bool

	coded    bool     // a code was sent without asking
	allowed  []string // methods that the server accepts
	canceled bool
	methods  []method
	notes    []string // why keys were left out
	offered  []string // keys that the session names and the server was shown
}

type method struct {
	name string
	ssh.AuthMethod
}

func (a *authenticator) close() {
	for _, c := range a.closers {
		c.Close()
	}
}

// SSH calls these methods synchronously. User input, token prompts and
// waiting for an OTP have their own cancellation through a.ctx. Give the
// peer a fresh network timeout when the callback returns.
func (a *authenticator) interacting() func() {
	timer := a.network
	if timer == nil || !timer.Stop() {
		return func() {}
	}
	return func() { timer.Reset(a.o.handshakeTimeout()) }
}

// begin starts over for a new connection.
func (a *authenticator) begin() {
	a.tries, a.allowed, a.canceled, a.coded, a.methods, a.notes, a.offered = 0, nil, false, false, nil, nil, nil
}

// note tells the user something that explains the next question.
func (a *authenticator) note(format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	a.o.Prompter.Status(text)
	a.notes = append(a.notes, text)
}

// user is asked for once the server has proved who it is.
func (a *authenticator) user() (string, error) {
	defer a.interacting()()
	l, err := a.o.login(a.ctx, true)
	if err != nil {
		return "", a.stop(err)
	}
	if l.Password != "" {
		a.password, a.save, a.typed, a.given = l.Password, l.SavePassword, true, true
	}
	return a.o.Session.Username, nil
}

// stop remembers that the user does not want to go on, so that no other way to
// sign in is tried.
func (a *authenticator) stop(err error) error {
	a.canceled = a.canceled || errors.Is(err, ErrCanceled) || a.ctx.Err() != nil
	return err
}

func (a *authenticator) order() []method {
	s := a.o.Session
	pw := []method{
		{"keyboard-interactive", ssh.RetryableAuthMethod(ssh.KeyboardInteractive(a.challenge), 3)},
		{"password", ssh.RetryableAuthMethod(ssh.PasswordCallback(a.nextPassword), 3)},
	}
	keys := []method{{"publickey", ssh.PublicKeysCallback(a.signers)}}
	if len(a.o.Signers) > 0 {
		return append(keys, pw...)
	}
	if s.SSH.NoPublicKey {
		return pw
	}
	// Many network devices drop the connection after three failures, so do not
	// waste them on agent keys when there is a password.
	_, stored := a.o.Secrets.Get(PasswordKey(s))
	if (stored || a.given) && len(s.SSH.IdentityFiles) == 0 && len(s.SSH.Certificates) == 0 && s.SSH.StoreKey == "" {
		return append(pw, keys...)
	}
	return append(keys, pw...)
}

// next chooses how to go on signing in.
func (a *authenticator) next(c *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
	defer a.interacting()()
	if a.canceled {
		return nil, ErrCanceled
	}
	a.allowed = c.AllowedMethods
	if len(a.offered) > 0 && slices.Contains(c.TriedMethods, "publickey") {
		for _, k := range a.offered {
			a.note("%s: the server does not accept it for %s", k, c.Metadata.User())
		}
		a.offered = nil
	}
	if a.methods == nil {
		a.methods = a.order()
	}
	for _, m := range a.methods {
		if slices.Contains(c.AllowedMethods, m.name) && !slices.Contains(c.TriedMethods, m.name) {
			return m, nil
		}
	}
	return nil, nil
}

func (a *authenticator) signers() ([]ssh.Signer, error) {
	defer a.interacting()()
	out := slices.Clone(a.o.Signers)
	s := a.o.Session
	if s.SSH.NoPublicKey {
		return out, nil
	}
	var fromAgent []ssh.Signer
	asked := false
	agentKeys := func() []ssh.Signer {
		if !asked {
			asked = true
			if conn, err := dialAgent(); err == nil {
				a.closers = append(a.closers, conn)
				list, _ := agent.NewClient(conn).Signers()
				for _, x := range list {
					fromAgent = append(fromAgent, a.sound(x))
				}
			}
		}
		return fromAgent
	}
	if s.SSH.StoreKey != "" {
		signer, cert, closer, err := storeSigner(s.SSH.StoreKey)
		if err != nil {
			a.note("The certificate of this session cannot be used: %v", err)
			return out, nil
		}
		a.closers, a.offered = append(a.closers, closer), []string{"The certificate of this session"}
		return a.withX509([]ssh.Signer{a.sound(signer)}, "The certificate of this session", []*x509.Certificate{cert}), nil
	}
	files := s.SSH.IdentityFiles
	if len(files) == 0 {
		if !s.SSH.NoAgent {
			out = append(out, agentKeys()...)
		}
		if home, err := os.UserHomeDir(); err == nil {
			for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa", "id_ed25519_sk", "id_ecdsa_sk"} {
				p := filepath.Join(home, ".ssh", n)
				if _, err := os.Stat(p); err == nil {
					files = append(files, p)
				}
			}
		}
	}
	for _, f := range files {
		// A public key names one that the agent holds, for example on a security key.
		if pub := readPublic(f); pub != nil {
			i := slices.IndexFunc(agentKeys(), func(x ssh.Signer) bool { return string(x.PublicKey().Marshal()) == string(pub.Marshal()) })
			if i < 0 {
				a.note("Key %s: the agent does not hold it", f)
				continue
			}
			out = append(out, fromAgent[i])
			a.offered = append(a.offered, "Key "+f)
			continue
		}
		signer, err := LoadIdentity(f, a.passphrase(f), a.device(f, len(s.SSH.IdentityFiles) > 0))
		if err != nil {
			a.note("Key %s: %v", f, err)
			continue
		}
		if len(s.SSH.IdentityFiles) == 0 && slices.ContainsFunc(out, func(x ssh.Signer) bool { return same(x, signer) }) {
			continue // the agent has offered it, and every key counts as an attempt
		}
		out = append(out, a.sound(signer))
		if len(s.SSH.IdentityFiles) > 0 { // nobody chose the usual ones
			a.offered = append(a.offered, "Key "+f)
		}
		if cert, err := readCertificate(expandHome(f) + "-cert.pub"); err == nil {
			out = a.certify(out, f+"-cert.pub", cert)
		}
		if certs := readX509(f); certs != nil {
			out = a.withX509(out, "The certificate in "+f, certs)
		}
	}
	for _, f := range s.SSH.Certificates {
		if certs := readX509(f); certs != nil {
			if !s.SSH.NoAgent {
				for _, x := range agentKeys() {
					if slices.ContainsFunc(certs, func(c *x509.Certificate) bool { return holds(c, x) }) && !slices.ContainsFunc(out, func(y ssh.Signer) bool { return same(x, y) }) {
						out = append(out, x)
					}
				}
			}
			out = a.withX509(out, "Certificate "+f, certs)
			continue
		}
		cert, err := readCertificate(f)
		if err != nil {
			a.note("Certificate %s: %v", f, err)
			continue
		}
		if !s.SSH.NoAgent {
			for _, x := range agentKeys() {
				if string(x.PublicKey().Marshal()) == string(cert.Key.Marshal()) && !slices.Contains(out, x) {
					out = append(out, x)
				}
			}
		}
		out = a.certify(out, f, cert)
	}
	return out, nil
}

// certify puts a certificate in front of its key. The key alone stays, for
// servers that know it.
func (a *authenticator) certify(list []ssh.Signer, file string, cert *ssh.Certificate) []ssh.Signer {
	if err := CheckCertificate(cert, a.o.Session.Username, time.Now()); err != nil {
		a.note("Certificate %s: %v", file, err)
		return list
	}
	for i, x := range list {
		if string(x.PublicKey().Marshal()) == string(cert.Key.Marshal()) {
			if c, err := ssh.NewCertSigner(cert, x); err == nil {
				return slices.Insert(list, i, c)
			}
		}
	}
	a.note("Certificate %s: its private key is not among the keys of this session", file)
	return list
}

// sound keeps a key from signing with SHA-1 when only strong algorithms are
// allowed.
func (a *authenticator) sound(s ssh.Signer) ssh.Signer {
	if as, ok := s.(ssh.AlgorithmSigner); ok && a.strong && s.PublicKey().Type() == ssh.KeyAlgoRSA {
		if m, err := ssh.NewSignerWithAlgorithms(as, []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512}); err == nil {
			return m
		}
	}
	return s
}

// withX509 puts an X.509 certificate in front of its key, or in its place.
// Further certificates are those of the authorities in between.
func (a *authenticator) withX509(list []ssh.Signer, name string, certs []*x509.Certificate) []ssh.Signer {
	if a.o.Session.SSH.X509 == "never" {
		return list
	}
	at := -1
	var leaf *x509.Certificate
	for _, c := range certs {
		pub, err := ssh.NewPublicKey(c.PublicKey)
		if err != nil {
			continue
		}
		if at = slices.IndexFunc(list, func(s ssh.Signer) bool { return string(s.PublicKey().Marshal()) == string(pub.Marshal()) }); at >= 0 {
			leaf = c
			break
		}
	}
	if at < 0 {
		a.note("%s: its private key is not among the keys of this session", name)
		return list
	}
	now := time.Now()
	switch {
	case now.After(leaf.NotAfter):
		a.note("%s: it expired on %s", name, day(leaf.NotAfter))
		return list
	case now.Before(leaf.NotBefore):
		a.note("%s: it is not valid before %s", name, day(leaf.NotBefore))
		return list
	case leaf.KeyUsage != 0 && leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0:
		a.note("%s: it is not made for signatures, so only its key is offered", name)
		return list
	}
	chain := chainOf(leaf, slices.Concat(certs, a.o.Hosts.known()))
	only := a.o.Session.SSH.X509 == "only"
	var with []ssh.Signer
	for _, algo := range ssh.X509Algorithms(leaf) {
		if algo == ssh.InsecureX509AlgoRSA && a.strong {
			continue
		}
		s, err := ssh.NewX509Signer(algo, chain, list[at], only)
		if err != nil {
			a.note("%s: %v", name, err)
			return list
		}
		with = append(with, s)
	}
	if len(with) == 0 {
		a.note("%s: SSH has no certificates for this kind of key, so only the key is offered", name)
		return list
	}
	if only {
		return slices.Replace(slices.Clone(list), at, at+1, with...)
	}
	return slices.Insert(slices.Clone(list), at, with...)
}

func (a *authenticator) passphrase(file string) func(retry bool) (string, error) {
	return func(retry bool) (string, error) {
		key := PassphraseKey(file)
		if !retry {
			if v, ok := a.o.Secrets.Get(key); ok {
				return v, nil
			}
		}
		v, save, err := a.o.Prompter.Secret(a.ctx, SecretQuestion{
			Title: "Unlock private key", Prompt: "Passphrase for " + file, Retry: retry, CanSave: true,
		})
		if err != nil {
			return "", err // the key is left out, a password can still do
		}
		if save {
			if err := a.o.Secrets.Set(key, v); err != nil {
				return "", err
			}
		} else {
			a.o.Secrets.Remember(key, v)
		}
		return v, nil
	}
}

func (a *authenticator) nextPassword() (string, error) {
	defer a.interacting()()
	a.tries++
	if a.tries == 1 {
		if a.given {
			return a.password, nil
		}
		if v, ok := a.o.Secrets.Get(PasswordKey(a.o.Session)); ok {
			a.password = v
			return v, nil
		}
	}
	s := a.o.Session
	v, save, err := a.o.Prompter.Secret(a.ctx, SecretQuestion{
		Title: "Sign in to " + s.Host, Prompt: "Password for " + s.Username, Retry: a.tries > 1, CanSave: true, Notes: a.notes,
	})
	if err != nil {
		return "", a.stop(err)
	}
	a.password, a.save, a.typed, a.given = v, save, true, false
	return v, nil
}

func (a *authenticator) challenge(name, instruction string, questions []string, echos []bool) ([]string, error) {
	defer a.interacting()()
	if len(questions) == 0 {
		// "Approve the request on your phone", for example.
		if text := strings.TrimSpace(name + " " + instruction); text != "" {
			a.o.Prompter.Status(text)
		}
		return nil, nil
	}
	if len(questions) == 1 && !echos[0] && asksPassword(questions[0]) {
		v, err := a.nextPassword()
		return []string{v}, err
	}
	q := ChallengeQuestion{Title: name, Instruction: instruction, Notes: a.notes}
	if q.Title == "" {
		q.Title = "Sign in to " + a.o.Session.Host
	}
	password, stored := "", false
	if a.given {
		password, stored = a.password, true
	} else {
		password, stored = a.o.Secrets.Get(PasswordKey(a.o.Session))
	}
	stored = stored && a.tries == 0
	complete := true
	var answers []string
	for i, t := range questions {
		p := ChallengePrompt{Text: t, Echo: echos[i]}
		answer := ""
		switch {
		case codePrompt.MatchString(t):
			if c, ok := a.code(); ok {
				p.Value, p.Until, answer = c.Text, c.Until.Unix(), c.Text
			}
		case !echos[i] && asksPassword(t) && stored:
			p.Stored, answer = true, password
		}
		complete = complete && answer != ""
		q.Prompts, answers = append(q.Prompts, p), append(answers, answer)
	}
	if err := a.ctx.Err(); err != nil {
		return nil, err
	}
	if complete && a.o.Session.SSH.SendCodes && !a.coded {
		a.coded = true // a second time, after a failure, the user decides
		a.tries++
		return answers, nil
	}
	out, err := a.o.Prompter.Challenge(a.ctx, q)
	if err != nil {
		return nil, a.stop(err)
	}
	if len(out) != len(questions) {
		return nil, a.stop(ErrCanceled)
	}
	for i, p := range q.Prompts {
		if p.Value != "" && out[i] == p.Value && time.Now().Unix() >= p.Until {
			if c, ok := a.code(); ok { // the time ran out while the question was open
				out[i] = c.Text
			}
		}
		if p.Stored {
			a.tries++
			if out[i] == "" {
				out[i] = password
			}
		}
	}
	return out, nil
}

// usedCodes holds the last time slot of every secret that was used, by its
// hash, because two sessions can have the same. Servers refuse a code that they
// have seen.
var usedCodes sync.Map

// code makes a one-time code that was not used yet. That can take a moment.
func (a *authenticator) code() (c otp.Code, ok bool) {
	secret, ok := a.o.Secrets.Get(CodeKey(a.o.Session))
	if !ok {
		return c, false
	}
	k, err := otp.Parse(secret)
	if err != nil {
		a.o.Prompter.Status("One-time code: " + err.Error())
		return c, false
	}
	key := sha256.Sum256([]byte(secret))
	for {
		c = k.At(time.Now())
		last, used := usedCodes.Load(key)
		if (!used || last.(int64) != c.Slot) && time.Until(c.Until) > 2*time.Second {
			usedCodes.Store(key, c.Slot)
			return c, true
		}
		a.o.Prompter.Status("Waiting for the next one-time code")
		select {
		case <-time.After(time.Until(c.Until) + 100*time.Millisecond):
		case <-a.ctx.Done():
			return c, false
		}
	}
}

// succeeded keeps a typed password for reconnects, and stores it if asked to.
func (a *authenticator) succeeded() {
	if !a.typed {
		return
	}
	key := PasswordKey(a.o.Session)
	if a.save {
		if err := a.o.Secrets.Set(key, a.password); err != nil {
			a.o.Prompter.Status("Password not saved: " + err.Error())
		}
		return
	}
	a.o.Secrets.Remember(key, a.password)
}

func same(a, b ssh.Signer) bool {
	return string(a.PublicKey().Marshal()) == string(b.PublicKey().Marshal())
}

func holds(c *x509.Certificate, s ssh.Signer) bool {
	pub, err := ssh.NewPublicKey(c.PublicKey)
	return err == nil && string(pub.Marshal()) == string(s.PublicKey().Marshal())
}

// readX509 returns the X.509 certificates in a file, which may hold a private
// key as well. It returns nil when there are none.
func readX509(path string) []*x509.Certificate {
	data, err := readLimited(expandHome(path), maxCertificateFile)
	if err != nil {
		return nil
	}
	list, err := parseCertificates(data)
	if err != nil {
		return nil
	}
	return list
}

// chainOf puts the authorities that signed a certificate behind it, as far as
// they are known. The last one signs itself, so everybody who trusts it has it
// already.
func chainOf(leaf *x509.Certificate, known []*x509.Certificate) []*x509.Certificate {
	chain := []*x509.Certificate{leaf}
	for len(chain) < 8 {
		last := chain[len(chain)-1]
		i := slices.IndexFunc(known, func(c *x509.Certificate) bool {
			return string(c.RawSubject) == string(last.RawIssuer) && string(c.RawSubject) != string(c.RawIssuer) &&
				!slices.ContainsFunc(chain, c.Equal) && last.CheckSignatureFrom(c) == nil
		})
		if i < 0 {
			break
		}
		chain = append(chain, known[i])
	}
	return chain
}

func readPublic(path string) ssh.PublicKey {
	data, err := os.ReadFile(expandHome(path))
	if err != nil || len(data) > 64<<10 {
		return nil
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey(data)
	if err != nil {
		return nil
	}
	return pub
}

func readCertificate(path string) (*ssh.Certificate, error) {
	if _, err := os.Stat(expandHome(path)); err != nil {
		return nil, err
	}
	cert, ok := readPublic(path).(*ssh.Certificate)
	if !ok {
		if data, err := readLimited(expandHome(path), maxCertificateFile); err == nil {
			if _, err := parseCertificates(data); err != nil && !errors.Is(err, errNoCertificate) {
				return nil, err
			}
		}
		return nil, errors.New("this file holds neither an SSH nor an X.509 certificate")
	}
	return cert, nil
}

// CheckCertificate tells why a certificate would be refused, as far as that can
// be known here. An empty user is not checked.
func CheckCertificate(c *ssh.Certificate, user string, now time.Time) error {
	if c.CertType != ssh.UserCert {
		return errors.New("it identifies a server, not a user")
	}
	t := uint64(now.Unix())
	if c.ValidBefore != ssh.CertTimeInfinity && t >= c.ValidBefore {
		return errors.New("it expired on " + time.Unix(int64(c.ValidBefore), 0).Format("2 Jan 2006 15:04"))
	}
	if t < c.ValidAfter {
		return errors.New("it is not valid before " + time.Unix(int64(c.ValidAfter), 0).Format("2 Jan 2006 15:04"))
	}
	if user != "" && len(c.ValidPrincipals) > 0 && !slices.Contains(c.ValidPrincipals, user) {
		return fmt.Errorf("it is for %s, not for %s", strings.Join(c.ValidPrincipals, ", "), user)
	}
	return nil
}
