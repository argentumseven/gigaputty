package automation

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// Proxmox is an inventory of virtual machines and containers.
type Proxmox struct{ c *Client }

// NewProxmox takes the name of an API token, like root@pam!reader, and its secret.
func NewProxmox(c *Client, id, secret string) *Proxmox {
	secret = strings.TrimSpace(secret)
	if id != "" && !strings.Contains(secret, "!") {
		secret = id + "=" + secret
	}
	if secret != "" {
		c.Header.Set("Authorization", "PVEAPIToken="+secret)
	}
	return &Proxmox{c}
}

func (p *Proxmox) get(ctx context.Context, path string, q url.Values, out any) error {
	v := struct {
		Data any `json:"data"`
	}{out}
	return p.c.Do(ctx, http.MethodGet, p.c.Base.Path+"/api2/json/"+path, q, nil, &v)
}

func (p *Proxmox) Check(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	err := p.get(ctx, "version", nil, &v)
	return "Proxmox VE " + v.Version, err
}

func (p *Proxmox) Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error) {
	var list []struct {
		VMID     int    `json:"vmid"`
		Name     string `json:"name"`
		Node     string `json:"node"`
		Type     string `json:"type"`
		Status   string `json:"status"`
		Tags     string `json:"tags"`
		Pool     string `json:"pool"`
		Template int    `json:"template"`
	}
	if err := p.get(ctx, "cluster/resources", url.Values{"type": {"vm"}}, &list); err != nil {
		return nil, err
	}
	var out []Host
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, x := range list {
		if x.Template != 0 {
			continue
		}
		h := Host{ID: x.Type + "-" + strconv.Itoa(x.VMID), Name: x.Name, Attrs: map[string][]string{}, Addr: map[string]string{"": x.Name, "name": x.Name}}
		kind := "vm"
		if x.Type == "lxc" {
			kind = "container"
		}
		h.attr("kind", kind)
		h.attr("name", x.Name)
		h.attr("id", strconv.Itoa(x.VMID))
		h.attr("node", x.Node)
		h.attr("status", x.Status)
		h.attr("pool", x.Pool)
		h.Tags = strings.FieldsFunc(x.Tags, func(r rune) bool { return r == ';' || r == ',' || r == ' ' })
		h.attr("tag", h.Tags...)
		if !want(&h) {
			continue
		}
		out = append(out, h)
		if x.Status != "running" {
			continue
		}
		addr := h.Addr // shared with the one in out
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			// Without the guest agent there is no address. The name has to do.
			if ip := p.address(ctx, x.Node, x.Type, x.VMID); ip != "" {
				addr[""] = ip
			}
		})
	}
	wg.Wait()
	return out, ctx.Err()
}

func (p *Proxmox) address(ctx context.Context, node, kind string, id int) string {
	base := "nodes/" + path(node, kind, strconv.Itoa(id))
	var ips []string
	if kind == "lxc" {
		var l []struct {
			Name  string `json:"name"`
			Inet  string `json:"inet"`
			Inet6 string `json:"inet6"`
		}
		p.get(ctx, base+"/interfaces", nil, &l)
		for _, i := range l {
			if i.Name != "lo" {
				ips = append(ips, i.Inet, i.Inet6)
			}
		}
	} else {
		var l struct {
			Result []struct {
				Name string `json:"name"`
				IPs  []struct {
					Address string `json:"ip-address"`
				} `json:"ip-addresses"`
			} `json:"result"`
		}
		p.get(ctx, base+"/agent/network-get-interfaces", nil, &l)
		for _, i := range l.Result {
			// Networks inside of the machine, such as those of containers.
			if i.Name == "lo" || strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "br-") || strings.HasPrefix(i.Name, "veth") || strings.HasPrefix(i.Name, "virbr") {
				continue
			}
			for _, a := range i.IPs {
				ips = append(ips, a.Address)
			}
		}
	}
	return best(ips)
}

// best prefers IPv4 and leaves out addresses that cannot be reached from elsewhere.
func best(list []string) string {
	six := ""
	for _, s := range list {
		s, _, _ = strings.Cut(s, "/")
		a, err := netip.ParseAddr(s)
		if err != nil || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
			continue
		}
		if a.Is4() {
			return s
		}
		if six == "" {
			six = s
		}
	}
	return six
}
