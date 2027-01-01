package transport

import (
	"context"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// showKey is the command that shows the fingerprint on a server with OpenSSH.
func showKey(keyType string) string {
	name := map[string]string{
		ssh.KeyAlgoED25519: "ed25519", ssh.KeyAlgoRSA: "rsa", ssh.InsecureKeyAlgoDSA: "dsa",
		ssh.KeyAlgoECDSA256: "ecdsa", ssh.KeyAlgoECDSA384: "ecdsa", ssh.KeyAlgoECDSA521: "ecdsa",
	}[keyType]
	if name == "" {
		return ""
	}
	return "ssh-keygen -lf /etc/ssh/ssh_host_" + name + "_key.pub"
}

// keyAnswers remembers what was said about the key of a server. Somebody who
// looks at the device first takes longer than many servers wait. The next
// connection must not ask about the same key again.
type keyAnswers struct {
	Prompter
	asked bool
	once  string
}

func (k *keyAnswers) HostKey(ctx context.Context, q HostKeyQuestion) (Decision, error) {
	if k.once != "" && k.once == q.SHA256 {
		return Once, nil
	}
	k.asked = true
	d, err := k.Prompter.HostKey(ctx, q)
	if err == nil && d == Once {
		k.once = q.SHA256
	}
	return d, err
}

// hungUp is a server that went away while the user looked at its key.
type hungUp struct{ error }

func (h hungUp) Unwrap() error { return h.error }
