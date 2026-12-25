package appvpn

import (
	"fmt"
	"strings"
)

// The options of a .ovpn file, in three lists: used, dropped or refused. One that
// is in none of them refuses the file.

// refusal is why an option refuses the file. The sentence takes its name.
type refusal struct{ reason, text string }

var (
	refusedScript  = refusal{"runs a program", `This file asks to run a program ("%s"), which App VPN never does. Use a file without this option.`}
	refusedFile    = refusal{"uses something else of the computer", `This file uses something outside of itself ("%s"), which App VPN can't use. Use a file without this option.`}
	refusedControl = refusal{"controls the client", `This file changes how OpenVPN is run ("%s"), which only App VPN does. Use a file without this option.`}
	refusedNetwork = refusal{"unsupported mode", `This file uses a mode that App VPN does not support ("%s"). Ask your provider for a standard OpenVPN file.`}
	refusedServer  = refusal{"for a server", `This file is for a server ("%s"). Choose the one for a client.`}
	refusedValue   = refusal{"unusable value", `The option "%s" of this file is not valid.` + textDownloadAgain}
)

// of names the option, always one of our own lists.
func (r refusal) of(option string) error {
	return newOpenVPNError(codeInvalidFile, r.reason+" ("+option+")", fmt.Sprintf(r.text, option))
}

// openVPNRefused has the known options that refuse a file.
var openVPNRefused = optionGroups(map[refusal]string{
	refusedScript: `up down route-up route-pre-down ipchange tls-verify auth-user-pass-verify learn-address client-connect
		client-disconnect client-crresponse tls-crypt-v2-verify tls-export-cert dns-updown`,
	refusedFile: `plugin providers engine pkcs11-providers pkcs11-id pkcs11-id-management pkcs11-pin-cache pkcs11-cert-private
		pkcs11-private-mode pkcs11-protected-authentication cryptoapicert config cd chroot tmp-dir iproute dev-node capath
		crl-verify replay-persist http-proxy-user-pass pkcs12 askpass extra-certs win-sys`,
	refusedControl: `management management-client management-client-auth management-client-group management-client-user
		management-external-cert management-external-key management-forget-disconnect management-hold management-log-cache
		management-query-passwords management-query-proxy management-query-remote management-signal management-up-down
		mark bind-dev local service setcon vrf mktun rmtun`,
	refusedNetwork: `lladdr client-nat http-proxy http-proxy-option http-proxy-override http-proxy-retry http-proxy-timeout socks-proxy
		socks-proxy-retry secret ifconfig ifconfig-ipv6 static-challenge connection peer-fingerprint verify-hash no-replay
		keying-material-exporter gremlin shaper multihome passtos`,
	refusedServer: `tls-server mode server server-ipv6 server-bridge port-share dh push client-to-client client-config-dir
		ifconfig-pool ifconfig-pool-persist ifconfig-push max-clients duplicate-cn username-as-common-name verify-client-cert
		client-cert-not-required auth-gen-token iroute`,
})

// openVPNDropped has the options that change nothing: App VPN routes, sets the
// DNS and starts the client again by itself, and writes its own timeouts. The
// client's own list of TLS ciphers is at least as strong as those of the files.
var openVPNDropped = strings.Fields(`route route-ipv6 route-gateway route-metric route-delay route-method route-nopull route-noexec
	redirect-gateway redirect-private block-ipv6 dhcp-option dns block-outside-dns register-dns ip-win32 windows-driver
	ifconfig-nowarn ifconfig-noexec topology tun-ipv6 pull-filter allow-pull-fqdn persist-key persist-tun persist-remote-ip
	persist-local-ip resolv-retry connect-retry connect-retry-max connect-timeout server-poll-timeout hand-window tran-window
	tls-timeout ping ping-restart ping-exit ping-timer-rem keepalive inactive explicit-exit-notify float fast-io sndbuf rcvbuf
	socket-flags txqueuelen tun-mtu-extra tun-mtu-max link-mtu udp-mtu mtu-disc mtu-test verb mute mute-replay-warnings
	replay-window auth-nocache auth-retry keysize ncp-disable compat-mode comp-noadapt allow-compression remote-random-hostname
	push-peer-info script-security setenv setenv-safe ignore-unknown-option user group nice mlock daemon
	tls-version-max tls-cipher tls-ciphersuites tls-groups ecdh-curve log log-append status status-version syslog
	writepid suppress-timestamps machine-readable-output errors-to-stderr disable-occ disable-dco opt-verify lport bind up-restart
	down-pre up-delay remap-usr1`)

// resolverScripts only set the DNS, which App VPN does itself.
var resolverScripts = []string{"update-resolv-conf", "update-systemd-resolved", "client.up", "client.down"}

func optionGroups(groups map[refusal]string) map[string]refusal {
	res := map[string]refusal{}
	for r, names := range groups {
		for name := range strings.FieldsSeq(names) {
			res[name] = r
		}
	}
	return res
}

// openVPNOption is an option that is used, with the number of its parameters.
type openVPNOption struct {
	min, max int
	use      func(r *openVPNReader, args []string) error
}

// openVPNUsed has the options that are read. A block is in openVPNBlocks.
var openVPNUsed = map[string]openVPNOption{
	"client": {0, 0, ignored}, "pull": {0, 0, ignored}, "tls-client": {0, 0, ignored}, "nobind": {0, 0, ignored},
	"dev":           {1, 1, func(r *openVPNReader, a []string) error { r.dev = a[0]; return nil }},
	"dev-type":      {1, 1, func(r *openVPNReader, a []string) error { r.devType = a[0]; return nil }},
	"proto":         {1, 1, func(r *openVPNReader, a []string) error { r.proto = a[0]; return nil }},
	"proto-force":   {1, 1, func(r *openVPNReader, a []string) error { r.forced = a[0]; return nil }},
	"port":          {1, 1, func(r *openVPNReader, a []string) error { r.port = a[0]; return nil }},
	"rport":         {1, 1, func(r *openVPNReader, a []string) error { r.port = a[0]; return nil }},
	"remote":        {1, 3, readRemote},
	"remote-random": {0, 0, func(r *openVPNReader, _ []string) error { r.conf.random = true; return nil }},
	// The path of a file with the login is dropped: the user gives it.
	"auth-user-pass": {0, 1, func(r *openVPNReader, _ []string) error { r.conf.needsLogin = true; return nil }},
	"ca":             {1, 1, wantsFile("ca")},
	"cert":           {1, 1, wantsFile("cert")},
	"key":            {1, 1, wantsFile("key")},
	"tls-crypt":      {1, 1, wantsFile("tls-crypt")},
	"tls-crypt-v2":   {1, 2, wantsFile("tls-crypt-v2")},
	"tls-auth": {1, 2, func(r *openVPNReader, a []string) error {
		if len(a) == 2 {
			if err := readDirection(r, a[1:]); err != nil {
				return err
			}
		}
		return wantsFile("tls-auth")(r, a)
	}},
	"key-direction":         {1, 1, readDirection},
	"auth":                  {1, 1, readAuth},
	"cipher":                {1, 1, readCipher},
	"data-ciphers-fallback": {1, 1, readCipher},
	"data-ciphers":          {1, 1, readCiphers},
	"ncp-ciphers":           {1, 1, readCiphers},
	"verify-x509-name":      {1, 2, readVerifyName},
	"remote-cert-tls":       {1, 1, readCertType("remote-cert-tls")},
	"ns-cert-type":          {1, 1, readCertType("ns-cert-type")},
	// Both name the use of the certificate: our own check of it is as strict.
	"remote-cert-ku":   {0, maxOpenVPNWords, func(r *openVPNReader, _ []string) error { r.conf.remoteCertTLS = true; return nil }},
	"remote-cert-eku":  {1, 1, func(r *openVPNReader, _ []string) error { r.conf.remoteCertTLS = true; return nil }},
	"fragment":         {1, 2, readFragment},
	"mssfix":           {0, 2, readMSSFix},
	"tun-mtu":          {1, 2, readTunMTU},
	"reneg-sec":        {1, 2, readRenegSec},
	"tls-version-min":  {1, 2, readTLSVersion},
	"tls-cert-profile": {1, 1, readTLSProfile},
	"comp-lzo":         {0, 1, readCompLZO},
	"compress":         {0, 1, readCompress},
}

// openVPNBlocks has the options that may be written as <name>...</name>.
var openVPNBlocks = map[string]func(r *openVPNReader, text string) error{
	"ca":           readAuthorities,
	"cert":         readChain,
	"key":          readPrivateKey,
	"tls-auth":     func(r *openVPNReader, text string) (err error) { r.conf.tlsAuth, err = staticKey(text); return err },
	"tls-crypt":    func(r *openVPNReader, text string) (err error) { r.conf.tlsCrypt, err = staticKey(text); return err },
	"tls-crypt-v2": readTLSCryptV2,
	// The login of the file is not kept: the user gives it.
	"auth-user-pass": func(r *openVPNReader, _ string) error { r.conf.needsLogin = true; return nil },
}
