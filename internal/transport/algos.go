package transport

import (
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// AlgorithmInfo describes one algorithm for the settings UI.
type AlgorithmInfo struct {
	Name string `json:"name"`
	Weak bool   `json:"weak"`
	PQ   bool   `json:"pq,omitempty"`
}

// AlgorithmCatalog lists everything this build can negotiate.
type AlgorithmCatalog struct {
	KeyExchanges []AlgorithmInfo `json:"kex"`
	Ciphers      []AlgorithmInfo `json:"ciphers"`
	MACs         []AlgorithmInfo `json:"macs"`
	HostKeys     []AlgorithmInfo `json:"hostKeys"`
}

func isPQ(name string) bool {
	return strings.HasPrefix(name, "mlkem") || strings.HasPrefix(name, "sntrup") || strings.Contains(name, "mldsa")
}

// Algorithms returns the catalog in preference order.
func Algorithms() AlgorithmCatalog {
	s, w := ssh.SupportedAlgorithms(), ssh.InsecureAlgorithms()
	join := func(a, b []string) (out []AlgorithmInfo) {
		for _, n := range a {
			out = append(out, AlgorithmInfo{Name: n, PQ: isPQ(n)})
		}
		for _, n := range b {
			out = append(out, AlgorithmInfo{Name: n, Weak: true})
		}
		return out
	}
	return AlgorithmCatalog{
		KeyExchanges: join(s.KeyExchanges, w.KeyExchanges),
		Ciphers:      join(s.Ciphers, w.Ciphers),
		MACs:         join(s.MACs, w.MACs),
		HostKeys:     join(orderHostKeys(s.HostKeys), w.HostKeys),
	}
}

// orderHostKeys puts plain modern keys first; certificates only matter when a
// CA is configured, and upstream lists them (and RSA) first.
func orderHostKeys(in []string) []string {
	rank := func(n string) int {
		switch {
		case strings.Contains(n, "cert"), ssh.IsX509(n):
			return 9
		case n == ssh.KeyAlgoED25519:
			return 0
		case strings.HasPrefix(n, "ecdsa"):
			return 1
		case n == ssh.KeyAlgoRSASHA512:
			return 2
		case n == ssh.KeyAlgoRSASHA256:
			return 3
		}
		return 5
	}
	out := slices.Clone(in)
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

// algorithmSet expands a preset name.
//
//	modern   only algorithms without known weaknesses
//	standard modern plus SHA-1 HMACs and UMAC-64, like current OpenSSH
//	legacy   everything, weakest last
func algorithmSet(preset string, custom model.AlgorithmSet) model.AlgorithmSet {
	s, w := ssh.SupportedAlgorithms(), ssh.InsecureAlgorithms()
	set := model.AlgorithmSet{
		KeyExchanges: s.KeyExchanges, Ciphers: s.Ciphers, MACs: s.MACs, HostKeys: orderHostKeys(s.HostKeys),
	}
	switch preset {
	case "modern":
	case "legacy":
		set.KeyExchanges = append(set.KeyExchanges, w.KeyExchanges...)
		set.Ciphers = append(set.Ciphers, w.Ciphers...)
		set.MACs = append(set.MACs, w.MACs...)
		set.HostKeys = append(set.HostKeys, w.HostKeys...)
	case "custom":
		if len(custom.KeyExchanges) > 0 {
			set.KeyExchanges = custom.KeyExchanges
		}
		if len(custom.Ciphers) > 0 {
			set.Ciphers = custom.Ciphers
		}
		if len(custom.MACs) > 0 {
			set.MACs = custom.MACs
		}
		if len(custom.HostKeys) > 0 {
			set.HostKeys = custom.HostKeys
		}
	default:
		set.MACs = append(set.MACs, ssh.HMACSHA1ETM, ssh.HMACSHA1, ssh.UMAC64ETM, ssh.UMAC64)
	}
	return set
}

// withoutWeak removes the obsolete algorithms. A list that would be empty then
// becomes the one of the strong algorithms.
func withoutWeak(set model.AlgorithmSet) model.AlgorithmSet {
	w, strong := ssh.InsecureAlgorithms(), algorithmSet("modern", model.AlgorithmSet{})
	keep := func(list, weak, other []string) []string {
		out := slices.DeleteFunc(slices.Clone(list), func(n string) bool { return slices.Contains(weak, n) })
		if len(out) == 0 {
			return other
		}
		return out
	}
	return model.AlgorithmSet{
		KeyExchanges: keep(set.KeyExchanges, w.KeyExchanges, strong.KeyExchanges), Ciphers: keep(set.Ciphers, w.Ciphers, strong.Ciphers),
		MACs: keep(set.MACs, w.MACs, strong.MACs), HostKeys: keep(set.HostKeys, w.HostKeys, strong.HostKeys),
	}
}

// weakAlgorithms lists the negotiated algorithms considered obsolete.
func weakAlgorithms(a ssh.NegotiatedAlgorithms) (weak []string) {
	w := ssh.InsecureAlgorithms()
	add := func(list []string, names ...string) {
		for _, n := range names {
			if slices.Contains(list, n) && !slices.Contains(weak, n) {
				weak = append(weak, n)
			}
		}
	}
	add(w.KeyExchanges, a.KeyExchange)
	add(w.HostKeys, a.HostKey)
	add(w.Ciphers, a.Read.Cipher, a.Write.Cipher)
	add(w.MACs, a.Read.MAC, a.Write.MAC)
	return weak
}

// lacking returns the least that has to be allowed for a server that offers
// nothing we accept: the strongest algorithm of each kind that is needed.
func lacking(offer ssh.Algorithms, set model.AlgorithmSet) (add model.AlgorithmSet) {
	all := algorithmSet("legacy", model.AlgorithmSet{})
	pick := func(offered, known, have []string) []string {
		common := func(list []string) int {
			return slices.IndexFunc(list, func(a string) bool { return slices.Contains(offered, a) })
		}
		if len(offered) == 0 || common(have) >= 0 {
			return nil
		}
		if i := common(known); i >= 0 {
			return known[i : i+1 : i+1]
		}
		return nil
	}
	add.KeyExchanges = pick(offer.KeyExchanges, all.KeyExchanges, set.KeyExchanges)
	add.HostKeys = pick(offer.HostKeys, all.HostKeys, set.HostKeys)
	add.Ciphers = pick(offer.Ciphers, all.Ciphers, set.Ciphers)
	for _, c := range slices.Concat(set.Ciphers, add.Ciphers) {
		if slices.Contains(offer.Ciphers, c) {
			if ssh.NeedsMAC(c) {
				add.MACs = pick(offer.MACs, all.MACs, set.MACs)
			}
			break
		}
	}
	return add
}

// named sorts algorithms that the user accepted before into a set.
func named(names []string, set model.AlgorithmSet) model.AlgorithmSet {
	all := algorithmSet("legacy", model.AlgorithmSet{})
	pick := func(known, have []string) (out []string) {
		for _, a := range known {
			if slices.Contains(names, a) && !slices.Contains(have, a) {
				out = append(out, a)
			}
		}
		return out
	}
	return model.AlgorithmSet{KeyExchanges: pick(all.KeyExchanges, set.KeyExchanges), Ciphers: pick(all.Ciphers, set.Ciphers), MACs: pick(all.MACs, set.MACs), HostKeys: pick(all.HostKeys, set.HostKeys)}
}

func join(a, b model.AlgorithmSet) model.AlgorithmSet {
	return model.AlgorithmSet{KeyExchanges: slices.Concat(a.KeyExchanges, b.KeyExchanges), Ciphers: slices.Concat(a.Ciphers, b.Ciphers), MACs: slices.Concat(a.MACs, b.MACs), HostKeys: slices.Concat(a.HostKeys, b.HostKeys)}
}
