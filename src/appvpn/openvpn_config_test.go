package appvpn

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var testRemote = netip.MustParseAddrPort("203.0.113.7:1195")

// rendered has the blocks of c replaced by their name, so that no key is here.
func rendered(c openVPNConf, proto string) string {
	text := c.render(testRemote, proto)
	for name, block := range map[string]string{"ca": c.ca, "cert": c.cert, "key": c.key, "static": c.tlsAuth + c.tlsCrypt, "v2": c.tlsCryptV2} {
		if block != "" {
			text = strings.ReplaceAll(text, block, "("+name+")\n")
		}
	}
	return text
}

const goldenFilters = `pull-filter accept "ifconfig "
pull-filter accept "route-gateway "
pull-filter accept "topology "
pull-filter accept "dhcp-option DNS "
pull-filter accept "cipher "
pull-filter accept "peer-id "
pull-filter accept "protocol-flags "
pull-filter accept "key-derivation "
pull-filter accept "auth-token "
pull-filter accept "auth-token-user "
pull-filter accept "tun-mtu "
pull-filter accept "ping "
pull-filter accept "ping-restart "
pull-filter accept "push-continuation "
pull-filter accept "comp-lzo no"
pull-filter accept "compress stub"
pull-filter reject "comp-lzo"
pull-filter reject "compress"
pull-filter ignore ""
`

const goldenExpress = `client
dev appvpn0
dev-type tun
disable-dco
proto udp4
remote 203.0.113.7 1195
nobind
ifconfig-noexec
route-noexec
script-security 0
ignore-unknown-option dns-updown
dns-updown disable
remap-usr1 SIGTERM
auth-retry none
auth-nocache
connect-timeout 10
hand-window 25
ping-restart 0
explicit-exit-notify 1
verb 1
management-client
management-hold
management-up-down
management-query-passwords
auth-user-pass
data-ciphers AES-256-GCM:AES-128-GCM:CHACHA20-POLY1305:AES-256-CBC
data-ciphers-fallback AES-256-CBC
auth SHA512
verify-x509-name "Server" name-prefix
remote-cert-tls server
fragment 1300
mssfix 1200
tun-mtu 1500
comp-lzo no
key-direction 1
` + goldenFilters + `<ca>
(ca)
</ca>
<cert>
(cert)
</cert>
<key>
(key)
</key>
<tls-auth>
(static)
</tls-auth>
`

const goldenTCP = `client
dev appvpn0
dev-type tun
disable-dco
proto tcp4-client
remote 203.0.113.7 1195
nobind
ifconfig-noexec
route-noexec
script-security 0
ignore-unknown-option dns-updown
dns-updown disable
remap-usr1 SIGTERM
auth-retry none
auth-nocache
connect-timeout 10
hand-window 25
ping-restart 0
verb 1
management-client
management-hold
management-up-down
data-ciphers AES-256-GCM:AES-128-GCM:CHACHA20-POLY1305
remote-cert-tls server
` + goldenFilters + `<ca>
(ca)
</ca>
<cert>
(cert)
</cert>
<key>
(key)
</key>
<tls-crypt-v2>
(v2)
</tls-crypt-v2>
`

func TestTheConfigurationOfAnExpressVPNStyleFile(t *testing.T) {
	if got := rendered(mustParseOpenVPN(t, expressOVPN), protoUDP); got != goldenExpress {
		t.Errorf("got\n%s", got)
	}
}

func TestAFileCanOnlyMakeTheTLSStricter(t *testing.T) {
	for lines, want := range map[string]string{
		"tls-version-min 1.3\ntls-cert-profile suiteb\n":    "tls-version-min 1.3 tls-cert-profile suiteb",
		"tls-version-min 1.2\ntls-cert-profile preferred\n": "tls-version-min 1.2 tls-cert-profile preferred",
		"tls-version-min 1.0\ntls-cert-profile insecure\n":  "", // the client's own: 1.2 and legacy
	} {
		var got []string
		for line := range strings.Lines(mustParseOpenVPN(t, with(lines)).render(testRemote, protoUDP)) {
			if strings.HasPrefix(line, "tls-version") || strings.HasPrefix(line, "tls-cert") {
				got = append(got, strings.TrimSpace(line))
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %q, want %q", lines, got, want)
		}
	}
}

func TestTheConfigurationOfATCPFileWithoutLoginNorOptions(t *testing.T) {
	c := mustParseOpenVPN(t, "remote vpn.example 443 tcp\nfragment 1300\n"+inline("ca", ovpnTest.ca)+inline("cert", ovpnTest.cert)+
		inline("key", ovpnTest.key)+inline("tls-crypt-v2", ovpnTest.cryptV2))
	if got := rendered(c, c.remotes[0].proto); got != goldenTCP {
		t.Errorf("got\n%s", got)
	}
}

func TestTheServerCertificateIsAlwaysChecked(t *testing.T) {
	const check = "\nremote-cert-tls server\n"
	noCheck := strings.Replace(plainOVPN, "remote-cert-tls server\n", "", 1)
	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"nothing asked": {noCheck, true}, "asked": {plainOVPN, true}, "a name instead": {ipVanishOVPN, false}, "both": {expressOVPN, true},
		"use of the key": {noCheck + "verify-x509-name a name\nremote-cert-ku a0 88\n", true},
	} {
		if got := mustParseOpenVPN(t, c.text).render(testRemote, protoUDP); strings.Contains(got, check) != c.want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// ownLines matches every line that the writer may produce, out of its blocks.
var ownLines = regexp.MustCompile(`^(client|dev appvpn0|dev-type tun|disable-dco|proto (udp4|tcp4-client)|remote \d+\.\d+\.\d+\.\d+ \d+|nobind|` +
	`ifconfig-noexec|route-noexec|script-security 0|ignore-unknown-option dns-updown|dns-updown disable|remap-usr1 SIGTERM|auth-retry none|auth-nocache|` +
	`connect-timeout 10|hand-window 25|ping-restart 0|explicit-exit-notify 1|verb 1|management-(client|hold|up-down|query-passwords)|auth-user-pass|` +
	`data-ciphers [A-Z0-9:-]+|data-ciphers-fallback [A-Z0-9-]+|auth SHA\d+|tls-version-min 1\.[23]|tls-cert-profile (preferred|suiteb)|verify-x509-name "[A-Za-z0-9 ._=,:@/*-]+" (subject|name|name-prefix)|` +
	`remote-cert-tls server|fragment \d+( mtu)?|mssfix \d+( mtu| fixed)?|tun-mtu \d+|reneg-sec \d+|comp-lzo no|compress stub(-v2)?|key-direction [01]|` +
	`pull-filter (accept|reject) "[a-zA-Z -]+"|pull-filter ignore "")$`)

var ownBlockLines = regexp.MustCompile(`^(-----(BEGIN|END) (CERTIFICATE|(RSA |EC )?PRIVATE KEY|OpenVPN Static key V1|OpenVPN tls-crypt-v2 client key)-----|[A-Za-z0-9+/]{1,64}={0,2})$`)

// checkOwnLines says it on its own, not with the reader nor the writer. It
// returns the names of the options.
func checkOwnLines(t *testing.T, config string) []string {
	t.Helper()
	var names []string
	block := ""
	for line := range strings.SplitSeq(strings.TrimSuffix(config, "\n"), "\n") {
		switch {
		case block != "" && line == "</"+block+">":
			block = ""
		case block != "":
			if !ownBlockLines.MatchString(line) {
				t.Errorf("line in <%s>: %q", block, line)
			}
		case slices.Contains([]string{"<ca>", "<cert>", "<key>", "<tls-auth>", "<tls-crypt>", "<tls-crypt-v2>"}, line):
			block = strings.Trim(line, "<>")
			names = append(names, line)
		default:
			if !ownLines.MatchString(line) || len(line) > 254 {
				t.Errorf("line that is not ours: %q", line)
			}
			name, _, _ := strings.Cut(line, " ")
			if name != "pull-filter" && slices.Contains(names, name) {
				t.Errorf("%s is there twice", name)
			}
			names = append(names, name)
		}
	}
	if block != "" {
		t.Errorf("<%s> does not end", block)
	}
	return names
}

func TestNoValueOfAFileCanAddALineToTheConfiguration(t *testing.T) {
	const evil = "up /bin/sh"
	accepted := 0
	for _, sep := range []string{"\n", "\r", "\r\n", "\x00", "\v", "\f", "\u0085", "\u2028", `\n`, `\\n`, `"`, `\"`, `\\"`, `\`, `\\`, "'", "</ca>\n", "\" name\n", " ", "#", ";", ","} {
		for _, quote := range []string{"", `"`, "'"} {
			value := quote + "a" + sep + evil + quote
			for name := range openVPNUsed {
				for _, line := range []string{name + " " + value, name + " 1300 " + value, name + " a 1 " + value} {
					c, err := parseOpenVPN(plainOVPN + line + "\n" + inline("tls-auth", ovpnTest.static))
					if err != nil {
						continue
					}
					accepted++
					for _, r := range c.remotes {
						if strings.ContainsAny(r.host, " \"\\\n\r") {
							t.Errorf("%q: host %q", line, r.host)
						}
					}
					for _, proto := range []string{protoUDP, protoTCP, value} {
						checkOwnLines(t, c.render(testRemote, proto))
					}
				}
			}
			for name := range openVPNBlocks {
				for _, body := range []string{value + "\n", ovpnTest.ca + value + "\n", ovpnTest.static + value + "\n", value + "\n" + ovpnTest.ca} {
					if c, err := parseOpenVPN(plainOVPN + inline(name, body)); err == nil {
						accepted++
						checkOwnLines(t, c.render(testRemote, protoUDP))
					}
				}
			}
		}
	}
	if accepted < 100 {
		t.Errorf("only %d of the files were accepted: the test proves little", accepted)
	}
	// An address can carry text too, in its zone.
	zone := netip.AddrPortFrom(netip.MustParseAddr("::ffff:203.0.113.7").WithZone("x\n"+evil), 1)
	checkOwnLines(t, mustParseOpenVPN(t, plainOVPN).render(zone, protoUDP))
	zone = netip.AddrPortFrom(netip.MustParseAddr("fe80::1").WithZone("x\n"+evil), 1)
	if text := mustParseOpenVPN(t, plainOVPN).render(zone, protoUDP); strings.Contains(text, evil) {
		t.Errorf("the zone of an address is written:\n%s", text)
	}
}

func TestAQuotedValueIsReadBackAsItWas(t *testing.T) {
	all := ""
	for c := byte(' '); c < 0x7f; c++ {
		all += string(rune(c))
	}
	for _, s := range []string{"", " ", all, `\`, `"`, `\"`, `"\`, `a\\"b`, "#a", ";a", "'a'", "p\u00e4ss \u20ac", `" "up" "/bin/sh`} {
		words, err := splitOption("x " + quoteOpenVPN(s) + " y")
		if err != nil || !slices.Equal(words, []string{"x", s, "y"}) {
			t.Errorf("%q: %q, %v", s, words, err)
		}
	}
}

func TestTheManagementSocketIsTheFirstLine(t *testing.T) {
	got, err := openVPNInput("client\n", `/run/app "vpn"/m`)
	if err != nil || got != `management "/run/app \"vpn\"/m" unix`+"\nclient\n" {
		t.Errorf("%q, %v", got, err)
	}
	for _, path := range []string{"", "/run/a\nup /bin/sh", "/run/a\x00", "/" + strings.Repeat("a", maxUnixPath)} {
		if _, err := openVPNInput("client\n", path); err == nil {
			t.Errorf("%q accepted", path)
		}
	}
}
