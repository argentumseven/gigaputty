package app

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/model"
)

// A Quick Connect match adds safeguards for the lifetime of the tab. It
// never copies an identity, secrets or labels into the connection or history.
func productionCheck(s model.Session, saved []model.Session, err error) string {
	if s.ID != "" || s.Production || s.Protocol == model.ProtoLocal || s.Protocol == model.ProtoSerial || s.Host == "" {
		return ""
	}
	if err != nil {
		return "Saved sessions unavailable. Production safeguards are on."
	}
	for _, x := range saved {
		if x.Production && matchesEndpoint(s, x) {
			return "Matches a saved production endpoint. Verify the device identity."
		}
	}
	return ""
}

func sameHost(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if x, err := netip.ParseAddr(a); err == nil {
		y, err := netip.ParseAddr(b)
		return err == nil && x.Unmap() == y.Unmap()
	}
	return strings.EqualFold(a, b)
}

func matchesEndpoint(a, b model.Session) bool {
	proto := or(a.Protocol, model.ProtoSSH)
	if proto != or(b.Protocol, model.ProtoSSH) || !sameHost(a.Host, b.Host) {
		return false
	}
	port := model.DefaultPort(proto)
	if orN(a.Port, port) != orN(b.Port, port) || !slices.Equal(a.SSH.Jump, b.SSH.Jump) {
		return false
	}
	if a.Proxy.Kind == "" && b.Proxy.Kind == "" {
		return true
	}
	return a.Proxy.Kind == b.Proxy.Kind && sameHost(a.Proxy.Host, b.Proxy.Host) && a.Proxy.Port == b.Proxy.Port && a.Proxy.Username == b.Proxy.Username
}

// Guarded includes explicit labels, endpoint matches and uncertain lookups.
func (i TabInfo) Guarded() bool { return i.Session.Production || i.ProductionCheck != "" }

// Caller holds t.mu.
func (t *Tab) guarded() bool { return t.session.Production || t.productionCheck != "" }
