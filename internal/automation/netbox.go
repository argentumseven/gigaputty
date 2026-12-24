package automation

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// NetBox is an inventory of devices and virtual machines.
type NetBox struct{ c *Client }

func NewNetBox(c *Client, token string) *NetBox {
	if token = strings.TrimSpace(token); token != "" {
		kind := "Token "
		if strings.HasPrefix(token, "nbt_") { // second generation of tokens
			kind = "Bearer "
		}
		c.Header.Set("Authorization", kind+token)
	}
	return &NetBox{c}
}

func (n *NetBox) api(p string) string { return n.c.Base.Path + "/api/" + p }

func (n *NetBox) Check(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"netbox-version"`
	}
	if err := n.c.Do(ctx, http.MethodGet, n.api("status/"), nil, nil, &v); err != nil {
		return "", err
	}
	// The status is public on some servers. The devices are what matters.
	if err := n.c.Do(ctx, http.MethodGet, n.api("dcim/devices/"), url.Values{"limit": {"1"}, "brief": {"true"}}, nil, nil); err != nil {
		return "", err
	}
	return strings.TrimSpace("NetBox " + v.Version), nil
}

type nbRef struct {
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Display string `json:"display"`
}

func (r *nbRef) both() []string {
	if r == nil {
		return nil
	}
	return []string{r.Slug, r.Name}
}

type nbIP struct {
	Address string `json:"address"`
}

func (a *nbIP) ip() string {
	if a == nil {
		return ""
	}
	ip, _, _ := strings.Cut(a.Address, "/")
	return ip
}

type nbDevice struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	DeviceType *struct {
		Model        string `json:"model"`
		Slug         string `json:"slug"`
		Manufacturer *nbRef `json:"manufacturer"`
	} `json:"device_type"`
	Role       *nbRef `json:"role"`
	DeviceRole *nbRef `json:"device_role"` // before version 4
	Tenant     *nbRef `json:"tenant"`
	Platform   *nbRef `json:"platform"`
	Site       *nbRef `json:"site"`
	Location   *nbRef `json:"location"`
	Rack       *nbRef `json:"rack"`
	Cluster    *nbRef `json:"cluster"`
	Status     *struct {
		Value string `json:"value"`
	} `json:"status"`
	Serial      string         `json:"serial"`
	PrimaryIP   *nbIP          `json:"primary_ip"`
	PrimaryIP4  *nbIP          `json:"primary_ip4"`
	PrimaryIP6  *nbIP          `json:"primary_ip6"`
	OOB         *nbIP          `json:"oob_ip"`
	Tags        []nbRef        `json:"tags"`
	Description string         `json:"description"`
	Custom      map[string]any `json:"custom_fields"`
}

func (d *nbDevice) host(kind string) Host {
	h := Host{ID: kind + "-" + strconv.Itoa(d.ID), Name: d.Name, Addr: map[string]string{}, Attrs: map[string][]string{}, Notes: d.Description}
	h.Addr[""] = d.PrimaryIP.ip()
	h.Addr["ipv4"], h.Addr["ipv6"], h.Addr["console"], h.Addr["name"] = d.PrimaryIP4.ip(), d.PrimaryIP6.ip(), d.OOB.ip(), d.Name
	h.attr("kind", kind)
	h.attr("name", d.Name)
	h.attr("role", append(d.Role.both(), d.DeviceRole.both()...)...)
	h.attr("tenant", d.Tenant.both()...)
	h.attr("platform", d.Platform.both()...)
	h.attr("site", d.Site.both()...)
	h.attr("location", d.Location.both()...)
	h.attr("rack", d.Rack.both()...)
	h.attr("cluster", d.Cluster.both()...)
	h.attr("serial", d.Serial)
	h.attr("address", d.PrimaryIP.ip())
	if t := d.DeviceType; t != nil {
		h.attr("type", t.Slug, t.Model)
		h.attr("manufacturer", t.Manufacturer.both()...)
	}
	if d.Status != nil {
		h.attr("status", d.Status.Value)
	}
	for _, t := range d.Tags {
		h.attr("tag", t.both()...)
		h.Tags = append(h.Tags, t.Name)
	}
	for k, v := range d.Custom {
		switch v := v.(type) {
		case string:
			h.attr("cf_"+strings.ToLower(k), v)
		case bool:
			h.attr("cf_"+strings.ToLower(k), strconv.FormatBool(v))
		case float64:
			h.attr("cf_"+strings.ToLower(k), strconv.FormatFloat(v, 'f', -1, 64))
		}
	}
	return h
}

func (n *NetBox) Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error) {
	var out []Host
	for _, l := range [][2]string{{"device", "dcim/devices/"}, {"vm", "virtualization/virtual-machines/"}} {
		q := url.Values{"limit": {"1000"}, "exclude": {"config_context"}}
		for p := n.api(l[1]); p != ""; q = nil {
			var page struct {
				Next    string     `json:"next"`
				Results []nbDevice `json:"results"`
			}
			if err := n.c.Do(ctx, http.MethodGet, p, q, nil, &page); err != nil {
				if l[0] == "vm" && isStatus(err, 403, 404) {
					break // the token is only for devices
				}
				return nil, err
			}
			for i := range page.Results {
				if d := &page.Results[i]; d.Name != "" {
					if h := d.host(l[0]); want(&h) {
						out = append(out, h)
					}
				}
			}
			p = page.Next
		}
	}
	return out, nil
}
