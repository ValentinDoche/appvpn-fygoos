//go:build linux

package appvpn

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// applyRules sets the firewall, then the routing. The firewall first: it
// blocks what the routing does not send to the tunnel.
func applyRules(fr firewallRules) error {
	address, err := tunnelAddress()
	return applyRulesFor(fr, address, err)
}

// applyRulesFor is applyRules once the tunnel's address was read. On a failure
// (err), what depends on it stays as it is: the tunnel may be up.
func applyRulesFor(fr firewallRules, address netip.Addr, err error) error {
	if err == nil && address.IsValid() {
		fr.source, err = ownSource(address)
	}
	fr.address, fr.keepAddress = address, err != nil
	var err6 error
	if !hasIPv6() {
		return errors.Join(err, applyFirewall(fr), applyRouting(fr))
	}
	fr.prefixes6, err6 = localPrefixes6()
	return errors.Join(err, err6, applyFirewall(fr), applyRouting(fr), applyRouting6(fr))
}

// removeRules deletes all that applyRules sets, and the tunnel first: without
// the rules, what bears its address would leave by the home connection.
func removeRules() error {
	tunnelDown()
	err := errors.Join(removeFirewall(), removeRouting())
	if hasIPv6() {
		err = errors.Join(err, removeRouting6())
	}
	return err
}

// applyFirewall replaces the content of our chains, one transaction per
// table: the apps are never without their rules. On failure the previous
// rules stay in place.
func applyFirewall(fr firewallRules) error {
	fr.tunnel, fr.encryptedMark = tunnelIf, encryptedMarkStr
	var b batch
	chains4 := chainsOf("iptables")
	if fr.keepAddress {
		chains4 = slices.DeleteFunc(chains4, func(c firewallChain) bool { return c == sourceChain || c == destinationChain })
	}
	if err := loadRules(chains4, fr); err != nil {
		b.add(err)
	} else {
		b.add(allowLoopbackDNS())
	}
	if hasIPv6() {
		b.add(loadRules(chainsOf("ip6tables"), fr))
	}
	return b.err()
}

// loadRules fills the given chains, all of the same command, then makes sure
// that each is called once from its parent chain. The jumps are never removed
// by an update. When a table fails, the ones before it are loaded: their jumps
// are still needed, the kill switch (filter table) first.
func loadRules(chains []firewallChain, fr firewallRules) error {
	var b batch
	_, err := output(fr.ruleset(chains), chains[0].cmd+"-restore", "--noflush")
	b.add(err)
	for _, c := range chains {
		found, err := exists(c.cmd, "-t", c.table, "-C", c.parent, "-j", c.name)
		b.add(err)
		if err == nil && !found {
			b.run(c.cmd, "-t", c.table, "-I", c.parent, "-j", c.name)
		}
	}
	return b.err()
}

// raiseJumps puts our jumps above the rules that other programs added to the same
// chains since: one of these could accept what ours refuse. A jump moves in one
// transaction, and nothing changes when ours are already first.
func raiseJumps() error {
	var b batch
	for _, c := range chains {
		first := slices.IndexFunc(chains, func(o firewallChain) bool { return o.cmd == c.cmd && o.table == c.table })
		if chains[first] != c || c.cmd == "ip6tables" && !hasIPv6() {
			continue // done with the first chain of the table
		}
		var moves string
		for parent, names := range jumpsOf(c.cmd, c.table) {
			listing, err := output("", c.cmd, "-t", c.table, "-S", parent)
			b.add(err)
			moves += jumpMoves(parent, names, listing)
		}
		if moves != "" {
			_, err := output("*"+c.table+"\n"+moves+"COMMIT\n", c.cmd+"-restore", "--noflush")
			b.add(err)
		}
	}
	return b.err()
}

// blockInPlace: the routing sends all these users to our table, and the kill
// switch is called and refuses them. Without the kill switch, the routing and the
// chains are there too, but the chains refuse nobody.
func blockInPlace(uids []int) (bool, error) {
	have, err := currentRuleUIDs()
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(uids, func(uid int) bool { return !slices.Contains(have, uid) }) {
		return false, nil
	}
	for _, c := range chains {
		if c.name != "APPVPN_KILL" && (c.name != "APPVPN_KILL6" || !hasIPv6()) {
			continue
		}
		// First the chain itself: a rule that leads to a missing one is an error.
		checks := [][]string{{"-S", c.name}, {"-C", c.parent, "-j", c.name}}
		for _, uid := range uids {
			checks = append(checks, []string{"-C", c.name, "-m", "owner", "--uid-owner", strconv.Itoa(uid), "-j", "REJECT"})
		}
		for _, check := range checks {
			if found, err := exists(c.cmd, append([]string{"-t", c.table}, check...)...); err != nil || !found {
				return false, err
			}
		}
	}
	return true, nil
}

// guardAddress makes the packets that bear the tunnel's address leave by the
// tunnel or not at all, and that nothing else than what is addressed to it enters
// by the tunnel. It comes before the interface gets the address.
func guardAddress(addr netip.Addr) error {
	source, err := ownSource(addr)
	if err != nil {
		return err
	}
	fr := firewallRules{tunnel: tunnelIf, address: addr, source: source}
	return errors.Join(loadRules([]firewallChain{sourceChain, destinationChain}, fr), updateSourceRule(source))
}

// unguardAddress follows the removal of the interface: the kernel sends nothing
// from an address that it does not have, and the address may be the one of a
// container. An older version, that does not know APPVPN_DST, finds it empty and
// may use a tunnel with another address. As long as the interface is there,
// nothing changes.
func unguardAddress() {
	if st, err := readLink(); err != nil || st.exists {
		return
	}
	for _, c := range []firewallChain{sourceChain, destinationChain} {
		remove(c.cmd, "-t", c.table, "-F", c.name)
	}
	// Its error is ignored, as those above: the tunnel is removed all the same, and a
	// rule that stays opens nothing. The next tunnel or the next apply removes it.
	updateSourceRule(netip.Addr{})
}

// tunnelAddress reads the address of the tunnel, invalid when there is no tunnel.
func tunnelAddress() (netip.Addr, error) {
	link, err := net.InterfaceByName(tunnelIf)
	if err != nil {
		if st, err := readLink(); err != nil || st.exists {
			return netip.Addr{}, errors.Join(err, errors.New("cannot read the tunnel's address"))
		}
		return netip.Addr{}, nil
	}
	addrs, err := addresses(*link)
	if err != nil || len(addrs) == 0 {
		return netip.Addr{}, err
	}
	return addrs[0], nil
}

// ownSource returns addr, or an invalid one when the NAS already has it on
// another interface (a VPN file may give any address): the rules would send the
// NAS's own traffic to the tunnel.
func ownSource(addr netip.Addr) (netip.Addr, error) {
	links, err := net.Interfaces()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, link := range links {
		if link.Name == tunnelIf {
			continue
		}
		// An interface that has just gone has no address left.
		if addrs, _ := addresses(link); slices.Contains(addrs, addr) {
			return netip.Addr{}, nil
		}
	}
	return addr, nil
}

// allowLoopbackDNS lets the DNS that APPVPN_DNS takes from a loopback stub
// (source 127.0.0.1) use the tunnel; without this setting the kernel drops it.
// It would also let the tunnel reach the services listening on 127.0.0.1:
// APPVPN_IN must be in place first. The setting disappears with the interface.
func allowLoopbackDNS() error {
	err := os.WriteFile("/proc/sys/net/ipv4/conf/"+tunnelIf+"/route_localnet", []byte("1"), 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // tunnel down
	}
	return err
}

// hasIPv6 is false when the kernel runs without IPv6: ip6tables fails then,
// and there is nothing to block.
func hasIPv6() bool {
	_, err := os.Stat("/proc/net/if_inet6")
	return err == nil
}

// removeFirewall deletes our chains and their jumps. A chain that is gone has
// no jump left: iptables refuses to delete a chain still in use.
func removeFirewall() error {
	var b batch
	kernel6 := hasIPv6()
	for _, c := range chains {
		if c.cmd == "ip6tables" && !kernel6 {
			continue
		}
		found, err := exists(c.cmd, "-t", c.table, "-S", c.name)
		if err == nil && found {
			for remove(c.cmd, "-t", c.table, "-D", c.parent, "-j", c.name) {
			}
			remove(c.cmd, "-t", c.table, "-F", c.name)
			remove(c.cmd, "-t", c.table, "-X", c.name)
			found, err = exists(c.cmd, "-t", c.table, "-S", c.name)
		}
		switch {
		case errors.Is(err, exec.ErrNotFound): // no iptables, no chain
		case err != nil:
			b.add(err)
		case found:
			b.add(fmt.Errorf("%s: chain %s is still there", c.cmd, c.name))
		}
	}
	return b.err()
}

// localPrefixes6 lists the NAS's global IPv6 prefixes (the home network), so
// local clients still reach the apps over IPv6.
func localPrefixes6() ([]string, error) {
	out, err := output("", "ip", "-6", "-o", "addr", "show", "scope", "global")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var res []string
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[1] == tunnelIf || f[1] == "lo" {
			continue
		}
		p, err := netip.ParsePrefix(f[3])
		if err != nil || p.Bits() == 128 {
			continue
		}
		if s := p.Masked().String(); !seen[s] {
			seen[s] = true
			res = append(res, s)
		}
	}
	return res, nil
}
