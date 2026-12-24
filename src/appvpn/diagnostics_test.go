package appvpn

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// Canaries: planted in the settings, the state, the commands and the log.
const (
	canaryToken      = "canary-token-of-the-account"
	canaryHost       = "Home.Canary.example"
	canaryHomeIP     = "203.0.113.77"
	canaryEndpoint   = "198.51.100.20"
	canaryPrefix     = "2001:db8:77:100::"
	canaryDNS        = "9.9.9.9"
	canaryOldHost    = "old.canary.example"
	canaryTunnelHost = "tunnel.canary.example"
	canaryTunnelAddr = "198.51.100.60"
	canaryRepairHost = "repair.canary.example"
	canaryOldToken   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func canaryKey(b byte) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(rune(b)), 32)))
}

var (
	canaryPrivate  = canaryKey('p')
	canaryShared   = canaryKey('s')
	canaryNordLynx = canaryKey('n') // never in the settings
	// Of the tunnel in place. In the text without the "=": only its value tells
	// that it is a key.
	canaryTunnelKey    = canaryKey('t')
	canaryTunnelShared = canaryKey('u')
)

func canaryConfig() Config {
	cfg := defaultConfig()
	cfg.Provider, cfg.Token = ProviderNordVPN, canaryToken
	cfg.Conf = "[Interface]\nPrivateKey = " + canaryPrivate + "\nAddress = 10.2.0.2/32\nDNS = " + canaryDNS +
		"\n[Peer]\nPublicKey = " + canaryKey('k') + "\nPresharedKey = " + canaryShared + "\nEndpoint = " + canaryHost + ":51820\n"
	cfg.Apps, cfg.AppUIDs = []string{"mine"}, map[string]int{"mine": 21001}
	return cfg
}

func canaryTunnel() TunnelConfig {
	return TunnelConfig{PrivateKey: []byte(strings.Repeat("t", 32)), PresharedKey: []byte(strings.Repeat("u", 32)),
		Endpoint: netip.MustParseAddrPort(canaryTunnelAddr + ":51820"), Server: canaryTunnelHost, DNS: netip.MustParseAddr(canaryDNS)}
}

// canaryText puts every canary in one line.
func canaryText() string {
	return strings.Join([]string{canaryToken, canaryPrivate, canaryShared, strings.TrimRight(canaryPrivate, "="), "key=" + canaryNordLynx,
		canaryOldToken, canaryHost + ":51820", strings.ToLower(canaryHost), canaryHomeIP + "/32", "(" + canaryHomeIP + ":443)", "dial " + canaryHomeIP + ":443: refused",
		"::ffff:" + canaryHomeIP, canaryPrefix + "/64", "[" + canaryPrefix + "1]:443", canaryPrefix + "a2: refused",
		strings.ToUpper(canaryPrefix) + "B", canaryPrefix + "1%eth0", canaryEndpoint,
		strings.TrimRight(canaryTunnelKey, "="), strings.TrimRight(canaryTunnelShared, "="), canaryTunnelHost, canaryTunnelAddr + ":51820"}, " ")
}

func canaryLog() string {
	return "2026/12/23 10:11:12 connected to " + canaryOldHost + " (198.51.100.30:51820)\n" +
		"2026/12/23 10:11:13 no handshake from " + canaryOldHost + " since: cannot reach the provider\n" +
		"2026/12/23 10:11:13 tunnel: its routes were gone: repaired, waiting for " + canaryRepairHost + "\n" +
		"2026/12/23 10:11:14 " + canaryText() + "\n" +
		"2026/12/23 10:11:15 unfinished 203.0.1"
}

func canaryCommands(_, name string, args ...string) (string, error) {
	if name == "ip6tables" {
		return "", errors.New("ip6tables: " + canaryText())
	}
	if slices.Contains(args, "rule") {
		return "5099:\tfrom all lookup 5181 " + canaryText() + "\n5210:\tfrom all lookup 52\n", nil
	}
	return canaryText(), nil
}

func expectNoCanary(t *testing.T, text string) {
	t.Helper()
	lower := strings.ToLower(text)
	for name, canary := range map[string]string{
		"token": canaryToken, "token of an old account": canaryOldToken, "private key": strings.TrimRight(canaryPrivate, "="),
		"preshared key": canaryShared, "NordLynx key": canaryNordLynx, "home IPv4": canaryHomeIP, "home IPv6 prefix": "2001:db8",
		"endpoint": canaryHost, "endpoint address": canaryEndpoint, "old endpoint": canaryOldHost, "old endpoint address": "198.51.100.30",
		"unfinished line": "203.0.1", "tunnel's key": strings.TrimRight(canaryTunnelKey, "="),
		"tunnel's preshared key": strings.TrimRight(canaryTunnelShared, "="), "tunnel's server": canaryTunnelHost,
		"tunnel's address": canaryTunnelAddr, "server after a repair": canaryRepairHost,
	} {
		if strings.Contains(lower, strings.ToLower(canary)) {
			t.Errorf("%s: %s in the diagnostics:\n%s", name, canary, text)
		}
	}
}

func canaryDiagnostics(t *testing.T, homeIP string) string {
	t.Helper()
	dir := t.TempDir()
	writeState(t, dir, logFile, canaryLog())
	lines, err := lastLogLines(dir, diagnosticsLogLines)
	if err != nil || len(lines) != 4 {
		t.Fatalf("log lines %q, %v", lines, err)
	}
	return diagnostics{
		Version: "1.2.3-4", State: "connected", Provider: ProviderWireGuard, Server: canaryHost,
		Apps: []string{"mine"}, Network: networkState(canaryCommands), Log: lines,
	}.text(newScrubber(canaryConfig(), canaryTunnel(), canaryDNS, homeIP, lines))
}

func TestNoSecretOfTheSettingsAppearsInTheDiagnostics(t *testing.T) {
	expectNoCanary(t, canaryDiagnostics(t, canaryHomeIP))
}

func TestTheHomeAddressesAreNotInTheDiagnosticsEvenWhenNotKnown(t *testing.T) {
	text := canaryDiagnostics(t, "")
	expectNoCanary(t, text)
	if strings.Contains(text, "<home-ip>") || !strings.Contains(text, "<ip-1>") {
		t.Errorf("an unknown address needs a neutral placeholder:\n%s", text)
	}
	if text := canaryDiagnostics(t, canaryHomeIP); !strings.Contains(text, "<home-ip>") {
		t.Errorf("the home address has no placeholder of its own:\n%s", text)
	}
}

func scrubbed(cfg Config, dns, homeIP, text string) string {
	return newScrubber(cfg, TunnelConfig{}, dns, homeIP, strings.Split(text, "\n")).scrub(text)
}

func TestTheTunnelDNSAndThePrivateAddressesAreKept(t *testing.T) {
	text := "2026/12/23 10:11:12 -j DNAT --to-destination 9.9.9.9 -d 103.86.96.100 throw 10.0.0.0/8 172.16.0.0/12 192.168.1.20:53: " +
		"100.64.0.0/10 169.254.0.0/16 127.0.0.53 0.0.0.0/0 fe80::/10 fc00::/7 fd12:3456::1 ::1 ::/0 :APPVPN_KILL - [0:0] 23:59:59.123456:"
	if got := scrubbed(defaultConfig(), "9.9.9.9", "", text); got != text {
		t.Errorf("got  %s\nwant %s", got, text)
	}
}

func TestOnlyTheServersOfNordVPNAreShown(t *testing.T) {
	nord := "connected to fr123.nordvpn.com (198.51.100.40:51820)\nno handshake from fr123.nordvpn.com since 2026-12-23T10:11:12+01:00: reconnecting"
	if got := scrubbed(defaultConfig(), "", "", nord); got != nord {
		t.Errorf("NordVPN: %s", got)
	}
	for text, want := range map[string]string{
		"connected to vpn.example (198.51.100.40:51820)": "connected to <vpn-server> (<ip-1>:51820)",
		"connected to 198.51.100.40 (198.51.100.40:1)":   "connected to <ip-1> (<ip-1>:1)",
		`endpoint "vpn.example:x": invalid, vpn.example`: `endpoint "<vpn-server>:x": invalid, <vpn-server>`,
		"tunnel: vpn.example answers again":              "tunnel: <vpn-server> answers again",
		"no answer from vpn.example after the repair":    "no answer from <vpn-server> after the repair",
		"endpoint vpn.example must be IPv4":              "endpoint <vpn-server> must be IPv4",
		"transport endpoint is not connected, this is":   "transport endpoint is not connected, this is",
	} {
		if got := scrubbed(defaultConfig(), "", "", text); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	if got := scrubbed(defaultConfig(), canaryHomeIP, canaryHomeIP, nord+" "+canaryHomeIP); strings.Contains(got, canaryHomeIP) {
		t.Errorf("the home address is shown when it is also the DNS: %s", got)
	}
}

func TestTheServerOfAFileThatIsNowRefusedIsHidden(t *testing.T) {
	cfg := canaryConfig()
	cfg.Conf += "[Peer]\n"
	if got := scrubbed(cfg, "", "", "at "+canaryHost); got != "at <vpn-server>" {
		t.Errorf("got %s", got)
	}
}

// brokenTexts are not valid UTF-8, or look like a regular expression.
var brokenTexts = []string{"\xff", "\xff\xfe.example", "vpn\xc3.example", "\xed\xa0\x80h", "a\x00b", "(", "+*", `\`, `\Q\E`, "a{1001}", "(?", "\ufffd"}

func TestTextThatIsNotUTF8IsHiddenToo(t *testing.T) {
	for _, bad := range brokenTexts {
		fromFile, fromTunnel, token := defaultConfig(), canaryTunnel(), defaultConfig()
		fromFile.Conf = "[Interface]\n[Peer]\nEndpoint=" + bad + ":1\n"
		fromTunnel.Server = bad
		token.Token = bad
		for name, s := range map[string]*scrubber{
			"file":   newScrubber(fromFile, TunnelConfig{}, "", "", nil),
			"tunnel": newScrubber(defaultConfig(), fromTunnel, "", "", nil),
			"token":  newScrubber(token, TunnelConfig{}, "", "", nil),
			"log":    newScrubber(defaultConfig(), TunnelConfig{}, "", "", []string{"no answer from " + bad + " after the repair"}),
		} {
			want := "at <vpn-server> now"
			if name == "token" {
				want = "at <secret> now"
			}
			if got := s.scrub("at " + bad + " now"); got != want {
				t.Errorf("%s, %q: %q", name, bad, got)
			}
		}
	}
}

func FuzzNewScrubber(f *testing.F) {
	for _, bad := range brokenTexts {
		f.Add(bad, bad, "connected to "+bad+" ("+bad+")")
	}
	f.Add(canaryToken, canaryHost+":51820", canaryLog())
	f.Fuzz(func(t *testing.T, token, endpoint, line string) {
		cfg, tunnel := defaultConfig(), canaryTunnel()
		cfg.Token, tunnel.Server = token, endpoint
		cfg.Conf = "[Interface]\nPrivateKey=" + token + "\n[Peer]\nEndpoint=" + endpoint
		newScrubber(cfg, tunnel, endpoint, token, strings.Split(line, "\n")).scrub(line)
	})
}

func TestTheDiagnosticsShowTheAgeOfTheLastHandshake(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	for want, at := range map[string]time.Time{
		"Last handshake: 1m35s ago\n": now.Add(-95 * time.Second),
		"Last handshake: 0s ago\n":    now.Add(time.Hour), // the clock was changed
		"Last handshake: (none)\n":    {},
	} {
		text := diagnostics{Handshake: ago(at, now)}.text(newScrubber(defaultConfig(), TunnelConfig{}, "", "", nil))
		if !strings.Contains(text, want) {
			t.Errorf("%q missing in:\n%s", want, text)
		}
	}
}

func TestTheSameAddressKeepsTheSamePlaceholder(t *testing.T) {
	got := scrubbed(defaultConfig(), "", "", "2001:db8::1 8.8.8.8 2001:DB8:0::1/64 8.8.4.4 8.8.8.8:53")
	if want := "<ipv6-1> <ip-1> <ipv6-1>/64 <ip-2> <ip-1>:53"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestTheDiagnosticsShowOnlyOurRules(t *testing.T) {
	res := networkState(func(_, _ string, args ...string) (string, error) {
		if slices.Contains(args, "rule") {
			return "0:\tfrom all lookup local\n5100:\tfrom all uidrange 21001-21001 lookup 5180\n5210:\tfrom all fwmark 0x80000/0xff0000 lookup main\n", nil
		}
		return "", errors.New("no such table")
	})
	if res[0].output != "5100:\tfrom all uidrange 21001-21001 lookup 5180" {
		t.Errorf("rules: %q", res[0].output)
	}
	if last := res[len(res)-1]; last.command != "ip6tables -t filter -S APPVPN_KILL6" || last.output != "failed: no such table" {
		t.Errorf("last command: %+v", last)
	}
}

func TestTheDiagnosticsShowTheLastLinesAcrossARotation(t *testing.T) {
	dir := t.TempDir()
	var older, newer strings.Builder
	for i := range 300 {
		fmt.Fprintf(&older, "older %d\n", i)
	}
	for i := range 50 {
		fmt.Fprintf(&newer, "newer %d\n", i)
	}
	writeState(t, dir, logFiles[1], older.String())
	writeState(t, dir, logFiles[0], newer.String())
	lines, err := lastLogLines(dir, diagnosticsLogLines)
	if err != nil || len(lines) != diagnosticsLogLines || lines[0] != "older 150" || lines[199] != "newer 49" {
		t.Errorf("%d lines, %v: %q", len(lines), err, lines)
	}
}

func TestTheServerOfANordVPNTunnelIsShown(t *testing.T) {
	tunnel := canaryTunnel()
	tunnel.Server = "ch375.nordvpn.com"
	text := "Trying ch375.nordvpn.com at " + canaryTunnelAddr
	if got := newScrubber(defaultConfig(), tunnel, "", "", nil).scrub(text); got != text {
		t.Errorf("got %s", got)
	}
}

func TestTheServerOfAFileIsHiddenEvenWhenItIsAlsoItsDNS(t *testing.T) {
	cfg := defaultConfig()
	cfg.Conf = "[Interface]\nPrivateKey = " + canaryPrivate + "\nAddress = 10.2.0.2/32\nDNS = " + canaryEndpoint +
		"\n[Peer]\nPublicKey = " + canaryKey('k') + "\nEndpoint = " + canaryEndpoint + ":51820\n"
	tunnel := canaryTunnel()
	tunnel.DNS = tunnel.Endpoint.Addr()
	for name, s := range map[string]*scrubber{
		"file":   newScrubber(cfg, TunnelConfig{}, canaryEndpoint, "", nil),
		"tunnel": newScrubber(defaultConfig(), tunnel, canaryTunnelAddr, "", nil),
	} {
		if got := s.scrub(canaryEndpoint + " " + canaryTunnelAddr); got != "<ip-1> <ip-2>" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestAPasswordThatHoldsTheUserNameIsHiddenWhole(t *testing.T) {
	cfg := defaultConfig()
	cfg.Username, cfg.Password = "p1234567", "x-p1234567-y"
	if got := scrubbed(cfg, "", "", "log: x-p1234567-y p1234567"); got != "log: <secret> <secret>" {
		t.Errorf("got %s", got)
	}
}

// A new field of Credentials is hidden by secrets, or listed here with the reason.
func TestEveryCredentialIsHiddenInTheDiagnostics(t *testing.T) {
	notSecret := map[string]string{"ConfName": "only a name, never written to the log"}
	eachCredential(t, func(name string) {
		cfg, canary := defaultConfig(), "canary of "+name
		credentialField(&cfg.Credentials, name).SetString(canary)
		if got := scrubbed(cfg, "", "", "log: "+canary); notSecret[name] == "" && got != "log: <secret>" {
			t.Errorf("%s is shown: add it to Credentials.secrets: %s", name, got)
		}
	})
}

func TestThePortAndWhatGivesItAreHiddenInTheDiagnostics(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte(`{"token":"canary-inside","port":47047,"expires_at":"2099-01-01T00:00:00Z"}`))
	cfg := defaultConfig()
	cfg.setClaim(portClaim{payload, "canary-signature"})
	const rule = "-A APPVPN_IN -d 10.5.0.2 -m conntrack --ctproto tcp --ctorigdstport "
	if got := scrubbed(cfg, "", "", payload+" canary-signature canary-inside "+rule+"47047 -j RETURN"); got != "<secret> <secret> <secret> "+rule+"<secret> -j RETURN" {
		t.Error(got)
	}
	text := diagnostics{Port: "active", QBittorrent: "login_needed"}.text(newScrubber(cfg, TunnelConfig{}, "", "", nil))
	if !strings.Contains(text, "Port forwarding: active\nPort in qBittorrent: login_needed\n") {
		t.Errorf("no state of the port:\n%s", text)
	}
	if text := (diagnostics{}).text(newScrubber(cfg, TunnelConfig{}, "", "", nil)); strings.Contains(text, "Port") {
		t.Errorf("a port for a provider that has none:\n%s", text)
	}
}
