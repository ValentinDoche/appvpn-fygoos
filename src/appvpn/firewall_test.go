package appvpn

import (
	"flag"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// golden compares got with testdata/<name>.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs (go test -update rewrites it), got:\n%s", path, got)
	}
}

// testRules: two apps, tunnel up on NordVPN, default options.
func testRules() firewallRules {
	return firewallRules{
		uids: []int{1002, 1001}, dns: netip.MustParseAddr("103.86.96.100"), killSwitch: true, blockIPv6: true,
		address: netip.MustParseAddr("10.5.0.2"), source: netip.MustParseAddr("10.5.0.2"), tunnel: "appvpn0", encryptedMark: "0x5c1/0xfff", prefixes6: []string{"2001:db8:1::/64"},
	}
}

func (fr firewallRules) both() string {
	return "# iptables-restore\n" + fr.ruleset(chainsOf("iptables")) + "# ip6tables-restore\n" + fr.ruleset(chainsOf("ip6tables"))
}

func TestRulesetMatchesTheGoldenFile(t *testing.T) {
	for name, change := range map[string]func(*firewallRules){
		"no_apps":                       func(fr *firewallRules) { fr.uids = nil },
		"two_apps_kill_switch_on":       func(*firewallRules) {},
		"kill_switch_off":               func(fr *firewallRules) { fr.killSwitch, fr.blockIPv6 = false, false },
		"kill_switch_off_ipv6_block_on": func(fr *firewallRules) { fr.killSwitch = false },
		"kill_switch_on_ipv6_block_off": func(fr *firewallRules) { fr.blockIPv6 = false },
		"kill_switch_off_tunnel_down": func(fr *firewallRules) {
			fr.killSwitch, fr.blockIPv6, fr.dns, fr.address, fr.source = false, false, netip.Addr{}, netip.Addr{}, netip.Addr{}
		},
		"port_open":   func(fr *firewallRules) { fr.open = openPort{port: 47047, tcp: true, udp: true} },
		"private_dns": func(fr *firewallRules) { fr.uids, fr.dns = []int{1001}, netip.MustParseAddr("10.2.0.1") },
	} {
		t.Run(name, func(t *testing.T) {
			fr := testRules()
			change(&fr)
			golden(t, "firewall_"+name+".rules", fr.both())
		})
	}
}

func TestTheKillSwitchBlocksIPv6WhateverTheIPv6Option(t *testing.T) {
	on, off := testRules(), testRules()
	off.blockIPv6 = false
	if on.ruleset(chainsOf("ip6tables")) != off.ruleset(chainsOf("ip6tables")) {
		t.Error("the IPv6 block follows the option although the kill switch is on")
	}
}

func TestEveryRuleGoesToADeclaredChain(t *testing.T) {
	declared := map[string]bool{}
	for _, c := range chains {
		declared[c.name] = true
	}
	for name := range testRules().chainRules() {
		if !declared[name] {
			t.Errorf("chain %s has rules but is not in chains: they are never loaded", name)
		}
	}
}

func TestAUserSharedByTwoAppsGetsItsRulesOnce(t *testing.T) {
	once, twice := testRules(), testRules()
	twice.uids = append(twice.uids, twice.uids...)
	if once.both() != twice.both() {
		t.Error("duplicate UIDs change the ruleset")
	}
}

func TestTheKillSwitchTableIsLoadedFirst(t *testing.T) {
	if got := testRules().ruleset(chainsOf("iptables")); !strings.HasPrefix(got, "*filter\n") {
		t.Errorf("first table: %.20q", got)
	}
}

func TestTheAddressOfTheTunnelIsGuardedAloneBeforeTheInterfaceHasIt(t *testing.T) {
	address := netip.MustParseAddr("10.5.0.2")
	fr := firewallRules{tunnel: "appvpn0", address: address, source: address}
	const want = `*mangle
:APPVPN_SRC - [0:0]
:APPVPN_DST - [0:0]
-A APPVPN_SRC -o appvpn0 -j RETURN
-A APPVPN_SRC -o lo -j RETURN
-A APPVPN_SRC -s 10.5.0.2 -j DROP
-A APPVPN_SRC -m conntrack --ctrepldst 10.5.0.2 -j DROP
-A APPVPN_DST ! -i appvpn0 -j RETURN
-A APPVPN_DST ! -d 10.5.0.2 -j DROP
-A APPVPN_DST -m conntrack --ctstate ESTABLISHED,RELATED --ctdir REPLY -j RETURN
-A APPVPN_DST -j DROP
COMMIT
`
	if got := fr.ruleset([]firewallChain{sourceChain, destinationChain}); got != want {
		t.Errorf("got:\n%s", got)
	}
}

func TestOnlyAnAnswerWithoutAUserFollowsTheAppsIntoTheTunnel(t *testing.T) {
	rules := testRules().chainRules()["APPVPN_ONLY"]
	want := []string{
		"-m owner --uid-owner 0-4294967294 -j REJECT",
		"-m conntrack --ctstate ESTABLISHED,RELATED -j RETURN",
		"-j REJECT",
	}
	if got := rules[len(rules)-3:]; !slices.Equal(got, want) {
		t.Errorf("last rules = %q, want %q", got, want)
	}
}

func TestTheDNSOfTheAppsIsRewrittenEvenTowardsALoopbackStub(t *testing.T) {
	for _, killSwitch := range []bool{true, false} {
		fr := testRules()
		fr.uids, fr.killSwitch = []int{1001}, killSwitch
		for _, proto := range protocols {
			want := "-m owner --uid-owner 1001 -p " + proto + " --dport 53 -j DNAT --to-destination 103.86.96.100"
			if !slices.Contains(fr.chainRules()["APPVPN_DNS"], want) {
				t.Errorf("kill switch %v: no rule %q", killSwitch, want)
			}
		}
	}
}

func TestDNSOutsideTheTunnelIsRejectedBeforeAnyLocalException(t *testing.T) {
	for _, chain := range []string{"APPVPN_KILL", "APPVPN_KILL6"} {
		rejects, returned := 0, false
		fr := testRules()
		fr.uids = []int{1001}
		for _, r := range fr.chainRules()[chain] {
			switch {
			case strings.Contains(r, "--dport"):
				rejects++
				if returned {
					t.Errorf("%s: %q comes after an exception", chain, r)
				}
			case strings.Contains(r, dnsMark): // already rewritten
			case strings.Contains(r, "--uid-owner") && strings.HasSuffix(r, "RETURN"):
				returned = true
			}
		}
		if rejects != 4 {
			t.Errorf("%s: %d DNS rules, want 4 (udp and tcp, 53 and 853)", chain, rejects)
		}
	}
}

func TestThePortIsOpenOnlyForAProtocolAnAppListensOnAndAnAddressThatIsOurs(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*firewallRules)
		want   string // protocols with a rule, in both chains
	}{
		"both":                          {func(*firewallRules) {}, "udp tcp"},
		"tcp alone":                     {func(fr *firewallRules) { fr.open.udp = false }, "tcp"},
		"nobody listens":                {func(fr *firewallRules) { fr.open.udp, fr.open.tcp = false, false }, ""},
		"no port":                       {func(fr *firewallRules) { fr.open.port = 0 }, ""},
		"kill switch off":               {func(fr *firewallRules) { fr.killSwitch = false }, "udp tcp"},
		"the NAS has this address too":  {func(fr *firewallRules) { fr.source = netip.Addr{} }, ""},
		"the address could not be read": {func(fr *firewallRules) { fr.address, fr.source = netip.Addr{}, netip.Addr{} }, ""},
	} {
		fr := testRules()
		fr.open = openPort{port: 47047, tcp: true, udp: true}
		c.change(&fr)
		for _, chain := range []string{"APPVPN_IN", "APPVPN_DST"} {
			var got []string
			for _, r := range fr.chainRules()[chain] {
				if _, after, ok := strings.Cut(r, "--ctproto "); ok {
					proto, port, _ := strings.Cut(after, " ")
					if got = append(got, proto); port != "--ctorigdstport 47047 -j RETURN" {
						t.Errorf("%s: rule %q", name, r)
					}
				}
			}
			if s := strings.Join(got, " "); s != c.want {
				t.Errorf("%s, %s: open for %q, want %q", name, chain, s, c.want)
			}
		}
	}
}
