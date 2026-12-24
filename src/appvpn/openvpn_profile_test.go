package appvpn

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// ovpnMaterial is made by the test, always the same: a CA, an expired one, and a
// client certificate with its key.
type ovpnMaterial struct{ ca, oldCA, cert, key, otherKey, static, cryptV2 string }

var ovpnTest = makeOVPNMaterial()

var ovpnExpiry = time.Date(2090, 1, 1, 0, 0, 0, 0, time.UTC)

func pemText(kind string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
}

func ovpnCertificate(name string, until time.Time, public crypto.PublicKey, signer crypto.Signer) string {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: until, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, public, signer)
	if err != nil {
		panic(err)
	}
	return pemText("CERTIFICATE", der)
}

func pkcs8(key any) string {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		panic(err)
	}
	return pemText("PRIVATE KEY", der)
}

func makeOVPNMaterial() ovpnMaterial {
	seed := func(b byte) ed25519.PrivateKey {
		return ed25519.NewKeyFromSeed([]byte(strings.Repeat(string(rune(b)), ed25519.SeedSize)))
	}
	ca, client := seed(1), seed(2)
	return ovpnMaterial{
		ca:       ovpnCertificate("ca", ovpnExpiry, ca.Public(), ca),
		oldCA:    ovpnCertificate("old", time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC), ca.Public(), ca),
		cert:     ovpnCertificate("client", ovpnExpiry, client.Public(), ca),
		key:      pkcs8(client),
		otherKey: pkcs8(seed(3)),
		static:   staticKeyBegin + "\n" + strings.Repeat("0123456789abcdef0123456789ABCDEF\n", 16) + staticKeyEnd + "\n",
		cryptV2:  pemText(tlsCryptV2Type, []byte(strings.Repeat("k", 600))),
	}
}

func inline(option, text string) string { return "<" + option + ">\n" + text + "</" + option + ">\n" }

// The files are written from the notes on each provider, with names of no one.
var (
	genericFile = "client\ndev tun\nproto udp\nremote vpn.example 1194\nresolv-conf retry\n"

	plainOVPN = "client\ndev tun\nproto udp\nremote 203.0.113.7 1194\nauth-user-pass\nremote-cert-tls server\ncipher AES-256-GCM\n" +
		inline("ca", ovpnTest.ca)

	expressOVPN = `# made for the tests
dev tun
fast-io
persist-key
persist-tun
nobind
remote city-1-ca-version-2.expressnetw.example 1195

remote-random
pull
comp-lzo no
tls-client
verify-x509-name Server name-prefix
ns-cert-type server
key-direction 1
route-method exe
route-delay 2
tun-mtu 1500
fragment 1300
mssfix 1200
verb 3
cipher AES-256-CBC
keysize 256
auth SHA512
sndbuf 524288
rcvbuf 524288
auth-user-pass

` + inline("cert", ovpnTest.cert) + inline("key", ovpnTest.key) +
		inline("tls-auth", "#\n# 2048 bit OpenVPN static key\n#\n"+ovpnTest.static) + inline("ca", ovpnTest.oldCA+ovpnTest.ca)

	cyberGhostOVPN = `client
remote 87-1-xx.cg-dialup.example 443
dev tun
proto tcp
auth-user-pass

resolv-retry infinite
redirect-gateway def1
persist-key
persist-tun
nobind
cipher AES-256-CBC
ncp-disable
auth SHA256
ping 5
ping-exit 60
ping-timer-rem
script-security 2
remote-cert-tls server
route-delay 5
verb 4

` + inline("ca", ovpnTest.ca) + inline("cert", ovpnTest.cert) + inline("key", ovpnTest.key)

	ipVanishOVPN = `client
dev tun
proto udp
remote lon-a01.ipvanish.example 1194
resolv-retry infinite
nobind
persist-key
persist-tun
persist-remote-ip
verify-x509-name lon-a01.ipvanish.example name
auth-user-pass
comp-lzo
verb 3
auth SHA256
cipher AES-256-CBC
data-ciphers AES-256-GCM:AES-256-CBC
data-ciphers-fallback AES-256-CBC
keysize 256
tls-cipher TLS-DHE-RSA-WITH-AES-256-CBC-SHA:TLS-DHE-DSS-WITH-AES-256-CBC-SHA
setenv CLIENT_CERT 0
` + inline("ca", ovpnTest.ca)
)

// with adds lines to a file that is accepted without them.
func with(lines string) string { return plainOVPN + lines }

func mustParseOpenVPN(t *testing.T, text string) openVPNConf {
	t.Helper()
	c, err := parseOpenVPN(text)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	return c
}

func TestAGenericOpenVPNFileIsRead(t *testing.T) {
	want := openVPNConf{remotes: []openVPNRemote{{"203.0.113.7", 1194, "udp"}}, needsLogin: true, ca: ovpnTest.ca,
		remoteCertTLS: true, ciphers: []string{"AES-256-GCM"}, fallback: "AES-256-GCM"}
	if got := mustParseOpenVPN(t, plainOVPN); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestAnExpressVPNStyleFileIsRead(t *testing.T) {
	want := openVPNConf{
		remotes: []openVPNRemote{{"city-1-ca-version-2.expressnetw.example", 1195, "udp"}}, random: true, needsLogin: true,
		ca: ovpnTest.oldCA + ovpnTest.ca, cert: ovpnTest.cert, key: ovpnTest.key, tlsAuth: strings.ToLower(ovpnTest.static), keyDirection: "1",
		auth: "SHA512", ciphers: []string{"AES-256-CBC"}, fallback: "AES-256-CBC",
		verifyName: "Server", verifyType: "name-prefix", remoteCertTLS: true,
		fragment: "1300", mssfix: "1200", tunMTU: "1500", compression: "comp-lzo no",
	}
	want.tlsAuth = strings.NewReplacer("begin", "BEGIN", "end openvpn", "END OpenVPN", "openvpn static", "OpenVPN Static", " static", " Static", "v1", "V1").Replace(want.tlsAuth)
	if got := mustParseOpenVPN(t, expressOVPN); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestACyberGhostStyleFileIsRead(t *testing.T) {
	want := openVPNConf{
		remotes: []openVPNRemote{{"87-1-xx.cg-dialup.example", 443, "tcp"}}, needsLogin: true,
		ca: ovpnTest.ca, cert: ovpnTest.cert, key: ovpnTest.key,
		auth: "SHA256", ciphers: []string{"AES-256-CBC"}, fallback: "AES-256-CBC", remoteCertTLS: true,
	}
	if got := mustParseOpenVPN(t, cyberGhostOVPN); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestAnIPVanishStyleFileIsRead(t *testing.T) {
	want := openVPNConf{
		remotes: []openVPNRemote{{"lon-a01.ipvanish.example", 1194, "udp"}}, needsLogin: true, ca: ovpnTest.ca,
		auth: "SHA256", ciphers: []string{"AES-256-CBC", "AES-256-GCM"}, fallback: "AES-256-CBC",
		verifyName: "lon-a01.ipvanish.example", verifyType: "name", compression: "comp-lzo no",
	}
	if got := mustParseOpenVPN(t, ipVanishOVPN); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestAFileWithItsCertificatesBesideItNamesTheMissingOne(t *testing.T) {
	text := strings.Replace(cyberGhostOVPN, inline("ca", ovpnTest.ca), `ca "C:\\VPN\\ca.crt"`+"\n", 1)
	_, err := parseOpenVPN(text)
	var file *fileError
	if !errors.As(err, &file) || file.text != `This file needs "ca.crt". Add it with the .ovpn file.` || strings.Contains(err.Error(), "ca.crt") {
		t.Errorf("err = %v, %+v", err, file)
	}
	// As for the client, the last one of the two counts.
	if _, err := parseOpenVPN("ca ca.crt\n" + plainOVPN); err != nil {
		t.Errorf("block after the name: %v", err)
	}
	if _, err := parseOpenVPN(with("ca ca.crt\n")); err == nil {
		t.Error("name after the block: accepted")
	}
	for _, option := range []string{"cert", "key", "tls-crypt", "tls-crypt-v2", "tls-auth"} {
		if _, err := parseOpenVPN(with(option + " /etc/passwd\n")); err == nil || !strings.Contains(err.Error(), "needs another file ("+option+")") {
			t.Errorf("%s: %v", option, err)
		}
	}
}

func TestTheOptionsOfAFileHaveTheirValueChecked(t *testing.T) {
	field := func(get func(openVPNConf) string) func(openVPNConf) string { return get }
	fragment := field(func(c openVPNConf) string { return c.fragment })
	mssfix := field(func(c openVPNConf) string { return c.mssfix })
	mtu := field(func(c openVPNConf) string { return c.tunMTU })
	reneg := field(func(c openVPNConf) string { return c.renegSec })
	compression := field(func(c openVPNConf) string { return c.compression })
	auth := field(func(c openVPNConf) string { return c.auth })
	ciphers := field(func(c openVPNConf) string { return strings.Join(c.ciphers, ":") + "/" + c.fallback })
	name := field(func(c openVPNConf) string { return c.verifyName + "/" + c.verifyType })
	version := field(func(c openVPNConf) string { return c.tlsVersion })
	profile := field(func(c openVPNConf) string { return c.tlsProfile })
	direction := field(func(c openVPNConf) string { return c.keyDirection })
	const refused = "refused"
	for _, c := range []struct {
		lines string
		get   func(openVPNConf) string
		want  string
	}{
		{"fragment 1300", fragment, "1300"}, {"fragment 1300 mtu", fragment, "1300 mtu"}, {"fragment 575", fragment, refused},
		{"fragment 1501", fragment, refused}, {"fragment 1300 fixed", fragment, refused}, {"fragment", fragment, refused},
		{"mssfix", mssfix, ""}, {"mssfix 0", mssfix, "0"}, {"mssfix 1200 fixed", mssfix, "1200 fixed"}, {"mssfix 1200 mtu", mssfix, "1200 mtu"},
		{"mssfix 9000", mssfix, ""}, {"mssfix 1200\nmssfix", mssfix, ""}, {"mssfix 1200x", mssfix, refused}, {"mssfix -1", mssfix, refused},
		{"tun-mtu 1500", mtu, "1500"}, {"tun-mtu 1400 1500", mtu, "1400"}, {"tun-mtu 9000", mtu, ""}, {"tun-mtu x", mtu, refused},
		{"reneg-sec 0", reneg, "0"}, {"reneg-sec 3600", reneg, "3600"}, {"reneg-sec 5", reneg, ""}, {"reneg-sec 1e3", reneg, refused},
		{"comp-lzo", compression, "comp-lzo no"}, {"comp-lzo yes", compression, "comp-lzo no"}, {"comp-lzo adaptive", compression, "comp-lzo no"},
		{"comp-lzo maybe", compression, refused}, {"compress", compression, "compress stub"}, {"compress stub-v2", compression, "compress stub-v2"},
		{"compress migrate", compression, ""}, {"compress lz4", compression, refused}, {"compress lz4-v2", compression, refused},
		{"compress lzo", compression, refused}, {"comp-lzo no\ncompress stub", compression, "compress stub"},
		{"auth sha256", auth, "SHA256"}, {"auth none", auth, refused}, {"auth MD5", auth, refused}, {"auth \u017fha1", auth, "SHA1"},
		{"cipher aes-128-cbc", ciphers, "AES-256-GCM:AES-128-CBC/AES-128-CBC"}, {"cipher none", ciphers, refused},
		{"cipher BF-CBC", ciphers, "AES-256-GCM/"}, {"data-ciphers ?CHACHA20-POLY1305:BF-CBC:none", ciphers, "AES-256-GCM:CHACHA20-POLY1305/AES-256-GCM"},
		{"verify-x509-name \"C=CH, O=A, CN=b@c.d/x*y:z\"", name, "C=CH, O=A, CN=b@c.d/x*y:z/subject"},
		{"verify-x509-name \"a b\" name", name, "a b/name"}, {"verify-x509-name a other", name, refused},
		{`verify-x509-name "a\"b" name`, name, refused}, {`verify-x509-name a\\b name`, name, refused}, {"verify-x509-name \"\" name", name, refused},
		{"verify-x509-name " + strings.Repeat("a", maxVerifyName+1), name, refused},
		{"tls-version-min 1.0", version, ""}, {"tls-version-min 1.1 or-highest", version, ""}, {"tls-version-min 1.2", version, "1.2"},
		{"tls-version-min 1.3", version, "1.3"}, {"tls-version-min 1.3 or-highest", version, "1.3"}, {"tls-version-min 1.4 or-highest", version, "1.3"},
		{"tls-version-min 1.4", version, refused}, {"tls-version-min 1.3 up", version, refused}, {"tls-version-min", version, refused},
		{"tls-version-min 1.3\ntls-version-min 1.2", version, "1.2"},
		{"tls-cert-profile insecure", profile, ""}, {"tls-cert-profile legacy", profile, ""}, {"tls-cert-profile preferred", profile, "preferred"},
		{"tls-cert-profile suiteb", profile, "suiteb"}, {"tls-cert-profile other", profile, refused}, {"tls-cert-profile", profile, refused},
		{"key-direction 0", direction, "0"}, {"key-direction 2", direction, refused}, {"remote-cert-tls client", direction, refused},
		{"ns-cert-type client", direction, refused}, {"client 1", direction, refused}, {"remote", direction, refused},
	} {
		conf, err := parseOpenVPN(with(c.lines + "\n"))
		got := refused
		if err == nil {
			got = c.get(conf)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q (%v)", c.lines, got, c.want, err)
		}
	}
	// No other cipher in the file: refused.
	for _, line := range []string{"cipher BF-CBC", "data-ciphers BF-CBC:DES-CBC", "data-ciphers none"} {
		if _, err := parseOpenVPN(strings.Replace(plainOVPN, "cipher AES-256-GCM", line, 1)); !errors.Is(err, errOpenVPNCipher) {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestTheServersOfAFileAreReadWithTheirPortAndProtocol(t *testing.T) {
	base := strings.NewReplacer("proto udp\n", "", "remote 203.0.113.7 1194\n", "").Replace(plainOVPN)
	for _, c := range []struct {
		lines string
		want  string // host/port/proto, or the error
	}{
		{"remote vpn.example", "vpn.example/1194/udp"},
		{"remote vpn.example\nproto tcp\nport 443", "vpn.example/443/tcp"}, // written after, as the client
		{"remote a.example 1 udp\nremote b.example 2 tcp4-client\nremote ::ffff:198.51.100.4 3 udp4", "a.example/1/udp b.example/2/tcp 198.51.100.4/3/udp"},
		{"remote a.example 1 udp\nremote b.example 2 tcp\nproto-force tcp", "b.example/2/tcp"},
		{"remote a.example 1 udp6\nremote 2001:db8::1 1\nremote b.example 2", "b.example/2/udp"},
		{"remote a.example 1 udp\nproto-force tcp", "no remote"},
		{"remote 2001:db8::1 1194", "remotes in IPv6"}, {"remote a.example\nproto udp6", "remotes in IPv6"},
		{"", "no remote"}, {"remote a.example 0", "unusable remote"}, {"remote a.example 65536", "unusable remote"}, {"remote a.example https", "unusable remote"},
		{"remote a.example 1 sctp", "unusable value (proto)"}, {"remote a.example 1 tcp-server", "unusable value (proto)"},
		{"remote 127.0.0.1", "unusable remote"}, {"remote 0.0.0.0", "unusable remote"}, {"remote 224.0.0.1", "unusable remote"},
		{"remote 255.255.255.255", "unusable remote"}, {"remote 127.1", "unusable remote"}, {"remote 2130706433", "unusable remote"},
		{"remote 0x7f000001", "unusable remote"}, {"remote localhost", "unusable remote"}, {"remote x.LOCALHOST.", "unusable remote"},
		{"remote \"a b\"", "unusable remote"}, {"remote a..b", "unusable remote"}, {"remote -a.b", "unusable remote"}, {"remote \"\"", "unusable remote"},
		{"remote \"a\\\"b\"", "unusable remote"}, {"remote \u00e9.example", "unusable remote"}, {"remote " + strings.Repeat("a.", 126) + "ab", "unusable remote"},
		{strings.Repeat("remote a.example\n", 65), "too many remotes"},
	} {
		conf, err := parseOpenVPN(base + c.lines + "\n")
		var got []string
		for _, r := range conf.remotes {
			got = append(got, fmt.Sprintf("%s/%d/%s", r.host, r.port, r.proto))
		}
		if err != nil {
			got = []string{strings.TrimSuffix(err.Error(), ": "+ErrInvalidOpenVPN.Error())}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%.60q: %s, want %s", c.lines, s, c.want)
		}
	}
}

func TestADroppedOptionChangesNothing(t *testing.T) {
	want := mustParseOpenVPN(t, plainOVPN)
	for _, name := range openVPNDropped {
		if got, err := parseOpenVPN(with(name + " some \"thing else\" 1\n")); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, line := range []string{"up /etc/openvpn/update-resolv-conf", "down /etc/openvpn/update-systemd-resolved", `up C:\\x\\client.up`,
		"setenv opt block-outside-dns", "setenv opt", "# up /x", "; up /x", "   # up", "verb 3 # up /x"} {
		if got, err := parseOpenVPN(with(line + "\n")); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestARefusedOptionIsFoundHoweverItIsWritten(t *testing.T) {
	names := make([]string, 0, len(openVPNRefused))
	for name := range openVPNRefused {
		names = append(names, name)
	}
	if len(names) < 100 {
		t.Fatalf("%d refused options", len(names))
	}
	for _, name := range names {
		for form, text := range map[string]string{
			"plain": with(name + " /bin/sh\n"), "alone": with(name + "\n"), "dashes": with("--" + name + " /bin/sh\n"), "quoted": with(`"` + name + "\" /bin/sh\n"),
			"single quotes": with("'" + name + "' /bin/sh\n"), "tabs": with("\t " + name + "\t/bin/sh\n"), "setenv opt": with("setenv opt " + name + " /bin/sh\n"),
			"escaped": with(name + "\\ /bin/sh\n"), "after a BOM": "\ufeff" + name + " /bin/sh\n" + plainOVPN, "CRLF": with(name + " /bin/sh\r\n"),
			"last line": with(name + " /bin/sh"), "block": with(inline(name, "x\n")), "after a block": plainOVPN + "<ca>\n" + ovpnTest.ca + "</ca>" + "\n" + name + " x\n",
			"upper case": with(strings.ToUpper(name) + " /bin/sh\n"), "script after a known one": with(name + " \"/bin/sh update-resolv-conf\"\n"),
		} {
			_, err := parseOpenVPN(text)
			var file *fileError
			if !errors.As(err, &file) || !errors.Is(err, ErrInvalidOpenVPN) || errors.Is(err, ErrInvalidWireGuard) {
				t.Errorf("%s, %s: err = %v", name, form, err)
				continue
			}
			if form != "upper case" && form != "escaped" && !strings.Contains(file.text, `"`+name+`"`) {
				t.Errorf("%s, %s: sentence %q", name, form, file.text)
			}
		}
	}
}

func TestAKnownScriptWithACommandIsRefused(t *testing.T) {
	for _, line := range []string{`up "/etc/openvpn/client.up /bin/sh"`, `up "/bin/sh client.up"`, `down ""`, `route-up client.up`, "up update-resolv-conf.sh"} {
		if _, err := parseOpenVPN(with(line + "\n")); err == nil || !strings.Contains(err.Error(), refusedScript.reason) {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestEachOptionIsInOneListOnly(t *testing.T) {
	seen := map[string]int{}
	for name := range openVPNUsed {
		seen[name]++
	}
	for name := range openVPNRefused {
		seen[name]++
	}
	for _, name := range openVPNDropped {
		seen[name]++
	}
	for name, n := range seen {
		if n > 1 {
			t.Errorf("%s is in %d lists", name, n)
		}
	}
	for name := range openVPNBlocks {
		if _, ok := openVPNUsed[name]; !ok {
			t.Errorf("block %s is not a used option", name)
		}
	}
}

func TestWhatIsNotAnOpenVPNFileIsSaidSo(t *testing.T) {
	for name, text := range map[string]string{
		"empty": "", "blank": "\n \n", "comments": "# hello\n", "WireGuard": sampleConf, "text": "hello world\n", "page": "<!DOCTYPE html>\n<html>\n",
		"quote": "it's\n", "binary": "\x00\x01", "UTF-16": "\xff\xfec\x00l\x00", "zip": "PK\x03\x04", "tag alone": "<\n", "empty tag": "<>\n",
	} {
		if _, err := parseOpenVPN(text); !errors.Is(err, errNotOpenVPN) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, c := range map[string]struct {
		text string
		want error
	}{
		"unknown option": {genericFile, errOpenVPNUnknown}, "too large": {with("#" + strings.Repeat("x", maxOpenVPNFile)), errOpenVPNTooLarge},
		"long line": {with("#" + strings.Repeat("x", maxOpenVPNLine)), errOpenVPNLine}, "long word": {with("setenv A " + strings.Repeat("x", 256)), errOpenVPNLine},
		"many words": {with("setenv" + strings.Repeat(" x", 16)), errOpenVPNLine}, "open quote": {with("setenv A \"x"), errOpenVPNLine},
		"open block": {with("<ca>\n" + ovpnTest.ca), errOpenVPNLine}, "backslash": {with(`setenv A c:\temp`), errOpenVPNLine},
		"tap": {with("dev tap0"), errOpenVPNTap}, "tap type": {with("dev-type tap"), errOpenVPNTap}, "null device": {with("dev null"), errOpenVPNTap},
		"no way to sign in": {strings.Replace(plainOVPN, "auth-user-pass\n", "", 1), errOpenVPNNoLogin},
		"certificate alone": {with(inline("cert", ovpnTest.cert)), errOpenVPNNoLogin},
		"two tls keys":      {with(inline("tls-auth", ovpnTest.static) + inline("tls-crypt", ovpnTest.static)), errOpenVPNTwoTLSKeys},
	} {
		if _, err := parseOpenVPN(c.text); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestTheBlocksOfAFileAreDecodedAndWrittenAgain(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecDER, err := x509.MarshalECPrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	rsaCert := ovpnCertificate("rsa", ovpnExpiry, rsaKey.Public(), rsaKey)
	ecCert := ovpnCertificate("ec", ovpnExpiry, ecKey.Public(), ecKey)
	rsaPEM, ecPEM := pemText("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(rsaKey)), pemText("EC PRIVATE KEY", ecDER)
	encrypted := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Headers: map[string]string{"Proc-Type": "4,ENCRYPTED", "DEK-Info": "AES-256-CBC,00"}, Bytes: []byte("x")}))
	pair := func(cert, key string) string { return inline("cert", cert) + inline("key", key) }
	const evil = "up /bin/sh\nmanagement 0.0.0.0 1\n"
	for name, c := range map[string]struct {
		blocks string
		want   error
	}{
		"rsa": {pair(rsaCert, rsaPEM), nil}, "ec": {pair(ecCert, ecPEM), nil}, "pkcs8": {pair(rsaCert, pkcs8(rsaKey)), nil},
		"ec with its parameters": {pair(ecCert, pemText("EC PARAMETERS", []byte{6, 1, 1})+ecPEM), nil},
		"text around":            {pair("Certificate:\n"+evil+ovpnTest.cert+evil, evil+ovpnTest.key+evil), nil},
		"chain":                  {pair(ovpnTest.cert+ovpnTest.ca, ovpnTest.key), nil}, "wrong order": {pair(ovpnTest.ca+ovpnTest.cert, ovpnTest.key), errOpenVPNBadKey},
		"another key": {pair(ovpnTest.cert, ovpnTest.otherKey), errOpenVPNBadKey}, "encrypted": {pair(rsaCert, encrypted), errOpenVPNEncrypted},
		"encrypted pkcs8":    {pair(rsaCert, pemText("ENCRYPTED PRIVATE KEY", []byte("x"))), errOpenVPNEncrypted},
		"certificate as key": {pair(ovpnTest.cert, ovpnTest.cert), errOpenVPNBadKey}, "key as certificate": {pair(ovpnTest.key, ovpnTest.key), errOpenVPNBadCert},
		"empty": {pair("", ovpnTest.key), errOpenVPNBadCert}, "broken": {pair(pemText("CERTIFICATE", []byte("x")), ovpnTest.key), errOpenVPNBadCert},
		"long chain": {pair(strings.Repeat(ovpnTest.cert, 6), ovpnTest.key), errOpenVPNBadCert}, "many authorities": {inline("ca", strings.Repeat(ovpnTest.ca, 11)), errOpenVPNBadCert},
		"expired authority": {inline("ca", ovpnTest.oldCA), errOpenVPNExpired}, "one of two expired": {inline("ca", ovpnTest.oldCA+ovpnTest.ca), nil},
		"tls-crypt": {inline("tls-crypt", evil+ovpnTest.static+evil), nil}, "short static key": {inline("tls-crypt", strings.Replace(ovpnTest.static, "01", "", 1)), errOpenVPNBadKey},
		"static key with a line": {inline("tls-auth", strings.Replace(ovpnTest.static, "\n", "\n"+evil, 1)), errOpenVPNBadKey},
		"static key not ended":   {inline("tls-auth", strings.Replace(ovpnTest.static, staticKeyEnd, "", 1)), errOpenVPNBadKey},
		"tls-crypt-v2":           {inline("tls-crypt-v2", evil+ovpnTest.cryptV2+evil), nil}, "short tls-crypt-v2": {inline("tls-crypt-v2", pemText(tlsCryptV2Type, make([]byte, 512))), errOpenVPNBadKey},
		"tls-crypt-v2 of a server": {inline("tls-crypt-v2", pemText("OpenVPN tls-crypt-v2 server key", make([]byte, 600))), errOpenVPNBadKey},
		"login":                    {inline("auth-user-pass", "bob\nsecret\n"), nil},
	} {
		conf, err := parseOpenVPN(with(c.blocks))
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		all := fmt.Sprint(conf)
		if strings.Contains(all, "/bin/sh") || strings.Contains(all, "Certificate:") || strings.Contains(all, "secret") {
			t.Errorf("%s: text of the file kept", name)
		}
	}
}

func TestTheWordsOfALineAreCutAsTheClientDoes(t *testing.T) {
	for line, want := range map[string][]string{
		"": nil, "  \t ": nil, "a b\tc": {"a", "b", "c"}, `a "b c" 'd e'`: {"a", "b c", "d e"}, `a ""`: {"a", ""}, "a#b #c": {"a#b"}, "a ;b": {"a"},
		`a b\ c`: {"a", "b c"}, `a "b\"c\\"`: {"a", `b"c\`}, `a 'b\"c'`: {"a", `b\"c`}, `a"b" c`: {`a"b"`, "c"}, `"a"b`: {"a", "b"}, "a\r": {"a"}, `a "#b"`: {"a", "#b"},
	} {
		if got, err := splitOption(line); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %q, %v, want %q", line, got, err, want)
		}
	}
	for _, line := range []string{`"a`, `'a`, `a\`, `a\n`, `a "\'"`, `\'a`} {
		if got, err := splitOption(line); err == nil {
			t.Errorf("%q: %q accepted", line, got)
		}
	}
}

func TestAnErrorOfAnOpenVPNFileNeverQuotesAValue(t *testing.T) {
	const secret = "s3cr3tvalue"
	for name := range openVPNUsed {
		for _, line := range []string{name + " " + secret, name + " 1 " + secret, name + " " + secret + " " + secret, name + " \"" + secret} {
			if _, err := parseOpenVPN(with(line + "\n")); err != nil && strings.Contains(err.Error(), secret) {
				t.Errorf("%s: %v", line, err)
			}
		}
	}
	for _, text := range []string{secret + " a\n", with(secret + "\n"), with("<" + secret + ">\n</" + secret + ">\n"), with(inline("ca", secret+"\n")), with(inline("key", secret+"\n"))} {
		var file *fileError
		if _, err := parseOpenVPN(text); !errors.As(err, &file) || strings.Contains(err.Error()+file.text, secret) {
			t.Errorf("%v", err)
		}
	}
}

// besideIt is the CyberGhost style of file as it is downloaded: the certificates
// and the key are files of their own.
func besideIt(t *testing.T) (text string, files []companion) {
	t.Helper()
	text = cyberGhostOVPN
	for option, c := range map[string]companion{"ca": {"ca.crt", ovpnTest.ca}, "cert": {"client.crt", ovpnTest.cert}, "key": {"client.key", ovpnTest.key}} {
		text = strings.Replace(text, inline(option, c.Text), option+" "+c.Name+"\n", 1)
		files = append(files, c)
	}
	if strings.Contains(text, "BEGIN") {
		t.Fatal("a block is left")
	}
	return text, files
}

func TestTheFilesChosenWithAnOpenVPNFileBecomeItsBlocks(t *testing.T) {
	text, files := besideIt(t)
	files = append(files, companion{"readme.txt", "\x00 not named"})
	whole, err := withCompanions(text, files)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := mustParseOpenVPN(t, whole), mustParseOpenVPN(t, cyberGhostOVPN); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if strings.Contains(whole, "not named") {
		t.Error("a file that nothing names is kept")
	}
	if again, err := withCompanions(whole, nil); err != nil || again != whole {
		t.Errorf("alone: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(ovpnTest.key), "\n") {
		if !strings.HasPrefix(line, "-----") && !slices.Contains((Credentials{Conf: whole}).secrets(), line) {
			t.Errorf("not a secret: a line of the key")
		}
	}

	// The folder and the case that the file gives do not count, the text around a
	// certificate neither.
	for _, name := range []string{"/etc/openvpn/ca.crt", "../../CA.crt", `"C:\\VPN\\ca.crt"`} {
		whole, err := withCompanions(with("ca "+name+"\n"), []companion{{"ca.crt", "\ufeffCertificate:\r\n    Data: x\r\n" + strings.ReplaceAll(ovpnTest.ca, "\n", "\r\n")}})
		if err != nil {
			t.Fatal(err)
		}
		if got := mustParseOpenVPN(t, whole); got.ca != ovpnTest.ca {
			t.Errorf("%s: another ca", name)
		}
	}

	for option, lines := range map[string]string{"tls-auth": "tls-auth ta.key 1\n", "tls-crypt": "tls-crypt ta.key\n"} {
		whole, err := withCompanions(with(lines), []companion{{"ta.key", ovpnTest.static}})
		if err != nil {
			t.Fatal(err)
		}
		got := mustParseOpenVPN(t, whole)
		if option == "tls-auth" && (got.tlsAuth == "" || got.keyDirection != "1") || option == "tls-crypt" && got.tlsCrypt == "" {
			t.Errorf("%s: %+v", option, got)
		}
	}
	whole, err = withCompanions(with("tls-crypt-v2 v2.key\n"), []companion{{"v2.key", ovpnTest.cryptV2}})
	if err != nil || mustParseOpenVPN(t, whole).tlsCryptV2 == "" {
		t.Errorf("tls-crypt-v2: %v", err)
	}
}

func TestAFileThatIsNotGivenIsNamedAndNeverReadFromTheDisk(t *testing.T) {
	text, files := besideIt(t)
	for i, missing := range files {
		others := slices.Delete(slices.Clone(files), i, i+1)
		whole, err := withCompanions(text, others)
		if err != nil {
			t.Fatal(err)
		}
		var file *fileError
		if _, err := parseOpenVPN(whole); !errors.As(err, &file) || !strings.Contains(file.text, `"`+missing.Name+`"`) {
			t.Errorf("without %s: %v", missing.Name, err)
		}
	}
	real := filepath.ToSlash(filepath.Join(t.TempDir(), "ca.crt"))
	if err := os.WriteFile(real, []byte(ovpnTest.ca), 0o644); err != nil {
		t.Fatal(err)
	}
	whole, err := withCompanions(with("ca \""+real+"\"\n"), []companion{{"other.crt", ovpnTest.ca}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseOpenVPN(whole); err == nil {
		t.Error("read from the disk")
	}
}

func TestTheFilesBesideAnOpenVPNFileAreChecked(t *testing.T) {
	text, files := besideIt(t)
	for _, name := range []string{"", ".", "..", "../ca.crt", "/etc/ca.crt", `..\ca.crt`, `C:\ca.crt`, "ca.crt\x00", "ca\n.crt"} {
		if _, err := withCompanions(text, []companion{{name, ovpnTest.ca}}); !errors.Is(err, errBadRequest) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := withCompanions(text, []companion{files[0], files[0]}); !errors.Is(err, errBadRequest) {
		t.Errorf("twice the same: %v", err)
	}
	five := []companion{{"1", ""}, {"2", ""}, {"3", ""}, {"4", ""}, {"5", ""}}
	if _, err := withCompanions(text, five); !errors.Is(err, errBadRequest) {
		t.Errorf("five: %v", err)
	}
	if _, err := withCompanions(text, five[:maxCompanions]); err != nil {
		t.Errorf("four: %v", err)
	}
	if _, err := withCompanions(text, []companion{{"ca.crt", strings.Repeat("a", maxOpenVPNFile+1)}}); !errors.Is(err, errOpenVPNTooLarge) {
		t.Errorf("too large: %v", err)
	}
	// A companion can't close its block to add options.
	for option, want := range map[string]error{"ca": errOpenVPNBadCert, "tls-crypt": errOpenVPNBadKey} {
		if _, err := withCompanions(with(option+" x\n"), []companion{{"x", ovpnTest.ca + "\n </" + option + ">\nup /bin/x\n"}}); !errors.Is(err, want) {
			t.Errorf("%s: %v", option, err)
		}
	}
}
