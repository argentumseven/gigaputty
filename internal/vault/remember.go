package vault

import "encoding/json"

// Nothing in a portable profile can be read without its passphrase. So that the
// sign-in list has more than an ID, a computer where it was opened remembers the
// name and the preset in the key storage of the account. The folder has none of
// it. Without key storage there is the ID.
type remembered struct {
	Name   string `json:"name"`
	Preset string `json:"preset"`
}

func rememberedAs(id string) string { return "portable-" + id }

// remember is called with auth held and without mu, as key storage can wait for
// the user.
func (p *Profile) remember() {
	if !p.Portable() || p.ring == nil {
		return
	}
	raw, err := json.Marshal(remembered{p.name, p.preset})
	if err != nil {
		return
	}
	at := rememberedAs(p.PortableID())
	if old, err := p.ring.Get(service, at); err != nil || old != string(raw) {
		_ = p.ring.Set(service, at, string(raw))
	}
}

// recall gives a portable profile its name in the list, if it was opened here.
func (u *User) recall(ring Keyring) {
	raw, err := ring.Get(service, rememberedAs(u.ID))
	if err != nil {
		return
	}
	var r remembered
	if json.Unmarshal([]byte(raw), &r) != nil || r.Name == "" || label(r.Name) != r.Name {
		return
	}
	u.Name, u.Preset = r.Name, r.Preset
}

func forget(id string, ring Keyring) { _ = ring.Delete(service, rememberedAs(id)) }
