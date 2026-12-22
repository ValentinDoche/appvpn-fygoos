//go:build linux

package appvpn

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"strings"
)

// applyRules sets the firewall, then the routing. The firewall first: it
// blocks what the routing does not send to the tunnel.
func applyRules(fr firewallRules) error {
	if !hasIPv6() {
		return errors.Join(applyFirewall(fr), applyRouting(fr.uids, fr.killSwitch))
	}
	var err error
	fr.prefixes6, err = localPrefixes6()
	return errors.Join(err, applyFirewall(fr), applyRouting(fr.uids, fr.killSwitch),
		applyRouting6(fr.uids, fr.killSwitch, fr.prefixes6))
}

// removeRules deletes all that applyRules sets.
func removeRules() error {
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
	if err := loadRules("iptables", fr); err != nil {
		b.add(err)
	} else {
		b.add(allowLoopbackDNS())
	}
	if hasIPv6() {
		b.add(loadRules("ip6tables", fr))
	}
	return b.err()
}

// loadRules fills our chains, then makes sure that each is called once from
// its parent chain. The jumps are never removed by an update. When a table
// fails, the ones before it are loaded: their jumps are still needed, the kill
// switch (filter table) first.
func loadRules(cmd string, fr firewallRules) error {
	var b batch
	_, err := output(fr.ruleset(cmd), cmd+"-restore", "--noflush")
	b.add(err)
	for _, c := range chains {
		if c.cmd != cmd {
			continue
		}
		found, err := exists(c.cmd, "-t", c.table, "-C", c.parent, "-j", c.name)
		b.add(err)
		if err == nil && !found {
			b.run(c.cmd, "-t", c.table, "-I", c.parent, "-j", c.name)
		}
	}
	return b.err()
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
	for _, line := range strings.Split(out, "\n") {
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

// Cleanup removes the tunnel, the routing rules and the firewall chains.
func Cleanup() error {
	err := removeRules()
	tunnelDown()
	return err
}
