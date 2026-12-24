package appvpn

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// openVPNLookup is how long the name of one server may take: a file has up to 64.
const openVPNLookup = 6 * time.Second

// errLoginNeeded is for the sign-in: the file asks for a login that was not given.
var errLoginNeeded = errors.New("the file needs a user name and a password")

// openVPNFile uses a .ovpn file from any provider, with the username and
// password that it asks for, if any. The same one serves the brands: nothing in
// a file proves where it comes from, so that is not checked.
type openVPNFile struct {
	resolver *net.Resolver
}

// Verify only reads: the server is asked at the connection, which alone tells
// whether the login is right.
func (o openVPNFile) Verify(_ context.Context, c Credentials) error {
	conf, err := parseOpenVPN(c.Conf)
	if err != nil {
		return err
	}
	if !conf.needsLogin && (c.Username == "" || c.Password == "") {
		return nil // half a login is not used either
	}
	err = checkLogin(c.Username, c.Password)
	if errors.Is(err, errLoginMissing) {
		return errLoginNeeded
	}
	return err
}

func (o openVPNFile) Countries(context.Context) ([]Country, error) { return nil, nil }

// Tunnels has the servers of the file in its order, or in any order when it says
// so: one address of each first, then the other addresses of their names.
func (o openVPNFile) Tunnels(ctx context.Context, c Credentials, _ Location, failed []string) ([]TunnelConfig, error) {
	conf, err := parseOpenVPN(c.Conf)
	if err != nil {
		return nil, err
	}
	var p openVPNParams
	if conf.needsLogin {
		if c.Username == "" || c.Password == "" { // lost by an older version
			return nil, errLoginMissing
		}
		p.username, p.password = c.Username, c.Password
	}
	if conf.random {
		rand.Shuffle(len(conf.remotes), func(i, j int) { conf.remotes[i], conf.remotes[j] = conf.remotes[j], conf.remotes[i] })
	}
	var first, others []TunnelConfig
	fresh := 0
	for _, r := range conf.remotes {
		addrs := o.addresses(ctx, r.host)
		for i, a := range addrs {
			remote := netip.AddrPortFrom(a, r.port)
			p := p
			p.config = conf.render(remote, r.proto)
			tc := TunnelConfig{OpenVPN: &p, Endpoint: remote, Server: r.host,
				ID: fmt.Sprintf("%s/%s", remote, r.proto)}
			if i == 0 {
				first = append(first, tc)
			} else {
				others = append(others, tc)
			}
		}
		if len(addrs) > 0 && !slices.Contains(failed, first[len(first)-1].id()) {
			if fresh++; fresh == maxCandidates {
				break // enough, without asking for the other names
			}
		}
	}
	list := orderCandidates(append(first, others...), failed)
	if len(list) == 0 {
		return nil, errServerNotFound
	}
	return list[:min(len(list), maxCandidates)], nil
}

// addresses are those of a server that can be one: none when its name is not
// found.
func (o openVPNFile) addresses(ctx context.Context, host string) []netip.Addr {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a} // checked by the reader of the file
	}
	ctx, cancel := context.WithTimeout(ctx, openVPNLookup)
	defer cancel()
	found, err := cmp.Or(o.resolver, net.DefaultResolver).LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return nil
	}
	var res []netip.Addr
	for _, a := range found {
		if a = a.Unmap(); a.Is4() && checkHost(a) == nil {
			res = append(res, a)
		}
	}
	return res
}

// blockLines are the long lines of the blocks of a .ovpn file: a part of a key is
// as secret as the whole.
func blockLines(conf string) []string {
	const long = 16
	var res []string
	end := ""
	for line := range strings.Lines(conf) {
		line = strings.TrimSpace(line)
		switch {
		case end == "":
			if len(line) > 2 && line[0] == '<' && line[len(line)-1] == '>' {
				end = "</" + line[1:]
			}
		case strings.HasPrefix(line, end):
			end = ""
		case len(line) >= long && !strings.HasPrefix(line, "-----"):
			res = append(res, line)
		}
	}
	return res
}

// remoteHosts are the servers that a .ovpn file names, even one that is refused.
func remoteHosts(conf string) []string {
	var res []string
	for line := range strings.Lines(conf) {
		if f := strings.Fields(line); len(f) > 1 && strings.TrimPrefix(f[0], "--") == "remote" {
			res = append(res, strings.Trim(f[1], `"'`))
		}
	}
	return res
}
