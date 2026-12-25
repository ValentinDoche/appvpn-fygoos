//go:build linux

package appvpn

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// loginOVPN needs a login, certificateOVPN needs none.
var (
	loginOVPN       = plainOVPN
	certificateOVPN = strings.Replace(plainOVPN, "auth-user-pass\n", "", 1) + inline("cert", ovpnTest.cert) + inline("key", ovpnTest.key)
)

func TestAnOpenVPNFileAsksForALoginOnlyWhenItNeedsOne(t *testing.T) {
	for _, c := range []struct {
		conf, username, password string
		want                     error
	}{
		{loginOVPN, "bob", "secret", nil},
		{loginOVPN, "", "", errLoginNeeded},
		{loginOVPN, "bob", "", errLoginNeeded},
		{loginOVPN, "", "secret", errLoginNeeded},
		{certificateOVPN, "", "", nil},
		{certificateOVPN, "bob", "secret", nil},
		{certificateOVPN, "bob", "", nil}, // it needs none: half of one is no mistake
		{certificateOVPN, "", "secret", nil},
		{certificateOVPN, "bob", strings.Repeat("a", maxOpenVPNLogin+1), errLoginUnusable},
		{"", "bob", "secret", errNotOpenVPN},
		{loginOVPN + "up /bin/sh\n", "", "", ErrInvalidOpenVPN},
	} {
		if err := (openVPNFile{}).Verify(context.Background(), Credentials{Conf: c.conf, Username: c.username, Password: c.password}); !errors.Is(err, c.want) {
			t.Errorf("login %q/%d: %v, want %v", c.username, len(c.password), err, c.want)
		}
	}
}

func ids(list []TunnelConfig) string {
	var res []string
	for _, tc := range list {
		res = append(res, tc.id())
	}
	return strings.Join(res, " ")
}

func TestTheServersOfAnOpenVPNFileAreTriedInItsOrder(t *testing.T) {
	bob := Credentials{Username: "bob", Password: "secret", Conf: strings.Replace(loginOVPN, "remote 203.0.113.7 1194\n",
		"remote 203.0.113.1 1194\nremote 203.0.113.1 443 tcp\nremote 203.0.113.2\nremote 203.0.113.3\n", 1)}
	tunnels := func(c Credentials, failed ...string) []TunnelConfig {
		t.Helper()
		list, err := openVPNFile{resolver: net.DefaultResolver}.Tunnels(context.Background(), c, Location{}, failed)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	list := tunnels(bob)
	const one, two, three, four = "203.0.113.1:1194/udp", "203.0.113.1:443/tcp", "203.0.113.2:1194/udp", "203.0.113.3:1194/udp"
	if got := ids(list); got != one+" "+two+" "+three {
		t.Errorf("got %s", got)
	}
	tc := list[1]
	if tc.OpenVPN.username != "bob" || tc.OpenVPN.password != "secret" || tc.Endpoint != netip.MustParseAddrPort("203.0.113.1:443") ||
		tc.Server != "203.0.113.1" || !strings.Contains(tc.OpenVPN.config, "remote 203.0.113.1 443\n") || !strings.Contains(tc.OpenVPN.config, "proto tcp4-client\n") {
		t.Errorf("got %+v", tc)
	}
	if got := ids(tunnels(bob, one, two)); got != three+" "+four+" "+one {
		t.Errorf("after two failures: %s", got)
	}

	random := bob
	random.Conf += "remote-random\n"
	seen := map[string]bool{}
	for range 200 {
		seen[tunnels(random)[0].id()] = true
	}
	if len(seen) != 4 {
		t.Errorf("remote-random starts with %v", seen)
	}

	if tc := tunnels(Credentials{Conf: certificateOVPN})[0]; tc.OpenVPN.username != "" || strings.Contains(tc.OpenVPN.config, "auth-user-pass") {
		t.Errorf("a login for a file that needs none: %+v", tc.OpenVPN)
	}
	// Kept for the next file, but not sent to a server that does not ask.
	if tc := tunnels(Credentials{Conf: certificateOVPN, Username: "bob", Password: "secret"})[0]; tc.OpenVPN.username != "" {
		t.Error("the login is given though the file does not need it")
	}
}

func TestAnOpenVPNFileWithoutItsSavedLoginIsNotTried(t *testing.T) {
	_, err := openVPNFile{resolver: net.DefaultResolver}.Tunnels(context.Background(), Credentials{Conf: loginOVPN}, Location{}, nil)
	if !errors.Is(err, errLoginMissing) {
		t.Errorf("err = %v", err)
	}
}

func TestTheServerNamesOfAnOpenVPNFileAreLookedUp(t *testing.T) {
	c := Credentials{Conf: strings.Replace(certificateOVPN, "203.0.113.7 1194", "vpn.example 1195", 1)}
	list, err := openVPNFile{resolver: dnsServer(t, [4]byte{198, 51, 100, 9})}.Tunnels(context.Background(), c, Location{}, nil)
	if err != nil || ids(list) != "198.51.100.9:1195/udp" || list[0].Server != "vpn.example" || strings.Contains(list[0].OpenVPN.config, "vpn.example") {
		t.Errorf("got %s, err %v", ids(list), err)
	}
	// An answer that is not a server is no answer.
	if _, err := (openVPNFile{resolver: dnsServer(t, [4]byte{127, 0, 0, 1})}).Tunnels(context.Background(), c, Location{}, nil); !errors.Is(err, errServerNotFound) {
		t.Errorf("loopback: %v", err)
	}
}

func TestTheFileOrTheLoginOfAnOpenVPNFileCanBeReplacedAlone(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	var asked Credentials
	for _, id := range openVPNProviders {
		locked(m, func() { m.providers[id] = keepingProvider{fakeProvider{net}, &asked} })
	}
	srv := managerServer(t, m)
	for _, c := range []struct {
		body string
		want Credentials
	}{
		{`{"provider":"expressvpn","file":"one","fileName":"a.ovpn","username":" bob ","password":" p "}`, Credentials{Conf: "one", ConfName: "a.ovpn", Username: "bob", Password: " p "}},
		{`{"provider":"expressvpn","file":"two","fileName":"b.ovpn"}`, Credentials{Conf: "two", ConfName: "b.ovpn", Username: "bob", Password: " p "}},
		{`{"provider":"expressvpn","username":"eve","password":"q"}`, Credentials{Conf: "two", ConfName: "b.ovpn", Username: "eve", Password: "q"}},
		{`{"provider":"expressvpn","username":"eve"}`, Credentials{Conf: "two", ConfName: "b.ovpn", Username: "eve"}}, // for Verify to refuse
		// Nothing goes to another provider.
		{`{"provider":"openvpn","file":"three"}`, Credentials{Conf: "three"}},
		{`{"provider":"cyberghost","username":"bob","password":"p"}`, Credentials{Username: "bob", Password: "p"}},
	} {
		if code, body := post(t, srv, "signin", c.body); code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.body, code, body)
		}
		m.wg.Wait()
		if asked != c.want || m.config().Credentials != c.want {
			t.Errorf("%s: asked %+v, saved %+v", c.body, asked, m.config().Credentials)
		}
	}
}

func TestAnOpenVPNSignInAnswersWithTheCodesOfTheWindow(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	locked(m, func() { m.providers[ProviderOpenVPN] = openVPNFile{} })
	srv := managerServer(t, m)
	quoted := strings.NewReplacer("\n", `\n`, `"`, `\"`)
	text, files := besideIt(t)
	files = slices.DeleteFunc(files, func(c companion) bool { return c.Name == "client.key" })
	extra := `[{"name":"` + files[0].Name + `","text":"` + quoted.Replace(files[0].Text) + `"},{"name":"` + files[1].Name + `","text":"` + quoted.Replace(files[1].Text) + `"}]`
	const login = `"username":"bob","password":"p"`
	for name, c := range map[string]struct{ body, code string }{
		"login needed": {`"file":"` + quoted.Replace(loginOVPN) + `"`, `"code":"login_needed"`},
		"not a file":   {`"file":"hello",` + login, `"code":"invalid_file"`},
		"no file":      {login, `"code":"invalid_file"`},
		"too large":    {`"file":"` + strings.Repeat("a", maxOpenVPNFile+1) + `",` + login, `"code":"file_too_large"`},
		"no server":    {`"file":"client\ndev tun\n",` + login, `"code":"file_no_endpoint"`},
		"missing key":  {`"file":"` + quoted.Replace(text) + `","extra":` + extra + `,` + login, `needs \"client.key\"`},
		"extra too large": {`"file":"` + quoted.Replace(text) + `","extra":[{"name":"ca.crt","text":"` + strings.Repeat("a", maxOpenVPNFile+1) + `"}],` + login,
			`"code":"file_too_large"`},
		"extra with a folder": {`"file":"x","extra":[{"name":"../ca.crt","text":"x"}],` + login, `"code":"bad_request"`},
	} {
		code, body := post(t, srv, "signin", `{"provider":"openvpn",`+c.body+`}`)
		if code != http.StatusBadRequest || !strings.Contains(body, c.code) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if m.config().Provider != ProviderNordVPN {
		t.Error("a refused file signs out")
	}
	// The largest that is allowed goes through the size limit of the requests.
	full := strings.Repeat(`\n`, maxOpenVPNFile)
	five := []string{}
	for _, n := range []string{"1", "2", "3", "4"} {
		five = append(five, `{"name":"`+n+`","text":"`+full+`"}`)
	}
	if _, body := post(t, srv, "signin", `{"provider":"openvpn","file":"`+full+`","extra":[`+strings.Join(five, ",")+`]}`); !strings.Contains(body, `"invalid_file"`) {
		t.Errorf("the largest: %s", body)
	}
}
