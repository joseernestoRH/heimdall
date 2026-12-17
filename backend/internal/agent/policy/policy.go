// Package policy defines the private agent's local, deny-by-default destinations.
// It does not grant exceptions to the server's public probe policy.
package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
)

const (
	maxFileBytes = 1 << 20
	maxAliases   = 100
)

var (
	errInvalid = errors.New("invalid private destination policy")
	aliasRE    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	labelRE    = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	numberRE   = regexp.MustCompile(`^(0x[0-9a-f]+|[0-9]+)$`)
	pathRE     = regexp.MustCompile(`^(/[a-zA-Z0-9._~-]+)*/?$`)
)

// Policy is an immutable snapshot. A new configuration requires a new client.
type Policy struct {
	entries map[string]Destination
}

// Destination is a local URL and its exact set of permitted addresses.
type Destination struct {
	URL  string
	Host string
	port string
	ips  map[netip.Addr]bool
}

// Load rejects the entire file on any error. Never surface paths or parser input.
func Load(path string) (*Policy, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open private destination policy")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return nil, errInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, errInvalid
	}
	p := &Policy{entries: make(map[string]Destination)}
	for dec.More() {
		if len(p.entries) == maxAliases {
			return nil, errInvalid
		}
		alias, dst, err := readEntry(dec)
		if _, exists := p.entries[alias]; err != nil || exists {
			return nil, errInvalid
		}
		p.entries[alias] = dst
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim(']') {
		return nil, errInvalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errInvalid
	}
	return p, nil
}

func readEntry(dec *json.Decoder) (string, Destination, error) {
	// Struct unmarshalling silently accepts duplicate and case-folded keys.
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return "", Destination{}, errInvalid
	}
	var alias, raw string
	var ips []netip.Addr
	fields := map[string]any{"alias": &alias, "url": &raw, "ips": &ips}
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || fields[key] == nil || dec.Decode(fields[key]) != nil {
			return "", Destination{}, errInvalid
		}
		delete(fields, key)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') || len(fields) != 0 ||
		!aliasRE.MatchString(alias) || len(ips) == 0 {
		return "", Destination{}, errInvalid
	}
	d, err := parseDestination(raw, ips)
	return alias, d, err
}

func parseDestination(raw string, ips []netip.Addr) (Destination, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" ||
		strings.ContainsAny(raw, "%?#") || strings.HasSuffix(u.Host, ":") ||
		!pathRE.MatchString(u.Path) || strings.Contains("/"+u.Path+"/", "/../") ||
		strings.Contains("/"+u.Path+"/", "/./") {
		return Destination{}, errInvalid
	}
	port := u.Port()
	switch u.Scheme {
	case "http":
		if port == "" {
			port = "80"
		}
		if port != "80" && port != "8080" {
			return Destination{}, errInvalid
		}
	case "https":
		if port == "" {
			port = "443"
		}
		if port != "443" {
			return Destination{}, errInvalid
		}
	default:
		return Destination{}, errInvalid
	}

	d := Destination{URL: raw, Host: u.Hostname(), port: port, ips: make(map[netip.Addr]bool)}
	for _, ip := range ips {
		if !private(ip) || d.ips[ip] {
			return Destination{}, errInvalid
		}
		d.ips[ip] = true
	}
	if literal, err := netip.ParseAddr(d.Host); err == nil {
		if len(ips) != 1 || literal != ips[0] || literal.Is6() != strings.HasPrefix(u.Host, "[") {
			return Destination{}, errInvalid
		}
	} else if strings.HasPrefix(u.Host, "[") || !validName(d.Host) {
		return Destination{}, errInvalid
	}
	return d, nil
}

func validName(host string) bool {
	if len(host) > 253 {
		return false
	}
	numeric := true
	for _, label := range strings.Split(strings.ToLower(host), ".") {
		if !labelRE.MatchString(label) || label == "localhost" || label == "metadata" ||
			label == "instance-data" || label == "ip6-localhost" {
			return false
		}
		numeric = numeric && numberRE.MatchString(label)
	}
	return !numeric
}

var (
	localULA = netip.MustParsePrefix("fd00::/8")
	aws      = netip.MustParsePrefix("fd00:ec2::/32")
	google   = netip.MustParsePrefix("fd20:ce::/32")
)

func private(ip netip.Addr) bool {
	return ip.Zone() == "" && !ip.Is4In6() && ip.IsPrivate() &&
		(ip.Is4() || (localULA.Contains(ip) && !aws.Contains(ip) && !google.Contains(ip)))
}

// Lookup matches the entire alias, without case folding or URL interpolation.
func (p *Policy) Lookup(alias string) (Destination, bool) {
	d, ok := p.entries[alias]
	return d, ok
}

// Pin only selects an address after the entire DNS answer has passed. A
// resolver can represent IPv4 as IPv4-mapped IPv6; always dial canonical IPv4.
func (d Destination) Pin(answers []netip.Addr) (string, bool) {
	if len(answers) == 0 {
		return "", false
	}
	for _, ip := range answers {
		if ip.Zone() != "" || !d.ips[ip.Unmap()] {
			return "", false
		}
	}
	return net.JoinHostPort(answers[0].Unmap().String(), d.port), true
}
