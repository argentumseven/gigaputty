package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// fetchedLogin is what a vault server gave for a rule. It only lives in memory.
type fetchedLogin struct {
	user, password string
	signer         ssh.Signer
	until          time.Time
}

// loginRule finds the vault server and the rule for a session. The rule of the
// closest folder wins. A login that the session names itself comes first.
func (a *App) loginRule(s *model.Session) (connection string, rule model.Login, ok bool) {
	if s.CredentialID != "" {
		return "", rule, false
	}
	v, err := a.store.Automation()
	if err != nil {
		return "", rule, false
	}
	best := -1
	for _, c := range v.Connections {
		for _, l := range c.Logins {
			if c.Kind == model.ConnVault && len(l.Folder) > best && (l.Folder == "" && s.ID != "" || s.Folder == l.Folder && l.Folder != "" || l.Folder != "" && strings.HasPrefix(s.Folder, l.Folder+"/")) {
				connection, rule, ok, best = c.ID, l, true, len(l.Folder)
			}
		}
	}
	return connection, rule, ok
}

// fetchLogin gets the password or the certificate for a connection. When that
// fails the user is told why, and can still type a password.
func (a *App) fetchLogin(ctx context.Context, o *transport.Options, got *sync.Map, main bool) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	if a.allowed("automation") != nil {
		return nil
	}
	epoch := a.locks.Load()
	s := o.Session
	key := transport.PasswordKey(s)
	got.Delete(key)
	if main {
		got.Delete("username")
	}
	id, rule, ok := a.loginRule(s)
	if !ok || s.Protocol == model.ProtoLocal || s.Protocol == model.ProtoSerial {
		return nil
	}
	user := or(rule.Username, s.Username)
	o.Prompter.Status("Asking the vault server for " + rule.Path)
	l, err := a.login(ctx, id, rule, user, s)
	if a.requireOpen() != nil || epoch != a.locks.Load() || ctx.Err() != nil || errors.Is(err, transport.ErrCanceled) {
		return transport.ErrCanceled
	}
	if err != nil {
		a.shell.Emit("notice", map[string]any{"tab": "", "text": or(s.Name, s.Host) + ": " + err.Error()})
		return nil
	}
	if l.user != "" {
		if s.Username = l.user; main {
			got.Store("username", l.user)
		}
	}
	if l.signer != nil {
		o.Signers = []ssh.Signer{l.signer}
	} else {
		got.Store(key, l.password)
	}
	return nil
}

func (a *App) login(ctx context.Context, id string, rule model.Login, user string, s *model.Session) (f fetchedLogin, err error) {
	if err := a.requireOpen(); err != nil {
		return f, err
	}
	epoch := a.locks.Load()
	cache := strings.Join([]string{id, rule.Kind, rule.Path, rule.Field, rule.Valid, user}, "\n")
	a.links.mu.Lock()
	f, ok := a.links.logins[cache]
	a.links.mu.Unlock()
	if ok && time.Now().Before(f.until) {
		return f, nil
	}
	l, err := a.link(ctx, id)
	if err != nil {
		return f, err
	}
	if l.vault == nil {
		return f, errors.New(l.Name + " is no vault server")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	e := Activity{Source: l.Name, What: "Password read", Target: rule.Path + " for " + or(s.Name, s.Host)}
	if rule.Kind == "certificate" {
		e.What = "Certificate signed"
		f, err = certificate(ctx, l.vault, rule, user)
	} else {
		var m map[string]string
		if m, err = l.vault.Read(ctx, rule.Path); err == nil {
			f = fetchedLogin{until: time.Now().Add(time.Duration(rule.KeepMin) * time.Minute)}
			f.user, f.password, err = automation.Pick(m, rule.Field)
			f.user = or(rule.Username, or(f.user, user))
		}
	}
	a.setHealth(id, "", err)
	if err != nil {
		e.Failed, e.Result = true, err.Error()
	}
	a.note(e)
	if err == nil {
		a.links.mu.Lock()
		if epoch == a.locks.Load() && a.requireOpen() == nil {
			a.links.logins[cache] = f
		}
		a.links.mu.Unlock()
	}
	return f, err
}

// certificate makes a new key, which never leaves the memory, and has it signed.
func certificate(ctx context.Context, v *automation.SecretStore, rule model.Login, user string) (f fetchedLogin, err error) {
	if user == "" {
		return f, errors.New("a certificate needs a user name: enter one in the session or in the rule")
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return f, err
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return f, err
	}
	cert, err := v.Sign(ctx, rule.Path, user, signer.PublicKey(), rule.Valid)
	if err != nil {
		return f, err
	}
	signed, err := ssh.NewCertSigner(cert, signer)
	if err != nil {
		return f, err
	}
	f = fetchedLogin{user: user, signer: signed, until: time.Now().Add(time.Hour)}
	if cert.ValidBefore != ssh.CertTimeInfinity {
		f.until = time.Unix(int64(min(cert.ValidBefore, 1<<40)), 0).Add(-time.Minute)
	}
	return f, nil
}

// TryLogin fetches the login of a rule once, without showing the password.
func (a *App) TryLogin(id string, rule model.Login) (string, error) {
	return use(a, id, func(ctx context.Context, l *link) (string, error) {
		if l.vault == nil {
			return "", errors.New(l.Name + " is no vault server")
		}
		if rule.Kind == "certificate" {
			user := or(rule.Username, "test")
			f, err := certificate(ctx, l.vault, rule, user)
			if err != nil {
				return "", err
			}
			return "Certificate for " + user + ", valid until " + f.until.Add(time.Minute).Format("2 Jan 15:04"), nil
		}
		m, err := l.vault.Read(ctx, rule.Path)
		if err != nil {
			return "", err
		}
		user, _, err := automation.Pick(m, rule.Field)
		if err != nil {
			return "", err
		}
		return "Found a password for " + or(rule.Username, or(user, "the user name of the session")), nil
	})
}
