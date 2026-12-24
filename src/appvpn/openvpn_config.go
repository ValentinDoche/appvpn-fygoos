package appvpn

// Writer of the configuration given to the OpenVPN client on its standard input.
//
// It guarantees that every option is one of this file, one per line, whatever the
// user's file holds: no script, no plugin, no path, no route nor address set by
// the client, and only the listed options accepted from the server. It has the
// keys of the file, so it is never written to the disk nor to the log; the
// username and password are not in it.

import (
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// openVPNParams is what the OpenVPN client needs to connect to one server.
type openVPNParams struct {
	config             string // written by openVPNConf.render, with the keys
	username, password string // empty when the file needs none
}

// maxUnixPath is the longest path of a unix socket, its final zero left out.
const maxUnixPath = 107

// openVPNAccepted has what a server may set, compared with the start of each
// option. The list ends with a filter that ignores everything else: a server
// could otherwise set a route, a DNS search domain, a device to bind to, or a log
// level that prints keys. push-continuation tells that the list goes on: without
// it, a long one would be taken as complete.
var openVPNAccepted = []string{
	"ifconfig ", "route-gateway ", "topology ", "dhcp-option DNS ", "cipher ", "peer-id ", "protocol-flags ", "key-derivation ",
	"auth-token ", "auth-token-user ", "tun-mtu ", "ping ", "ping-restart ", "push-continuation ", "comp-lzo no", "compress stub",
}

// render writes the configuration to connect to one remote of the file, its name
// resolved by us: the client asks no DNS. The line of the management socket is
// added by openVPNInput.
func (c openVPNConf) render(remote netip.AddrPort, proto string) string {
	var b strings.Builder
	line := func(words ...string) { b.WriteString(strings.Join(words, " ") + "\n") }
	option := func(name, value string) {
		if value != "" {
			line(name, value)
		}
	}
	tcp := proto == protoTCP
	transport := "udp4"
	if tcp {
		transport = "tcp4-client"
	}

	line("client")
	line("dev", tunnelIf)
	line("dev-type tun")
	line("disable-dco") // the kernel module would send the packets as the app's own
	line("proto", transport)
	line("remote", remote.Addr().Unmap().WithZone("").String(), strconv.Itoa(int(remote.Port())))
	line("nobind")
	// App VPN sets the address, the routes and the DNS.
	line("ifconfig-noexec")
	line("route-noexec")
	line("script-security 0")
	// 2.7 runs a script for the DNS by default; 2.6 does not know the option.
	line("ignore-unknown-option dns-updown")
	line("dns-updown disable")
	// One process per attempt: what would restart the client ends it.
	line("remap-usr1 SIGTERM")
	line("auth-retry none")
	line("auth-nocache")
	line("connect-timeout 10")
	line("hand-window 25")
	// Not the client's default of 120 s, which would cut an idle tunnel to a
	// server that sends no ping. The server may still set its own.
	line("ping-restart 0")
	if !tcp {
		line("explicit-exit-notify 1")
	}
	line("verb 1") // from 3, the client prints the username
	line("management-client")
	line("management-hold")
	line("management-up-down")
	if c.needsLogin {
		line("management-query-passwords")
		line("auth-user-pass") // no file: asked on the management socket
	}

	ciphers := []string{"AES-256-GCM", "AES-128-GCM", "CHACHA20-POLY1305"}
	for _, s := range c.ciphers {
		if !slices.Contains(ciphers, s) {
			ciphers = append(ciphers, s)
		}
	}
	line("data-ciphers", strings.Join(ciphers, ":"))
	option("data-ciphers-fallback", c.fallback)
	option("auth", c.auth)
	option("tls-version-min", c.tlsVersion)
	option("tls-cert-profile", c.tlsProfile)
	if c.verifyName != "" {
		line("verify-x509-name", quoteOpenVPN(c.verifyName), c.verifyType)
	}
	if c.remoteCertTLS || c.verifyName == "" {
		// Even when the file does not ask: any customer's certificate could
		// otherwise pose as the server.
		line("remote-cert-tls server")
	}
	if !tcp { // refused with TCP
		option("fragment", c.fragment)
	}
	option("mssfix", c.mssfix)
	option("tun-mtu", c.tunMTU)
	option("reneg-sec", c.renegSec)
	if c.compression != "" {
		line(c.compression)
	}
	if c.tlsAuth != "" {
		option("key-direction", c.keyDirection)
	}

	for _, start := range openVPNAccepted {
		line("pull-filter accept", quoteOpenVPN(start))
	}
	line(`pull-filter reject "comp-lzo"`)
	line(`pull-filter reject "compress"`)
	line(`pull-filter ignore ""`)

	for _, block := range [][2]string{{"ca", c.ca}, {"cert", c.cert}, {"key", c.key},
		{"tls-auth", c.tlsAuth}, {"tls-crypt", c.tlsCrypt}, {"tls-crypt-v2", c.tlsCryptV2}} {
		if block[1] != "" {
			line("<" + block[0] + ">")
			b.WriteString(block[1]) // ends with a line break
			line("</" + block[0] + ">")
		}
	}
	return b.String()
}

// openVPNInput adds the path of the management socket to a configuration.
func openVPNInput(config, socket string) (string, error) {
	if socket == "" || len(socket) > maxUnixPath || hasControl(socket) {
		return "", errors.New("unusable path for the management socket")
	}
	return "management " + quoteOpenVPN(socket) + " unix\n" + config, nil
}

// quoteOpenVPN writes a value as one word, for the configuration and for the
// management socket, which have the same rules. Nothing can escape a line break:
// the caller refuses control characters first.
func quoteOpenVPN(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// hasControl looks at the bytes: a value may not be valid UTF-8.
func hasControl(s string) bool {
	for i := range len(s) {
		if s[i] < ' ' || s[i] == 0x7f {
			return true
		}
	}
	return false
}
