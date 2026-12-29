package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// SecretStore is a server with the interface of HashiCorp Vault, which
// OpenBao has as well.
type SecretStore struct {
	c      *Client
	user   string
	method string
	secret string

	mu    sync.Mutex
	token string
	until time.Time
}

// NewSecretStore signs in with a token, or with a user name at the method,
// which is ldap, userpass or another place where they are mounted.
func NewSecretStore(c *Client, namespace, method, user, secret string) *SecretStore {
	if namespace != "" {
		c.Header.Set("X-Vault-Namespace", namespace)
	}
	c.Header.Set("X-Vault-Request", "true")
	return &SecretStore{c: c, user: user, method: or(strings.Trim(method, "/"), "userpass"), secret: strings.TrimSpace(secret)}
}

func (s *SecretStore) auth(ctx context.Context, fresh bool) (string, error) {
	if s.user == "" {
		if s.secret == "" {
			return "", errNoToken
		}
		return s.secret, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && !fresh && (s.until.IsZero() || time.Now().Before(s.until)) {
		return s.token, nil
	}
	var v struct {
		Auth struct {
			Token string `json:"client_token"`
			Lease int    `json:"lease_duration"`
		} `json:"auth"`
	}
	if err := s.c.Do(ctx, http.MethodPost, s.c.Base.Path+"/v1/auth/"+s.method+"/login/"+path(s.user), nil, map[string]string{"password": s.secret}, &v); err != nil {
		return "", err
	}
	if v.Auth.Token == "" {
		return "", errors.New(s.c.Name + " wants a second factor at the sign-in, which is not supported. Use a token")
	}
	s.token, s.until = v.Auth.Token, time.Time{}
	if v.Auth.Lease > 0 {
		s.until = time.Now().Add(time.Duration(v.Auth.Lease) * time.Second * 9 / 10)
	}
	return s.token, nil
}

func (s *SecretStore) do(ctx context.Context, method, p string, in, out any) error {
	for try := 0; ; try++ {
		token, err := s.auth(ctx, try > 0)
		if err != nil {
			return err
		}
		c := *s.c
		c.Header = s.c.Header.Clone()
		c.Header.Set("X-Vault-Token", token)
		// A token that was revoked is refused like one that may not do this.
		if err = c.Do(ctx, method, c.Base.Path+"/v1/"+p, nil, in, out); try > 0 || s.user == "" || !isStatus(err, 403) {
			return err
		}
	}
}

func (s *SecretStore) Check(ctx context.Context) (string, error) {
	var v struct {
		Data struct {
			Name string `json:"display_name"`
			TTL  int    `json:"ttl"`
		} `json:"data"`
	}
	if err := s.do(ctx, http.MethodGet, "auth/token/lookup-self", nil, &v); err != nil {
		return "", err
	}
	text := "Signed in as " + or(v.Data.Name, "token")
	if d := time.Duration(v.Data.TTL) * time.Second; d > 0 && s.user == "" {
		text += ", token valid for " + span(d)
	}
	return text, nil
}

func span(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return plural(int(d.Hours()/24), "day", "days")
	case d >= 2*time.Hour:
		return plural(int(d.Hours()), "hour", "hours")
	}
	return plural(int(d.Minutes()), "minute", "minutes")
}

// Read returns the fields of a secret at a path such as kv/network/tacacs.
func (s *SecretStore) Read(ctx context.Context, p string) (map[string]string, error) {
	p = strings.Trim(strings.TrimSpace(p), "/")
	mount, rest, ok := strings.Cut(p, "/")
	if !ok {
		return nil, fmt.Errorf("%q is no path of a secret, like kv/network/tacacs", p)
	}
	// Mounts have two versions, and their name may contain slashes.
	two := false
	var m struct {
		Data struct {
			Path    string            `json:"path"`
			Options map[string]string `json:"options"`
		} `json:"data"`
	}
	err := s.do(ctx, http.MethodGet, "sys/internal/ui/mounts/"+path(strings.Split(p, "/")...), nil, &m)
	if err == nil && m.Data.Path != "" {
		mount = strings.Trim(m.Data.Path, "/")
		rest, two = strings.TrimPrefix(p, mount+"/"), m.Data.Options["version"] == "2"
	} else if err != nil && !isStatus(err, 403, 404) {
		return nil, err
	}
	at := mount + "/" + rest
	if two && !strings.HasPrefix(rest, "data/") {
		at = mount + "/data/" + rest
	}
	var v struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := s.do(ctx, http.MethodGet, path(strings.Split(at, "/")...), nil, &v); err != nil {
		if isStatus(err, 404) {
			return nil, fmt.Errorf("%s has nothing at %s", s.c.Name, p)
		}
		return nil, err
	}
	data := v.Data
	var inner map[string]json.RawMessage
	if two && json.Unmarshal(data["data"], &inner) == nil && inner != nil {
		data = inner
	}
	out := map[string]string{}
	for k, raw := range data {
		if x := string(raw); x != "null" {
			// A number stays as it was written: a PIN is not 1.2345678e+07.
			json.Unmarshal(raw, &x)
			out[k] = strings.TrimRight(x, "\r\n")
		}
	}
	return out, nil
}

// Pick finds the user name and the password in a secret.
func Pick(secret map[string]string, field string) (user, password string, err error) {
	get := func(names ...string) string {
		for _, n := range names {
			for k, v := range secret {
				if strings.EqualFold(k, n) && v != "" {
					return v
				}
			}
		}
		return ""
	}
	user = get("username", "user", "login", "account")
	if field != "" {
		password = get(field)
	} else if password = get("password", "pass", "passwd", "secret", "value"); password == "" && len(secret) == 1 {
		for _, v := range secret {
			password = v
		}
	}
	if password == "" {
		names := []string{}
		for k := range secret {
			names = append(names, k)
		}
		slices.Sort(names)
		return "", "", fmt.Errorf("the secret has no field %s, only %s", or(field, "password"), or(strings.Join(names, ", "), "nothing"))
	}
	return user, password, nil
}

// Sign gets a certificate for a key from a path such as ssh/sign/ops.
func (s *SecretStore) Sign(ctx context.Context, p, user string, key ssh.PublicKey, ttl string) (*ssh.Certificate, error) {
	in := map[string]any{"public_key": string(ssh.MarshalAuthorizedKey(key)), "valid_principals": user, "cert_type": "user"}
	if ttl != "" {
		in["ttl"] = ttl
	}
	get := func() (*ssh.Certificate, error) {
		var v struct {
			Data struct {
				Key string `json:"signed_key"`
			} `json:"data"`
		}
		if err := s.do(ctx, http.MethodPost, path(strings.Split(strings.Trim(p, "/"), "/")...), in, &v); err != nil {
			return nil, err
		}
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(v.Data.Key))
		if err != nil {
			return nil, errors.New(s.c.Name + " sent no certificate")
		}
		cert, ok := k.(*ssh.Certificate)
		if !ok || string(cert.Key.Marshal()) != string(key.Marshal()) {
			return nil, errors.New(s.c.Name + " sent no certificate for this key")
		}
		return cert, nil
	}
	cert, err := get()
	if err != nil {
		return nil, err
	}
	// Without this there is no terminal. Roles do not always set it.
	if _, ok := cert.Extensions["permit-pty"]; !ok {
		in["extensions"] = map[string]string{"permit-pty": "", "permit-port-forwarding": ""}
		if better, err := get(); err == nil {
			return better, nil
		}
	}
	return cert, nil
}
