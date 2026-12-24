package appvpn

import (
	"net"
	"net/netip"
	"slices"
)

const tunnelIf = "appvpn0"

// addresses returns the IPv4 addresses of an interface.
func addresses(link net.Interface) ([]netip.Addr, error) {
	list, err := networksOf(link)
	var res []netip.Addr
	for _, p := range list {
		res = append(res, p.Addr())
	}
	return res, err
}

// networksOf returns the same addresses, each with the length of its network.
func networksOf(link net.Interface) ([]netip.Prefix, error) {
	list, err := link.Addrs()
	var res []netip.Prefix
	for _, a := range list {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() {
			res = append(res, p)
		}
	}
	return res, err
}

// ownNetworks are the IPv4 addresses of the NAS with their networks, but for the
// tunnel: a new one may have the address of the one in place.
type ownNetworks []netip.Prefix

func readOwnNetworks() (ownNetworks, error) {
	links, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var res ownNetworks
	for _, link := range links {
		if link.Name != tunnelIf {
			list, _ := networksOf(link) // an interface that has just gone has none
			res = append(res, list...)
		}
	}
	return res, nil
}

// has reports whether a is an address of the NAS itself.
func (n ownNetworks) has(a netip.Addr) bool {
	return slices.ContainsFunc(n, func(p netip.Prefix) bool { return p.Addr() == a })
}

// delivers reports whether the kernel keeps what goes to a on the NAS or on the
// home network, whatever the rules, once the tunnel has the given address: its
// local table comes first. It has the addresses of the NAS, and the broadcast
// address of each of its networks.
func (n ownNetworks) delivers(a, tunnel netip.Addr) bool {
	return a == tunnel || n.has(a) || slices.ContainsFunc(n, func(p netip.Prefix) bool { return a == broadcast(p) })
}

// broadcast is the last address of an IPv4 network, invalid for a network of one
// or two addresses, which has none.
func broadcast(p netip.Prefix) netip.Addr {
	if !p.Addr().Is4() || p.Bits() > 30 {
		return netip.Addr{}
	}
	b := p.Addr().As4()
	for bit := p.Bits(); bit < 32; bit++ {
		b[bit/8] |= 0x80 >> (bit % 8)
	}
	return netip.AddrFrom4(b)
}

// tunnelDNS returns the first of the servers that can be asked through a tunnel
// with this address, invalid when there is none. A resolver of the NAS itself
// would ask by the home connection.
func (n ownNetworks) tunnelDNS(servers []netip.Addr, tunnel netip.Addr) netip.Addr {
	for _, a := range servers {
		if a.Is4() && checkHost(a) == nil && !n.delivers(a, tunnel) {
			return a
		}
	}
	return netip.Addr{}
}

// reach reports whether a is in a network that the NAS is connected to.
func (n ownNetworks) reach(a netip.Addr) bool {
	return slices.ContainsFunc(n, func(p netip.Prefix) bool { return p.Contains(a) })
}

// parseAddr returns an invalid address when s is not one.
func parseAddr(s string) netip.Addr {
	a, _ := netip.ParseAddr(s)
	return a.Unmap()
}
