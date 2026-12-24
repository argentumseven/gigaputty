package automation

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// AWS is an inventory of EC2 instances. With a key it calls the service
// itself, otherwise the aws program does it with the profile of the user.
type AWS struct {
	HTTP     *http.Client
	KeyID    string
	Secret   string
	Regions  []string
	Endpoint string // for tests and private endpoints
	Run      Runner
	Tool     string
	Profile  string
	now      func() time.Time
}

// Regions splits a list as typed.
func Regions(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' })
}

// instance has the names of the XML answer; those of the program differ only
// in upper case, which JSON does not mind, and in the nesting.
type instance struct {
	ID       string `xml:"instanceId" json:"InstanceId"`
	Type     string `xml:"instanceType" json:"InstanceType"`
	Private  string `xml:"privateIpAddress" json:"PrivateIpAddress"`
	Public   string `xml:"ipAddress" json:"PublicIpAddress"`
	IPv6     string `xml:"ipv6Address" json:"Ipv6Address"`
	DNS      string `xml:"dnsName" json:"PublicDnsName"`
	VPC      string `xml:"vpcId" json:"VpcId"`
	Subnet   string `xml:"subnetId" json:"SubnetId"`
	Image    string `xml:"imageId" json:"ImageId"`
	Key      string `xml:"keyName" json:"KeyName"`
	Platform string `xml:"platformDetails" json:"PlatformDetails"`
	State    struct {
		Name string `xml:"name" json:"Name"`
	} `xml:"instanceState" json:"State"`
	Placement struct {
		Zone string `xml:"availabilityZone" json:"AvailabilityZone"`
	} `xml:"placement" json:"Placement"`
	Tags []struct {
		Key   string `xml:"key" json:"Key"`
		Value string `xml:"value" json:"Value"`
	} `xml:"tagSet>item" json:"Tags"`
}

func (i *instance) host(region string) Host {
	h := Host{ID: i.ID, Name: i.ID, Attrs: map[string][]string{}}
	for _, t := range i.Tags {
		h.attr("tag:"+strings.ToLower(t.Key), t.Value)
		h.attr("tag", t.Key)
		if t.Key == "Name" && t.Value != "" {
			h.Name = t.Value
		} else if !strings.HasPrefix(t.Key, "aws:") && t.Value != "" {
			h.Tags = append(h.Tags, t.Key+"="+t.Value)
		}
	}
	first := i.Public
	for _, a := range []string{i.Private, i.IPv6} {
		if first == "" {
			first = a
		}
	}
	h.Addr = map[string]string{"": first, "public": i.Public, "private": i.Private, "ipv6": i.IPv6, "name": i.DNS, "id": i.ID, "region": region}
	h.attr("name", h.Name)
	h.attr("id", i.ID)
	h.attr("type", i.Type)
	h.attr("vpc", i.VPC)
	h.attr("subnet", i.Subnet)
	h.attr("image", i.Image)
	h.attr("key", i.Key)
	h.attr("region", region)
	h.attr("zone", i.Placement.Zone)
	h.attr("state", i.State.Name)
	system := "linux"
	if strings.Contains(i.Platform, "Windows") {
		system = "windows"
	}
	h.attr("system", system)
	h.attr("address", i.Public, i.Private)
	h.Notes = strings.Join(slices.DeleteFunc([]string{i.ID, i.Type, i.Placement.Zone}, func(s string) bool { return s == "" }), ", ")
	return h
}

func (a *AWS) Check(ctx context.Context) (string, error) {
	n := 0
	_, err := a.Hosts(ctx, func(*Host) bool { n++; return false })
	return plural(n, "instance", "instances") + " in " + plural(len(a.Regions), "region", "regions"), err
}

func (a *AWS) Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error) {
	if len(a.Regions) == 0 {
		return nil, errors.New("AWS: enter at least one region, for example eu-central-1")
	}
	var out []Host
	for _, region := range a.Regions {
		list, err := a.instances(ctx, region)
		if err != nil {
			return nil, err
		}
		for i := range list {
			if list[i].State.Name == "terminated" {
				continue
			}
			if h := list[i].host(region); want(&h) {
				out = append(out, h)
			}
		}
	}
	return out, nil
}

func (a *AWS) instances(ctx context.Context, region string) (out []instance, err error) {
	if strings.Trim(region, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return nil, errors.New("AWS: " + region + " is no region")
	}
	if a.KeyID == "" {
		args := []string{or(a.Tool, "aws"), "ec2", "describe-instances", "--region", region, "--output", "json", "--no-cli-pager"}
		if a.Profile != "" {
			args = append(args, "--profile", a.Profile)
		}
		b, err := output(ctx, a.Run, "", args...)
		if err != nil {
			return nil, err
		}
		var v struct {
			Reservations []struct{ Instances []instance }
		}
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, errors.New("the aws program sent an answer that cannot be read")
		}
		for _, r := range v.Reservations {
			out = append(out, r.Instances...)
		}
		return out, nil
	}
	if a.Secret == "" {
		return nil, errNoToken
	}
	base := a.Endpoint
	if base == "" {
		base = "https://ec2." + region + ".amazonaws.com"
		if strings.HasPrefix(region, "cn-") {
			base += ".cn"
		}
	}
	for next := ""; ; {
		q := url.Values{"Action": {"DescribeInstances"}, "Version": {"2016-11-15"}, "MaxResults": {"1000"}}
		if next != "" {
			q.Set("NextToken", next)
		}
		body := q.Encode()
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/", strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
		now := time.Now
		if a.now != nil {
			now = a.now
		}
		sign(r, []byte(body), a.KeyID, a.Secret, region, "ec2", now().UTC())
		resp, err := a.HTTP.Do(r)
		if err != nil {
			return nil, plain("AWS", err)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		resp.Body.Close()
		if err != nil {
			return nil, plain("AWS", err)
		}
		if resp.StatusCode != http.StatusOK {
			var v struct {
				Message string `xml:"Errors>Error>Message"`
			}
			xml.Unmarshal(b, &v)
			return nil, &StatusError{"AWS", resp.StatusCode, v.Message}
		}
		var v struct {
			Next  string     `xml:"nextToken"`
			Items []instance `xml:"reservationSet>item>instancesSet>item"`
		}
		if err := xml.Unmarshal(b, &v); err != nil {
			return nil, errors.New("AWS sent an answer that cannot be read")
		}
		out = append(out, v.Items...)
		if next = v.Next; next == "" {
			return out, nil
		}
	}
}

// sign adds a signature, version 4, to a request without a query.
func sign(r *http.Request, body []byte, id, secret, region, service string, now time.Time) {
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")
	r.Header.Set("X-Amz-Date", stamp)
	names := []string{"host"}
	values := map[string]string{"host": r.URL.Host}
	for k, v := range r.Header {
		k = strings.ToLower(k)
		names, values[k] = append(names, k), strings.TrimSpace(strings.Join(v, ","))
	}
	slices.Sort(names)
	var head strings.Builder
	for _, n := range names {
		head.WriteString(n + ":" + values[n] + "\n")
	}
	hash := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	mac := func(key []byte, s string) []byte {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(s))
		return m.Sum(nil)
	}
	signed := strings.Join(names, ";")
	request := strings.Join([]string{r.Method, or(r.URL.EscapedPath(), "/"), "", head.String(), signed, hash(body)}, "\n")
	scope := strings.Join([]string{day, region, service, "aws4_request"}, "/")
	key := mac(mac(mac(mac([]byte("AWS4"+secret), day), region), service), "aws4_request")
	sum := hex.EncodeToString(mac(key, strings.Join([]string{"AWS4-HMAC-SHA256", stamp, scope, hash([]byte(request))}, "\n")))
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+id+"/"+scope+", SignedHeaders="+signed+", Signature="+sum)
}
