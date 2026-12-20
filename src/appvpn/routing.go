//go:build linux

package appvpn

import "strconv"

// Routing: a "uidrange" rule per selected app sends its sockets to appsTable
// (tunnel default route, "throw" routes for local networks, which hand the
// lookup back to Tailscale's and the main table). The apps' DNS (port 53),
// whatever the resolver, goes to dnsTable (tunnel only); dnsMark keeps it
// there if the kernel reroutes after the DNS rewrite.
const (
	appsTable = "5180"
	dnsTable  = "5181"
	appsPrio  = "5100"
	dnsPrio   = "5099" // before Tailscale's rules (5210 and up)
	dnsMark   = "0x5c0/0xfff"
	// probeMark is set by App VPN's own public IP check: it may use the
	// tunnel (table dnsTable) though root is not a selected app.
	probeMark    = 0x5c2
	probeMarkStr = "0x5c2/0xfff"
)

// localNetworks never go through the tunnel: home network, Docker,
// Tailscale, link-local.
var localNetworks = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16"}

func applyRouting(uids []int) error {
	removeRouting()
	var b batch
	for _, n := range localNetworks {
		b.run("ip", "route", "replace", "throw", n, "table", appsTable)
	}
	b.run("ip", "rule", "add", "fwmark", dnsMark, "lookup", dnsTable, "priority", dnsPrio)
	b.run("ip", "rule", "add", "fwmark", probeMarkStr, "lookup", dnsTable, "priority", dnsPrio)
	for _, uid := range uids {
		r := strconv.Itoa(uid) + "-" + strconv.Itoa(uid)
		for _, proto := range []string{"udp", "tcp"} {
			b.run("ip", "rule", "add", "uidrange", r, "ipproto", proto, "dport", "53", "lookup", dnsTable, "priority", dnsPrio)
		}
		b.run("ip", "rule", "add", "uidrange", r, "lookup", appsTable, "priority", appsPrio)
	}
	return b.err()
}

func removeRouting() {
	for _, prio := range []string{appsPrio, dnsPrio} {
		for remove("ip", "rule", "del", "priority", prio) {
		}
	}
	for _, n := range localNetworks {
		remove("ip", "route", "del", "throw", n, "table", appsTable)
	}
}
