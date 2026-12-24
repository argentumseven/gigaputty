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
		case strings.Contains(n, "cert"):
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
