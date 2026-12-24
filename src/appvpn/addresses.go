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

// reach reports whether a is in a network that the NAS is connected to.
func (n ownNetworks) reach(a netip.Addr) bool {
	return slices.ContainsFunc(n, func(p netip.Prefix) bool { return p.Contains(a) })
}
