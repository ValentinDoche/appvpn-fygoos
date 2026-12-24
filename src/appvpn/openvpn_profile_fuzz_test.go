package appvpn

import (
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// openVPNSeeds are realistic files, and hostile ones.
func openVPNSeeds() []string {
	seeds := []string{plainOVPN, expressOVPN, cyberGhostOVPN, ipVanishOVPN, genericFile, sampleConf, "", "\n", "client", "<ca>", "</ca>", "<>", "<\n", "--", "---",
		"\ufeff\ufeff" + plainOVPN, strings.ReplaceAll(plainOVPN, "\n", "\r"), strings.ReplaceAll(plainOVPN, " ", "\t \t"),
		with(inline("tls-crypt", ovpnTest.static)), with(inline("tls-crypt-v2", ovpnTest.cryptV2)), with(inline("ca", inline("ca", ovpnTest.ca))),
		with("<ca>\n</ca>up /bin/sh\n"), with("<ca>\n" + ovpnTest.ca + "</ca> up /bin/sh\n"), with("  <ca>\n" + ovpnTest.ca + "\t </ca>\nup /bin/sh\n"),
		with("setenv opt setenv opt up /bin/sh\n"), with("setenv opt --up /bin/sh\n"), with("----up /bin/sh\n"), with("\"--up\" /bin/sh\n"),
		with("verify-x509-name \"a\\\nup /bin/sh\"\n"), with("remote \"1.2.3.4\nup\"\n"), with("remote ::ffff:1.2.3.4%eth0 1\n"), with("remote [::1] 1\n"),
		with("remote 010.0.0.1\n"), with("remote \uff11.2.3.4\n"), with("remote 1.2.3.4 +1\n"), with("fragment 0x514\n"), with("mssfix 99999999999999999999\n"),
		with("data-ciphers " + strings.Repeat("AES-256-GCM:", 20) + "\n"), strings.Repeat("remote a.example\n", 70) + plainOVPN,
		with(strings.Repeat("<ca>\n", 1000)), with(strings.Repeat("-----BEGIN CERTIFICATE-----\n", 1500)), with(inline("ca", strings.Repeat("-----BEGIN CERTIFICATE-----\n", 1500))),
		strings.Repeat("a", maxOpenVPNFile), strings.Repeat("\n", maxOpenVPNFile), strings.Repeat("\\", 4000), strings.Repeat("\"\" ", 1000)}
	for _, name := range []string{"up", "plugin", "management", "dns-updown", "connection", "config", "iproute"} {
		seeds = append(seeds, with(name+" /x"), with(inline(name, "/x\n")))
	}
	return seeds
}

// checkOpenVPNFile checks what must be true of any file, and returns whether it
// is accepted.
func checkOpenVPNFile(t *testing.T, text string) bool {
	t.Helper()
	start := time.Now()
	c, err := parseOpenVPN(text)
	if d := time.Since(start); d > maxParseTime {
		t.Errorf("%d bytes read in %s", len(text), d)
	}
	if err != nil {
		var file *fileError
		if !errors.As(err, &file) || !errors.Is(err, ErrInvalidOpenVPN) {
			t.Fatalf("error without its sentence: %v", err)
		}
		if !slices.Contains([]string{codeInvalidFile, codeFileNoEndpoint, codeFileTooLarge}, file.code) || file.text == "" || len(file.text) > 400 {
			t.Errorf("code %q, sentence %q", file.code, file.text)
		}
		if strings.ContainsFunc(err.Error(), func(r rune) bool { return r < ' ' || r > '~' }) || len(err.Error()) > 100 {
			t.Errorf("error with something of the file: %q", err)
		}
		if !reflect.DeepEqual(c, openVPNConf{}) {
			t.Error("a refused file gives a part of itself")
		}
		return false
	}
	if len(c.remotes) == 0 || len(c.remotes) > maxOpenVPNRemotes {
		t.Fatalf("%d remotes", len(c.remotes))
	}
	for _, r := range c.remotes {
		if r.port == 0 || r.proto != protoUDP && r.proto != protoTCP {
			t.Errorf("remote %+v", r)
		}
		if a, err := netip.ParseAddr(r.host); err == nil && !isHost(a) {
			t.Errorf("remote %+v", r)
		} else if r.host == "" || strings.ContainsFunc(r.host, func(c rune) bool { return c <= ' ' || c >= 0x7f || strings.ContainsRune(`"'\/<>:`, c) }) {
			t.Errorf("remote %+v", r)
		}
	}
	for _, proto := range []string{protoUDP, protoTCP} {
		names := checkOwnLines(t, c.render(testRemote, proto))
		for _, must := range []string{"route-noexec", "ifconfig-noexec", "script-security", "remap-usr1", "management-client", "<ca>"} {
			if !slices.Contains(names, must) {
				t.Errorf("no %s", must)
			}
		}
		if !slices.Contains(names, "remote-cert-tls") && !slices.Contains(names, "verify-x509-name") {
			t.Error("the certificate of the server is not checked")
		}
		if slices.Contains(names, "auth-user-pass") != c.needsLogin {
			t.Error("the login is lost")
		}
	}
	return true
}

func FuzzParseOpenVPN(f *testing.F) {
	for _, text := range openVPNSeeds() {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		accepted := checkOpenVPNFile(t, text)
		if strings.HasPrefix(text, "\ufeff") || len(text) > 30<<10 {
			return // one byte more a line may pass a limit
		}
		windows := "\ufeff" + strings.ReplaceAll(text, "\n", "\r\n")
		a, _ := parseOpenVPN(text)
		b, err := parseOpenVPN(windows)
		if accepted != (err == nil) || !reflect.DeepEqual(a, b) {
			t.Errorf("read differently with a BOM and CRLF: %v", err)
		}
	})
}

func TestTheSeedsOfTheOpenVPNFuzzReachBothAcceptedAndRefusedFiles(t *testing.T) {
	accepted := 0
	seeds := openVPNSeeds()
	for _, text := range seeds {
		if checkOpenVPNFile(t, text) {
			accepted++
		}
	}
	if accepted < 10 || len(seeds)-accepted < 10 {
		t.Errorf("%d of %d seeds accepted", accepted, len(seeds))
	}
}
