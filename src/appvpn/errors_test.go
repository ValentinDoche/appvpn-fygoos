//go:build linux

package appvpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestEachErrorHasItsCodeAndItsSentence(t *testing.T) {
	limited := func(d time.Duration) error { return fmt.Errorf("NordVPN: %w", &rateLimitError{d}) }
	for _, c := range []struct {
		err          error
		code, action string
	}{
		{ErrBadCredentials, "bad_credentials", "NordVPN did not accept this token."},
		{limited(0), "rate_limited", "NordVPN received too many requests. Try again later."},
		{limited(2*time.Minute + 10*time.Second), "rate_limited", "NordVPN received too many requests. Try again in 2 min 10 s."},
		{ErrProviderDown, "provider_down", "The request to NordVPN failed."},
		{fmt.Errorf("endpoint h: %w", errServerNotFound), "provider_down", "Can't find the server of your WireGuard file."},
		{errNoAccountKey, "", "NordVPN did not send a key for this account."},
		{fmt.Errorf("%w: %w", ErrTunnelKept, ErrNoServer), "tunnel_kept", "No server is available now. Your current connection is kept."},
		{fmt.Errorf("%w: %w", ErrTunnelKept, limited(time.Minute)), "tunnel_kept", "NordVPN received too many requests. Your current connection is kept."},
		{fmt.Errorf("%w: x", ErrRulesFailed), "rules_failed", "Your change is saved. The protection could not be applied"},
		{ErrRulesRemain, "rules_remain", "You are signed out, but some apps may stay blocked."},
		{ErrSignInFirst, "config_unreadable", "Your settings could not be read. Sign in again first."},
		{ErrUnknownApp, "bad_request", "This app can't use the VPN now."},
		{ErrDockerApp, "bad_request", "Docker apps can't use the VPN yet."},
		{ErrBadLocation, "bad_request", "This location does not exist."},
		{ErrUnknownProvider, "bad_request", "This provider is not supported."},
		{errBadRequest, "bad_request", "App VPN did not understand this request."},
		{fmt.Errorf("%w: disk full", errNotSaved), "", "Your change could not be saved."},
		{errors.New("secret detail"), "", "Something went wrong."},
		{errFileTooLarge, "file_too_large", "This file is too large"},
		{fmt.Errorf("Surfshark: %w", errPrivateKeyInvalid), "invalid_key", "This is not a WireGuard private key."},
		{fmt.Errorf("Surfshark: %w", errPrivateKeyMissing), "bad_credentials", "Your NordVPN private key is missing."},
		{errOwnNetwork, "", "Your home network uses the same addresses as NordVPN's VPN."},
	} {
		if got := errorCode(c.err); got != c.code {
			t.Errorf("%v: code %q, want %q", c.err, got, c.code)
		}
		if got := actionMessage(c.err, oneApp()); !strings.HasPrefix(got, c.action) {
			t.Errorf("%v: %q, want %q", c.err, got, c.action)
		}
	}
}

func TestEachFailedConnectionHasItsCodeAndItsSentence(t *testing.T) {
	file, abroad, proton, ipvanish, key := oneApp(), oneApp(), oneApp(), oneApp(), oneApp()
	file.Provider, abroad.Country = ProviderWireGuard, "FR"
	proton.Provider, ipvanish.Provider, key.Provider = ProviderProton, ProviderIPVanish, ProviderSurfshark
	for _, c := range []struct {
		err        error
		cfg        Config
		code, text string
	}{
		{ErrBadCredentials, oneApp(), "bad_credentials", "NordVPN refused your token. Update it to connect again."},
		{&rateLimitError{time.Minute}, oneApp(), "rate_limited", "NordVPN received too many requests."},
		{ErrProviderDown, oneApp(), "provider_down", "The request to NordVPN failed."},
		{ErrNoServer, oneApp(), "no_server", "No server is available now."},
		{ErrNoServer, abroad, "no_server", "No server is available in this location."},
		{errNoHandshake, oneApp(), "no_handshake", "The VPN server does not answer. App VPN keeps trying."},
		{errNoHandshake, file, "no_handshake", "The VPN server does not answer. If it lasts, download a new file"},
		{errNoHandshake, proton, "no_handshake", "The VPN server does not answer. If it lasts, download a new file"},
		{errNoHandshake, ipvanish, "no_handshake", "The VPN server does not answer. If it lasts, download a new file"},
		{errNoHandshake, key, "no_handshake", "The VPN server does not answer. If it lasts, your private key may be wrong or deleted."},
		{errPrivateKeyMissing, key, "bad_credentials", "Your Surfshark private key is missing."},
		{errPrivateKeyInvalid, key, "invalid_key", "This is not a WireGuard private key."},
		{errOwnNetwork, key, "", "Your home network uses the same addresses as Surfshark's VPN."},
		{fmt.Errorf("endpoint: %w", errEndpointIPv6), file, "invalid_file", "The server of this file uses IPv6"},
		{errTunnelLost, oneApp(), "", "The VPN connection was lost."},
		{errors.New("detail"), oneApp(), "", "The VPN could not start."},
	} {
		m, _ := fakeManager(t, c.cfg)
		m.retryLaterLocked(time.Now(), c.err)
		if st := m.View().Status; st.Code != c.code || !strings.HasPrefix(st.Error, c.text) {
			t.Errorf("%v: %q %q, want %q %q", c.err, st.Code, st.Error, c.code, c.text)
		}
	}
}

// Each code has the sentence of design/COPY.md, word for word: there too, a
// value is in braces.
func TestEverySentenceIsTheOneOfTheDesign(t *testing.T) {
	design, err := os.ReadFile("../../design/COPY.md")
	if err != nil {
		t.Fatal(err)
	}
	nord, abroad, file, login, key, ovpn := oneApp(), oneApp(), oneApp(), oneApp(), oneApp(), oneApp()
	abroad.Country, file.Provider, login.Provider, key.Provider, ovpn.Provider = "FR", ProviderWireGuard, ProviderPIA, ProviderSurfshark, ProviderExpress
	limited := &rateLimitError{12 * time.Second}
	const rules = "The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center."
	type sentence struct {
		err        error
		cfg        Config
		code, text string
	}
	provider := "NordVPN" // as the design writes it in these sentences
	check := func(where string, list []sentence, message func(error, Config) string) {
		t.Helper()
		for _, c := range list {
			if got := message(c.err, c.cfg); got != c.text || errorCode(c.err) != c.code {
				t.Errorf("%s, %v: %q %q, want %q %q", where, c.err, errorCode(c.err), got, c.code, c.text)
			}
			written := strings.NewReplacer("12 s.", "{duration}.", `"client.key"`, `"{file}"`, `"port"`, `"{option}"`, `("up")`, `("{option}")`,
				`("http-proxy-user-pass")`, `("{option}")`, `("management")`, `("{option}")`, `("secret")`, `("{option}")`, `("push")`, `("{option}")`, "Your change is saved. "+rules, rules, "NordVPN", provider,
				"as Private Internet Access's VPN", "as Surfshark's VPN").Replace(c.text)
			if errors.Is(c.err, ErrTunnelKept) {
				_, written, _ = strings.Cut(written, ". ")
			}
			if !strings.Contains(string(design), "| "+written) && !strings.Contains(string(design), ": "+written) {
				t.Errorf("%s: not in COPY.md: %q", where, written)
			}
		}
	}
	files := []sentence{
		{errFileTooLarge, file, "file_too_large", "This file is too large for a WireGuard file. Choose another one."},
		{errNoEndpoint, file, "file_no_endpoint", "This file has no server address. Download it again from your provider."},
		{errManyPeers, file, "file_many_peers", "This file has more than one server. Use a file with one server."},
		{errNotWireGuard, file, "invalid_file", "This is not a WireGuard file. Choose a .conf file from your provider."},
		{errNoPrivateKey, file, "invalid_file", "This file has no private key. Download it again from your provider."},
		{errBadKey, file, "invalid_file", "A key in this file is not valid. Download it again from your provider."},
		{errNoAddress, file, "invalid_file", "This file has no IPv4 address. Ask your provider for a file with IPv4."},
		{errBadAddress, file, "invalid_file", "An address in this file is not valid. Download it again from your provider."},
		{errNoPeer, file, "invalid_file", "This file has no server key. Download it again from your provider."},
		{errBadEndpoint, file, "invalid_file", "The server address in this file is not valid. Download it again from your provider."},
		{errEndpointIPv6, file, "invalid_file", "The server of this file uses IPv6, which App VPN can't use. Ask your provider for a server with IPv4."},

		{errOpenVPNTooLarge, ovpn, "file_too_large", "This file is too large for an OpenVPN file. Choose another one."},
		{errNotOpenVPN, ovpn, "invalid_file", "This is not an OpenVPN file. Choose a .ovpn file from your provider."},
		{errOpenVPNLine, ovpn, "invalid_file", "A line of this file can't be read. Download it again from your provider."},
		{errOpenVPNUnknown, ovpn, "invalid_file", "This file has an option that App VPN does not know. Ask your provider for a standard OpenVPN file."},
		{errOpenVPNNoRemote, ovpn, "file_no_endpoint", "This file has no server address. Download it again from your provider."},
		{errOpenVPNBadRemote, ovpn, "invalid_file", "A server address in this file is not valid. Download it again from your provider."},
		{errOpenVPNManyRemote, ovpn, "invalid_file", "This file has too many servers. Use a file with fewer servers."},
		{errOpenVPNIPv6, ovpn, "invalid_file", "The server of this file uses IPv6, which App VPN can't use. Ask your provider for a server with IPv4."},
		{errOpenVPNTap, ovpn, "invalid_file", "This file uses the TAP mode, which App VPN can't use. Ask your provider for a file with the TUN mode."},
		{errOpenVPNNoCA, ovpn, "invalid_file", "This file has no certificate to check the server. Download it again from your provider."},
		{errOpenVPNBadCert, ovpn, "invalid_file", "A certificate in this file is not valid. Download it again from your provider."},
		{errOpenVPNExpired, ovpn, "invalid_file", "The certificate of this file has expired. Download it again from your provider."},
		{errOpenVPNBadKey, ovpn, "invalid_file", "A key in this file is not valid. Download it again from your provider."},
		{errOpenVPNEncrypted, ovpn, "invalid_file", "The key of this file is protected by a password, which App VPN can't use. Ask your provider for a file without it."},
		{errOpenVPNNoLogin, ovpn, "invalid_file", "This file has no way to sign in to the server. Download it again from your provider."},
		{errOpenVPNTwoTLSKeys, ovpn, "invalid_file", "This file has several keys where one is allowed. Download it again from your provider."},
		{errOpenVPNCipher, ovpn, "invalid_file", "This file uses an encryption that is missing or too old. Ask your provider for a file with AES or ChaCha20."},
		{errOpenVPNAuth, ovpn, "invalid_file", "This file uses a message check that is missing or too old. Ask your provider for a file with SHA256 or SHA512."},
		{errOpenVPNCompressed, ovpn, "invalid_file", "This file uses compression, which App VPN refuses. Ask your provider for a file without it."},
		{refusedScript.of("up"), ovpn, "invalid_file", `This file asks to run a program ("up"), which App VPN never does. Use a file without this option.`},
		{refusedFile.of("http-proxy-user-pass"), ovpn, "invalid_file", `This file uses something outside of itself ("http-proxy-user-pass"), which App VPN can't use. Use a file without this option.`},
		{refusedControl.of("management"), ovpn, "invalid_file", `This file changes how OpenVPN is run ("management"), which only App VPN does. Use a file without this option.`},
		{refusedNetwork.of("secret"), ovpn, "invalid_file", `This file uses a mode that App VPN does not support ("secret"). Ask your provider for a standard OpenVPN file.`},
		{refusedServer.of("push"), ovpn, "invalid_file", `This file is for a server ("push"). Choose the one for a client.`},
		{refusedValue.of("port"), ovpn, "invalid_file", `The option "port" of this file is not valid. Download it again from your provider.`},
		{newOpenVPNError(codeInvalidFile, "", missingFile("/x/client.key")), ovpn, "invalid_file", `This file needs "client.key". Add it with the .ovpn file.`},
		{newOpenVPNError(codeInvalidFile, "", missingFile("")), ovpn, "invalid_file", "This file needs another file with a certificate or a key. Add it with the .ovpn file."},
		{errLoginNeeded, ovpn, "login_needed", "This file needs a username and password."},
		{errLoginUnusable, ovpn, "bad_credentials", "OpenVPN can't use this username or password. Each has 127 characters at most, on one line."},
	}
	both := append(files,
		sentence{ErrProviderDown, nord, "provider_down", "The request to NordVPN failed. Check the internet connection of your NAS."},
		sentence{errServerNotFound, file, "provider_down", "Can't find the server of your WireGuard file. Check the internet connection of your NAS, or replace the file."},
		sentence{errNoAccountKey, nord, "", "NordVPN did not send a key for this account. Check your subscription in your Nord Account, then try again."},
		sentence{errPrivateKeyInvalid, key, "invalid_key", "This is not a WireGuard private key. Check it, or create a new one at Surfshark."},
		sentence{errPrivateKeyMissing, key, "bad_credentials", "Your Surfshark private key is missing. Enter it again in Settings."},
		sentence{errOwnNetwork, key, "", "Your home network uses the same addresses as Surfshark's VPN. App VPN can't connect from this network."},
		sentence{fmt.Errorf("PIA server: %w", errOwnNetwork), login, "", "Your home network uses the same addresses as Private Internet Access's VPN. App VPN can't connect from this network."},
		sentence{errSubscription, login, "", "Your Private Internet Access subscription has expired. Renew it, then try again."},
		sentence{errKeyRefused, login, "", "Private Internet Access did not accept the key of this NAS. Check your subscription, then try again."})
	check("form", append(both[:len(both):len(both)], []sentence{
		{ErrBadCredentials, nord, "bad_credentials", "NordVPN did not accept this token. Check it or create a new one."},
		{errLoginRefused, login, "bad_credentials", "Private Internet Access did not accept this username or password. Check both, then try again."},
		{limited, nord, "rate_limited", "NordVPN received too many requests. Try again in 12 s."},
		{&rateLimitError{}, nord, "rate_limited", "NordVPN received too many requests. Try again later."},
		{fmt.Errorf("%w: %w", ErrTunnelKept, limited), nord, "tunnel_kept", "NordVPN received too many requests. Your current connection is kept."},
		{fmt.Errorf("%w: %w", ErrTunnelKept, ErrNoServer), abroad, "tunnel_kept", "No server is available in this location. Your current connection is kept."},
		{ErrNoServer, abroad, "no_server", "No server is available in this location. Choose another location."},
		{ErrNoServer, nord, "no_server", "No server is available now. App VPN keeps trying."},
		{ErrRulesFailed, nord, "rules_failed", "Your change is saved. " + rules},
		{ErrRulesRemain, nord, "rules_remain", "You are signed out, but some apps may stay blocked. App VPN keeps trying to unblock them."},
		{ErrSignInFirst, nord, "config_unreadable", "Your settings could not be read. Sign in again first."},
		{errAddressForm, login, "invalid_address", "Enter an address and a port, such as 127.0.0.1:8080."},
		{errAddressAway, login, "invalid_address", "This address is not the one of your NAS. Use 127.0.0.1 with the port of qBittorrent."},
		{errBadRequest, nord, "bad_request", "App VPN did not understand this request. Reload the window, then try again."},
		{ErrUnknownApp, nord, "bad_request", "This app can't use the VPN now. Reload the window."},
		{ErrDockerApp, nord, "bad_request", "Docker apps can't use the VPN yet. Choose another app."},
		{ErrBadLocation, nord, "bad_request", "This location does not exist. Choose another one."},
		{ErrUnknownProvider, nord, "bad_request", "This provider is not supported. Choose another one."},
		{errNotSaved, nord, "", "Your change could not be saved. The storage of your NAS may be full. Check it, then try again."},
		{errors.New("x"), nord, "", "Something went wrong. Try again. If it happens again, download the diagnostics in Settings."},
	}...), actionMessage)
	check("status", append(both[:len(both):len(both)], []sentence{
		{ErrBadCredentials, nord, "bad_credentials", "NordVPN refused your token. Update it to connect again."},
		{errLoginRefused, login, "bad_credentials", "Private Internet Access refused your username or password. Update your password to connect again."},
		{fmt.Errorf("PIA: %w", errLoginMissing), login, "bad_credentials", "Your Private Internet Access username and password are missing. Enter them again in Settings."},
		{limited, nord, "rate_limited", "NordVPN received too many requests."},
		{ErrNoServer, abroad, "no_server", "No server is available in this location. Choose another location."},
		{ErrNoServer, nord, "no_server", "No server is available now. App VPN keeps trying."},
		{errNoHandshake, nord, "no_handshake", "The VPN server does not answer. App VPN keeps trying."},
		{errNoHandshake, file, "no_handshake", "The VPN server does not answer. If it lasts, download a new file from your provider and replace this one."},
		{errServerRefusedLogin, ovpn, "bad_credentials", "The VPN server refused your username or password. They may differ from those of your account. Update your password to connect again."},
		{errLoginMissing, ovpn, "bad_credentials", "The username and password of your OpenVPN file are missing. Enter them again in Settings."},
		{errServerNotFound, ovpn, "provider_down", "Can't find the server of your OpenVPN file. Check the internet connection of your NAS, or replace the file."},
		{fmt.Errorf("%w: %w", errNoHandshake, errServerCompresses), ovpn, "", "This VPN server uses compression, which App VPN refuses. Ask your provider for a file without it, then replace this one."},
		{fmt.Errorf("%w: %w", errTunnelLost, errServerCompresses), ovpn, "", "This VPN server uses compression, which App VPN refuses. Ask your provider for a file without it, then replace this one."},
		{errSecondFactor, ovpn, "", "The VPN server asks for a code besides your password, which App VPN can't give. Ask your provider for a file that does not need one."},
		{errOwnNetwork, ovpn, "", "Your home network uses the same addresses as this VPN. App VPN can't connect from this network."},
		{errOwnNetwork, file, "", "Your home network uses the same addresses as this VPN. App VPN can't connect from this network."},
		{errPublicAddress, ovpn, "", "This VPN server gives your NAS a public address, which App VPN refuses. Ask your provider for another file, then replace this one."},
		{errNoHandshake, ovpn, "no_handshake", "The VPN server does not answer. If it lasts, download a new file from your provider and replace this one."},
		{errNoHandshake, key, "no_handshake", "The VPN server does not answer. If it lasts, your private key may be wrong or deleted. Create a new one at Surfshark, then update it."},
		{ErrUnknownProvider, nord, "bad_request", "This provider is not supported. Choose another one."},
		{errTunnelLost, nord, "", "The VPN connection was lost. App VPN keeps trying."},
		{errors.New("x"), nord, "", "The VPN could not start. App VPN keeps trying. If it lasts, download the diagnostics in Settings."},
	}...), userMessage)
	check("port", []sentence{
		{fmt.Errorf("PIA port: %w", ErrProviderDown), login, "provider_down", "Private Internet Access did not answer when asked for a port. App VPN keeps trying."},
		{limited, login, "rate_limited", "Private Internet Access received too many requests. App VPN asks for a port again later."},
		{fmt.Errorf("PIA: %w", errPortRefused), login, "port_refused", "Private Internet Access refused to give a port. App VPN keeps trying."},
		{fmt.Errorf("PIA: %w", errPortUnusable), login, "port_unusable", "Private Internet Access gave only ports that your NAS can't use. App VPN keeps trying."},
		{errLoginRefused, login, "bad_credentials", "Private Internet Access refused your username or password. Update your password."},
		{errSubscription, login, "", "Your Private Internet Access subscription has expired. Renew it, then try again."},
	}, portMessage)
	said := func(err error, _ Config) string { return err.Error() }
	check("refused request", []sentence{
		{errNotFromFygoOS, nord, "", "Open App VPN from the FygoOS desktop, as an admin."},
		{errNoRequestedWith, nord, "bad_request", "App VPN did not understand this request. Reload the window, then try again."},
	}, said)
	check("settings lost", []sentence{{ErrConfigUnreadable, nord, "config_unreadable", "Your settings could not be read. Sign in again, then choose your apps again."}},
		func(error, Config) string { return textConfigLost })
	check("rules, in the state", []sentence{{ErrRulesFailed, nord, "rules_failed", rules}}, func(error, Config) string { return textRulesFailed })

	provider = "{provider}"
	m := connectedManager(t, nord)
	countries := func(err error, _ Config) string { return m.countriesMessage(err) }
	check("countries, connected", []sentence{{ErrProviderDown, nord, "provider_down", "NordVPN did not send the list. Your current connection is not affected."}}, countries)
	m.status.State = StateError
	check("countries, down", []sentence{{ErrProviderDown, nord, "provider_down", "NordVPN did not send the list. Check the internet connection of your NAS, or try again later."}}, countries)
}

func TestFailedRulesHaveACodeThatDoesNotHideTheOneOfTheConnection(t *testing.T) {
	m, net := connected(t, oneApp())
	net.change(func() { net.fail = errors.New("locked") })
	m.tick(time.Now(), true)
	if st := m.View().Status; st.State != StateConnected || st.Code != "rules_failed" || st.Error != textRulesFailed {
		t.Errorf("connected: %+v", st)
	}
	m.retryLaterLocked(time.Now(), ErrBadCredentials)
	if v := m.View(); v.Status.Code != "bad_credentials" || !v.RulesFailed {
		t.Errorf("refused: %+v", v.Status)
	}
	if err := m.SignOut(); !errors.Is(err, ErrRulesRemain) {
		t.Fatal(err)
	}
	if st := m.View().Status; st.Code != "rules_failed" || st.Error != textRulesRemain {
		t.Errorf("signed out: %+v", st)
	}
}

func TestEachUnusableFileSaysWhy(t *testing.T) {
	const key, peer = "[Interface]\nPrivateKey=" + testKey + "\n", "[Peer]\nPublicKey=" + testPeer + "\n"
	const address, end = "Address=10.2.0.2/32\n", "Endpoint=1.2.3.4:51820\n"
	for conf, want := range map[string]*fileError{
		"":                             errNotWireGuard,
		"hello = world\n[remote]\na=b": errNotWireGuard,
		"[Interface]\n" + strings.Repeat("a", 70<<10): errNotWireGuard,
		"[Interface]\n" + address + peer + end:        errNoPrivateKey,
		"[Interface]\nPrivateKey=abc\n":               errBadKey,
		key + peer + end:                              errNoAddress,
		key + "Address=127.0.0.1/8\n" + peer + end:    errBadAddress,
		key + address:                                 errNoPeer,
		key + address + peer:                          errNoEndpoint,
		key + address + peer + "Endpoint=vpn.example": errBadEndpoint,
		key + address + peer + "Endpoint=:51820":      errBadEndpoint,
		key + address + peer + "Endpoint=h:99999":     errBadEndpoint,
		key + address + peer + "Endpoint=[fd00::1]:1": errEndpointIPv6,
		key + address + peer + end + peer:             errManyPeers,
		key + address + peer + end + "[Peer]\n":       errManyPeers,
		key + address + peer + "Endpoint=0.0.0.0:1":   errBadEndpoint,
	} {
		err := wireGuardFile{}.Verify(context.Background(), Credentials{Conf: conf})
		var got *fileError
		if !errors.As(err, &got) || got != want || !errors.Is(err, ErrInvalidWireGuard) {
			t.Errorf("%.60q: %v, want %v", conf, err, want)
		}
	}
	for _, c := range [][2]string{{errNoEndpoint.code, "file_no_endpoint"}, {errManyPeers.code, "file_many_peers"}, {errBadKey.code, "invalid_file"}} {
		if c[0] != c[1] {
			t.Errorf("code %s, want %s", c[0], c[1])
		}
	}
}

func TestTheNameOfAFileIsKeptWithoutItsFoldersNorHiddenCharacters(t *testing.T) {
	long := strings.Repeat("é", 100)
	for name, want := range map[string]string{
		"office-fr.conf": "office-fr.conf", `C:\Users\me\fr.conf`: "fr.conf", "/home/me/fr.conf": "fr.conf", "../../": "",
		"a\x00b\nc\u202e.conf": "abc.conf", "  my file.conf ": "my file.conf", "": "", long: long[:2*maxFileName],
	} {
		if got := cleanFileName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestOnlyTheEndOfALongTokenIsShown(t *testing.T) {
	for token, want := range map[string]string{"": "", strings.Repeat("a", 27) + "wxyz": "", strings.Repeat("a", 28) + "wxyz": "wxyz"} {
		cfg := oneApp()
		cfg.Token = token
		if got := cfg.account().TokenEnd; got != want {
			t.Errorf("%d characters: %q, want %q", len(token), got, want)
		}
	}
	for _, p := range registry { // a key or a password is not a token
		cfg := oneApp()
		cfg.Provider, cfg.Token = p.id, strings.Repeat("a", 60)+"wxyz"
		cfg.Username, cfg.Password = "p1234567", "canary"
		got := cfg.account()
		if (got.TokenEnd != "") != (p.sign == signToken) || (got.Username != "") != (p.sign == signLogin || p.sign == signFileLogin) || got.Sign != p.sign {
			t.Errorf("%s: %+v", p.id, got)
		}
		if data, err := json.Marshal(got); err != nil || strings.Contains(string(data), "canary") {
			t.Errorf("%s: %s, %v", p.id, data, err)
		}
	}
	if defaultConfig().account() != nil {
		t.Error("an account though signed out")
	}
}

func TestWhatIsKnownOfTheLastTunnelGoesWithTheAccount(t *testing.T) {
	m, net := connected(t, oneApp())
	if v := m.View(); v.Last == nil || v.Last.Server != "one" || v.Status.Reconnecting {
		t.Errorf("connected: last %+v, status %+v", v.Last, v.Status)
	}
	net.change(func() { net.state.up = false })
	m.tick(time.Now(), false)
	if v := m.View(); !v.Status.Reconnecting || v.Last == nil {
		t.Errorf("repaired: last %+v, status %+v", v.Last, v.Status)
	}
	m.lastLeak = &LastLeak{}
	net.change(func() { net.providerErr = ErrProviderDown })
	if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "other"}); err != nil {
		t.Fatal(err)
	}
	if v := m.View(); v.Last != nil || v.LastLeak != nil || v.Status.Reconnecting {
		t.Errorf("another account: last %+v, leak %+v, status %+v", v.Last, v.LastLeak, v.Status)
	}
	m.wg.Wait()

	m, _ = connected(t, oneApp())
	m.lastLeak = &LastLeak{}
	if err := m.SignOut(); err != nil {
		t.Fatal(err)
	}
	if v := m.View(); v.Last != nil || v.LastLeak != nil {
		t.Errorf("signed out: last %+v, leak %+v", v.Last, v.LastLeak)
	}
}

// post sends a change as our page does and returns the answer's code and body.
func post(t *testing.T, srv *httptest.Server, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+testPrefix+"/api/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", requestedWith)
	req.Header.Set(adminHeader, "true")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data)
}

func managerServer(t *testing.T, m *Manager) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(Handler(m, testPrefix, NewAccess(fromFygoOS.UID, []uint32{fygoUID})))
	t.Cleanup(srv.Close)
	return srv
}

func TestTheAnswerToARefusedActionHasACodeAndADelay(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	m.providers[ProviderNordVPN] = refusingProvider{&rateLimitError{90 * time.Second}}
	m.providers[ProviderWireGuard] = wireGuardFile{}
	srv := managerServer(t, m)
	big, err := json.Marshal(map[string]string{"provider": "wireguard", "conf": strings.Repeat("a", maxConf+1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, body, want string }{
		{"signin", `{"provider":"nordvpn","token":"x"}`, `"code":"rate_limited","retryAfter":90}`},
		{"signin", `{"provider":"wireguard","conf":"x"}`, `"code":"invalid_file"}`},
		{"signin", string(big), `"code":"file_too_large"}`},
		{"signin", `{"provider":"wireguard","conf":"` + strings.Repeat("a", maxBody) + `"}`, `"code":"file_too_large"}`},
		{"options", `{}`, `"code":"bad_request"}`},
		{"options", `{"killSwitch":null}`, `"code":"bad_request"}`},
		{"options", `{"killSwitch":"false"}`, `"code":"bad_request"}`},
		{"apps", `{`, `"code":"bad_request"}`},
		{"apps", `{"name":"none","on":true}`, `"code":"bad_request"}`},
	} {
		code, body := post(t, srv, c.path, c.body)
		if code != http.StatusBadRequest || !strings.HasSuffix(strings.TrimSpace(body), c.want) || strings.Contains(body, `"error":""`) {
			t.Errorf("%s %.50s: %d %s, want %s", c.path, c.body, code, body, c.want)
		}
	}
	if !m.config().KillSwitch {
		t.Fatal("a refused request changed the kill switch")
	}
	if code, body := post(t, srv, "options", `{"killSwitch":false}`); code != http.StatusOK || m.config().KillSwitch || !m.config().BlockIPv6 {
		t.Errorf("explicit false: %d %s", code, body)
	}
}

// refusingProvider answers err to everything.
type refusingProvider struct{ err error }

func (p refusingProvider) Verify(context.Context, Credentials) error { return p.err }
func (p refusingProvider) Tunnels(context.Context, Credentials, Location, []string) ([]TunnelConfig, error) {
	return nil, p.err
}
func (p refusingProvider) Countries(context.Context) ([]Country, error) { return nil, p.err }

func TestNoAnswerOfTheAPIHoldsACredential(t *testing.T) {
	var logged strings.Builder
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	const token, name = canaryOldToken, "canary-name.conf"
	conf := canaryConfig().Conf
	const canaryPassword = " canary password+p-canary "
	secrets := []string{strings.TrimSpace(canaryPassword), token, token[:40], token[8:], strings.TrimRight(canaryPrivate, "="), strings.TrimRight(canaryShared, "="),
		strings.TrimRight(canaryKey('k'), "="), "PrivateKey", canaryPrivate[:12], strings.TrimRight(canaryKey('v'), "="), strings.TrimRight(canaryTunnelKey, "="), strings.TrimRight(canaryTunnelShared, "=")}
	const canaryServer = "canary.vpn.example"
	secrets = append(secrets, strings.Split(ovpnTest.key, "\n")[1], canaryServer)
	ovpn := strings.Replace(expressOVPN, "city-1-ca-version-2.expressnetw.example", canaryServer, 1)
	quote := func(s string) string {
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for provider, signIn := range map[string]string{
		ProviderNordVPN:   `{"provider":"nordvpn","token":` + quote(token) + `}`,
		ProviderWireGuard: `{"provider":"wireguard","conf":` + quote(conf) + `,"confName":"` + name + `"}`,
		ProviderPIA:       `{"provider":"pia","username":"p-canary","password":` + quote(canaryPassword) + `}`,
		ProviderSurfshark: `{"provider":"surfshark","key":` + quote(" "+canaryKey('v')+"\n") + `}`,
		ProviderProton:    `{"provider":"protonvpn","conf":` + quote(conf) + `,"confName":"` + name + `"}`,
		ProviderIPVanish:  `{"provider":"ipvanish","conf":` + quote(conf) + `,"confName":"` + name + `"}`,
		ProviderExpress: `{"provider":"expressvpn","file":` + quote(ovpn) + `,"fileName":"` + name + `","username":"p-canary","password":` + quote(canaryPassword) +
			`,"extra":[{"name":"x","text":"x"}]}`,
	} {
		cfg := oneApp()
		cfg.Provider, cfg.Token = "", ""
		m, net := fakeManager(t, cfg)
		tc := canaryTunnel()
		tc.Server = "one"
		net.change(func() { net.servers = []TunnelConfig{tc} })
		m.providers[provider] = m.providers[ProviderNordVPN]
		srv := managerServer(t, m)
		check := func(what, body string) {
			t.Helper()
			for _, s := range secrets {
				if strings.Contains(body, s) {
					t.Errorf("%s, %s: %q in %s", provider, what, s, body)
				}
			}
		}
		state := func(when string) string {
			t.Helper()
			resp := request(t, http.MethodGet, srv.URL+"/api/state", "true")
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			check("state "+when, string(data))
			return string(data)
		}
		act := func(path, body string, want int) {
			t.Helper()
			code, answer := post(t, srv, path, body)
			if code != want {
				t.Errorf("%s, %s: %d %s", provider, path, code, answer)
			}
			check(path, answer)
			m.wg.Wait()
			state("after " + path)
		}
		act("signin", signIn, http.StatusOK)
		want := map[string]string{
			ProviderNordVPN:   `"account":{"provider":"nordvpn","sign":"token","tokenEnd":"cdef"}`,
			ProviderWireGuard: `"account":{"provider":"wireguard","sign":"file","fileName":"` + name + `"}`,
			ProviderPIA:       `"account":{"provider":"pia","sign":"login","username":"p-canary"}`,
			ProviderSurfshark: `"account":{"provider":"surfshark","sign":"key"}`,
			ProviderProton:    `"account":{"provider":"protonvpn","sign":"file","fileName":"` + name + `"}`,
			ProviderIPVanish:  `"account":{"provider":"ipvanish","sign":"file","fileName":"` + name + `"}`,
			ProviderExpress:   `"account":{"provider":"expressvpn","sign":"file_login","username":"p-canary","fileName":"` + name + `"}`,
		}[provider]
		if s := state("signed in"); !strings.Contains(s, want) {
			t.Errorf("%s: %s, want %s", provider, s, want)
		}
		act("location", `{"country":"FR"}`, http.StatusOK)
		act("reconnect", `{}`, http.StatusOK)
		act("options", `{"blockIPv6":false}`, http.StatusOK)
		act("leaktest", `{}`, http.StatusOK)
		_, report := post(t, srv, "diagnostics", `{}`)
		check("diagnostics", report)
		if text := report + logged.String(); strings.Contains(text, name) || strings.Contains(text, "p-canary") {
			t.Error("the name of the file or of the user is in the diagnostics or in the log")
		}
		net.change(func() { net.fail = errors.New("locked") })
		act("apps", `{"name":"mine","on":false}`, http.StatusBadRequest)
		net.change(func() { net.fail = nil })

		// Refused: by the provider, for its content, for its shape.
		m.providers[provider] = refusingProvider{ErrBadCredentials}
		act("signin", signIn, http.StatusBadRequest)
		m.providers[ProviderWireGuard] = wireGuardFile{}
		act("signin", `{"provider":"wireguard","conf":`+quote(conf+"[Peer]\nPublicKey="+canaryKey('k'))+`}`, http.StatusBadRequest)
		act("signin", `{"provider":"wireguard","conf":`+quote(strings.Replace(conf, canaryHost+":51820", canaryPrivate, 1))+`}`, http.StatusBadRequest)
		m.providers[ProviderOpenVPN] = openVPNFile{}
		act("signin", `{"provider":"openvpn","file":`+quote(ovpn+canaryPassword)+`}`, http.StatusBadRequest)
		act("signin", `{"provider":"openvpn","file":`+quote(ovpn)+`,"password":`+quote(canaryPassword)+`}`, http.StatusBadRequest)
		act("signin", `{"provider":"wireguard","conf":[`+quote(conf)+`,`+quote(token)+`]}`, http.StatusBadRequest)
		m.opts.StateDir += "/missing"
		act("options", `{"blockIPv6":true}`, http.StatusBadRequest)
		m.opts.StateDir = strings.TrimSuffix(m.opts.StateDir, "/missing")

		act("signout", `{}`, http.StatusOK)
		if s := state("signed out"); strings.Contains(s, "account") || m.config().ConfName != "" {
			t.Errorf("%s: signed out: %s, file name %q", provider, s, m.config().ConfName)
		}
	}
	for _, s := range secrets {
		if strings.Contains(logged.String(), s) {
			t.Errorf("%q in the log:\n%s", s, &logged)
		}
	}
}

func TestTheNameOfTheFileGoesWithItsProvider(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	for _, id := range append(slices.Concat(fileProviders, openVPNProviders), ProviderSurfshark) {
		m.providers[id] = m.providers[ProviderNordVPN]
	}
	for _, c := range []struct{ provider, want string }{{ProviderWireGuard, "fr.conf"}, {ProviderNordVPN, ""}, {ProviderProton, "fr.conf"},
		{ProviderSurfshark, ""}, {ProviderIPVanish, "fr.conf"}} {
		if err := m.SignIn(context.Background(), c.provider, Credentials{Token: "t", Conf: "c", ConfName: "fr.conf"}); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if cfg, err := loadConfig(m.opts.StateDir); err != nil || cfg.ConfName != c.want || cfg.Version != 1 {
			t.Errorf("%s: name %q, version %d, err %v", c.provider, cfg.ConfName, cfg.Version, err)
		}
	}
}

func TestTheNameOfTheFileIsCleanedAtSignIn(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	m.providers[ProviderWireGuard] = m.providers[ProviderNordVPN]
	if err := m.SignIn(context.Background(), ProviderWireGuard, Credentials{Conf: "c", ConfName: "C:\\Users\\me\\fr\u202e.conf"}); err != nil {
		t.Fatal(err)
	}
	if got := m.View().Account.FileName; got != "fr.conf" {
		t.Errorf("got %q", got)
	}
}

func TestTheSameFileUnderAnotherNameIsNotAnotherAccount(t *testing.T) {
	for _, id := range slices.Concat(fileProviders, openVPNProviders) {
		sameFileUnderAnotherName(t, id)
	}
}

func sameFileUnderAnotherName(t *testing.T, provider string) {
	t.Helper()
	cfg := oneApp()
	cfg.Provider, cfg.Credentials = provider, Credentials{Conf: "same", ConfName: "old.conf"}
	for conf, kept := range map[string]bool{"same": true, "other": false} {
		m, net := fakeManager(t, cfg)
		m.providers[provider] = m.providers[ProviderNordVPN]
		m.connect()
		m.wg.Wait()
		m.lastLeak = &LastLeak{}
		net.change(func() { net.providerErr = ErrProviderDown }) // so that only a kept tunnel stays
		if err := m.SignIn(context.Background(), provider, Credentials{Conf: conf, ConfName: "new.conf"}); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if v := m.View(); (v.LastLeak != nil) != kept || (v.Last != nil) != kept || (v.Status.State == StateConnected) != kept || v.Account.FileName != "new.conf" {
			t.Errorf("%s, %s: last %+v, leak %+v, status %+v, account %+v", provider, conf, v.Last, v.LastLeak, v.Status, v.Account)
		}
	}
}

func TestARefusedSignInWithAPasswordSpeaksOfThePassword(t *testing.T) {
	m, _ := fakeManager(t, oneApp()) // still signed in to NordVPN
	m.providers[ProviderPIA] = refusingProvider{errLoginRefused}
	srv := managerServer(t, m)
	code, body := post(t, srv, "signin", `{"provider":"pia","username":"p1","password":"x"}`)
	if want := `{"error":"Private Internet Access did not accept this username or password. Check both, then try again.","code":"bad_credentials"}`; code != http.StatusBadRequest || strings.TrimSpace(body) != want {
		t.Errorf("%d %s", code, body)
	}
	if m.config().Provider != ProviderNordVPN {
		t.Error("a refused sign-in was saved")
	}
	for _, field := range []string{"username", "password"} {
		if _, body := post(t, srv, "signin", `{"provider":"pia","`+field+`":"`+strings.Repeat("a", maxLogin+1)+`"}`); !strings.Contains(body, `"bad_request"`) {
			t.Errorf("a very long %s: %s", field, body)
		}
	}
}

func TestAPrivateKeyIsCheckedCleanedAndSavedAndCanBeUpdatedWhileSignedIn(t *testing.T) {
	var logged strings.Builder
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	m, _ := fakeManager(t, oneApp())
	f, s := newFakeSurfshark(t)
	m.providers[ProviderSurfshark] = s
	srv := managerServer(t, m)
	signIn := func(key, want string) {
		t.Helper()
		body, err := json.Marshal(map[string]string{"provider": "surfshark", "key": key, "token": "x", "conf": "x"})
		if err != nil {
			t.Fatal(err)
		}
		code, answer := post(t, srv, "signin", string(body))
		m.wg.Wait()
		if want == "" && code != http.StatusOK || want != "" && (code != http.StatusBadRequest || strings.TrimSpace(answer) != want) {
			t.Errorf("%d %s, want %s", code, answer, want)
		}
	}
	const invalid = `{"error":"This is not a WireGuard private key. Check it, or create a new one at Surfshark.","code":"invalid_key"}`
	signIn("canary", invalid)
	signIn("", invalid)
	if m.config().Provider != ProviderNordVPN || f.requests() != 0 {
		t.Errorf("a refused sign-in was saved, or asked %q", f.asked)
	}
	first, second := canaryKey('v'), canaryKey('t')
	signIn(" "+first+"\n", "")
	if v := m.View(); v.Status.State != StateConnected || v.Account.Sign != signKey || v.Status.City == "" {
		t.Errorf("signed in: %+v, account %+v", v.Status, v.Account)
	}
	if err := m.SetLocation(context.Background(), Location{Country: "FR", City: "Paris"}); err != nil {
		t.Fatal(err)
	}
	signIn("\t"+second+" ", "")
	signIn(surfsharkKey("fr-par.prod.surfshark.com"), invalid) // the key of a server
	saved, err := loadConfig(m.opts.StateDir)
	if want := (Credentials{Key: second}); err != nil || saved.Credentials != want || saved.Country != "FR" || saved.Version != 1 {
		t.Errorf("saved %+v, %v", saved, err)
	}
	report := m.Diagnostics(output)
	for _, secret := range []string{first, second, "canary", surfsharkDomain, surfsharkIP("fr-par.prod.surfshark.com").String()} {
		if strings.Contains(report, secret) || strings.Contains(strings.Join(f.asked, ""), secret) {
			t.Errorf("%s is in the diagnostics or in a request:\n%s", secret, report)
		}
		if strings.HasPrefix(secret, "canary") || len(secret) == 44 {
			if strings.Contains(logged.String(), secret) {
				t.Errorf("%s is in the log:\n%s", secret, &logged)
			}
		}
	}
}

func TestAKeyLostByAnOlderVersionIsAskedAgainWithoutAnyRequest(t *testing.T) {
	cfg := oneApp()
	cfg.Provider, cfg.Token = ProviderSurfshark, ""
	m, _ := fakeManager(t, cfg)
	f, s := newFakeSurfshark(t)
	m.providers[ProviderSurfshark] = s
	m.connect()
	m.wg.Wait()
	v := m.View()
	if st := v.Status; st.State != StateError || st.Code != "bad_credentials" || st.Error != "Your Surfshark private key is missing. Enter it again in Settings." {
		t.Errorf("status %+v", st)
	}
	if v.Protection != "blocked" || len(f.asked)+len(f.looked) != 0 {
		t.Errorf("protection %s, asked %q, looked up %q", v.Protection, f.asked, f.looked)
	}
}

func TestTheServerOfAFileIsNotInWhatIsKnownOfTheLastTunnel(t *testing.T) {
	for _, p := range registry {
		cfg := oneApp()
		cfg.Provider = p.id
		m, _ := fakeManager(t, cfg)
		m.providers[p.id] = m.providers[ProviderNordVPN]
		m.connect()
		m.wg.Wait()
		if last := m.View().Last; last == nil || (last.Server == "") != (p.sign == signFile || p.sign == signFileLogin) {
			t.Errorf("%s: %+v", p.id, last)
		}
	}
}

func TestTheTokenOfPIAIsForgottenWithItsCredentials(t *testing.T) {
	signedIn := func() (*Manager, *pia) {
		_, p := newFakePIA(t)
		m, _ := fakeManager(t, oneApp())
		m.providers[ProviderPIA] = p
		if err := m.SignIn(context.Background(), ProviderPIA, piaUser); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if p.savedToken(piaUser) == "" {
			t.Fatal("no token")
		}
		return m, p
	}
	m, p := signedIn()
	if err := m.SignOut(); err != nil || p.token != "" {
		t.Errorf("signed out: err %v, token %q", err, p.token)
	}
	m, p = signedIn()
	if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "x"}); err != nil || p.token != "" {
		t.Errorf("another provider: err %v, token %q", err, p.token)
	}
	m.wg.Wait()
}

// keepingProvider keeps the credentials it is asked to check.
type keepingProvider struct {
	fakeProvider
	got *Credentials
}

func (p keepingProvider) Verify(_ context.Context, c Credentials) error { *p.got = c; return nil }

func TestThePasswordIsKeptAsItWasTypedAndCanBeUpdatedWhileSignedIn(t *testing.T) {
	cfg := oneApp()
	cfg.Provider, cfg.Token, cfg.Country = ProviderPIA, "", "FR"
	cfg.Username, cfg.Password = "p1", "old"
	m, net := fakeManager(t, cfg)
	var asked Credentials
	m.providers[ProviderPIA] = keepingProvider{fakeProvider{net}, &asked}
	if err := m.SignIn(context.Background(), ProviderPIA, Credentials{Username: " p1\n", Password: "  new ", Token: "x", Conf: "x"}); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()
	want := Credentials{Username: "p1", Password: "  new "}
	saved, err := loadConfig(m.opts.StateDir)
	if err != nil || saved.Credentials != want || saved.Country != "FR" || saved.Provider != ProviderPIA {
		t.Errorf("saved %+v, %v", saved, err)
	}
	if asked.Username != want.Username || asked.Password != want.Password {
		t.Errorf("checked %+v", asked)
	}
}

func TestTheCredentialsArriveTrimmedAtTheProvider(t *testing.T) {
	for provider, given := range map[string]Credentials{ProviderNordVPN: {Token: "\tabc \n"}, ProviderSurfshark: {Key: "\tabc \n"}} {
		m, net := fakeManager(t, oneApp().withoutCredentials())
		var asked Credentials
		m.providers[provider] = keepingProvider{fakeProvider{net}, &asked}
		if err := m.SignIn(context.Background(), provider, given); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if saved := m.config().Credentials; asked.Token+asked.Key != "abc" || saved.Token+saved.Key != "abc" {
			t.Errorf("%s: checked %+v, saved %+v", provider, asked, saved)
		}
	}
}

func TestAReconnectionToACityTriesEachOfItsAddresses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := oneApp()
		cfg.Provider, cfg.Token, cfg.Key, cfg.Country, cfg.City = ProviderSurfshark, "", surfsharkUser.Key, "FR", "Paris"
		m, net := fakeManager(t, cfg)
		const paris = "fr-par.prod.surfshark.com"
		s := newSurfshark()
		s.list, s.renew = []surfsharkPlace{{code: "FR", host: paris, country: "France", city: "Paris", key: []byte("k")}}, time.Now().Add(time.Hour)
		s.networks = func() (ownNetworks, error) { return nil, nil }
		s.lookup = func(context.Context, string, string) (list []netip.Addr, _ error) {
			for i := range byte(7) {
				list = append(list, netip.AddrFrom4([4]byte{198, 51, 100, i + 1}))
			}
			return list, nil
		}
		m.providers[ProviderSurfshark] = s
		at := func() string { return m.tunnel.Endpoint.Addr().String() }
		round(m)
		first := at()
		if err := m.Reconnect(context.Background()); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if first != "198.51.100.1" || at() != "198.51.100.2" {
			t.Errorf("connected to %s, then to %s", first, at())
		}

		// Silent: three at each attempt, until all have been tried.
		net.change(func() { net.silent = map[string]bool{paris: true} })
		m.failed = nil
		for want := 3; want <= 7; want += 3 {
			round(m)
			if len(m.failed) != want {
				t.Errorf("tried %q, want %d addresses", m.failed, want)
			}
		}
		round(m)
		if len(m.failed) != 7 {
			t.Errorf("tried %q, want all 7", m.failed)
		}
	})
}

func TestTheSentencesNameTheProviderInUse(t *testing.T) {
	cfg := oneApp()
	cfg.Provider = "surfshark"
	limited := &rateLimitError{12 * time.Second}
	for _, c := range []struct{ got, want string }{
		{userMessage(ErrBadCredentials, cfg), "Surfshark refused your token. Update it to connect again."},
		{userMessage(limited, cfg), "Surfshark received too many requests."},
		{userMessage(ErrProviderDown, cfg), "The request to Surfshark failed. Check the internet connection of your NAS."},
		{actionMessage(ErrBadCredentials, cfg), "Surfshark did not accept this token. Check it or create a new one."},
		{actionMessage(limited, cfg), "Surfshark received too many requests. Try again in 12 s."},
		{actionMessage(&rateLimitError{}, cfg), "Surfshark received too many requests. Try again later."},
		{actionMessage(fmt.Errorf("%w: %w", ErrTunnelKept, limited), cfg), "Surfshark received too many requests. Your current connection is kept."},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	m, _ := fakeManager(t, cfg)
	if got := m.countriesMessage(ErrProviderDown); !strings.HasPrefix(got, "Surfshark did not send the list. Check") {
		t.Errorf("countries: %q", got)
	}
	if v := m.View(); v.ProviderName != "Surfshark" || v.Providers != nil || v.Account.TokenEnd != "" {
		t.Errorf("state: %+v, account %+v", v, v.Account)
	}
}

func TestTheStateHasTheChoicesSignedOutAndTheNameSignedIn(t *testing.T) {
	m, _ := fakeManager(t, oneApp().withoutCredentials())
	if v := m.View(); len(v.Providers) == 0 || !slices.Equal(v.Providers, providerChoices(m.providers)) || v.ProviderName != "" {
		t.Errorf("signed out: choices %+v, name %q", v.Providers, v.ProviderName)
	}
	if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"}); err != nil {
		t.Fatal(err)
	}
	if v := m.View(); v.Providers != nil || v.ProviderName != "NordVPN" {
		t.Errorf("signed in: choices %+v, name %q", v.Providers, v.ProviderName)
	}
}

func TestARefusedSignInNamesTheProviderThatWasAsked(t *testing.T) {
	signedOut := oneApp().withoutCredentials()
	other := oneApp()
	other.Provider = ProviderWireGuard
	for name, cfg := range map[string]Config{"signed out": signedOut, "signed in with a file": other} {
		m, _ := fakeManager(t, cfg)
		m.providers[ProviderNordVPN] = refusingProvider{ErrBadCredentials}
		code, body := post(t, managerServer(t, m), "signin", `{"provider":"nordvpn","token":"x"}`)
		if want := `{"error":"NordVPN did not accept this token. Check it or create a new one.","code":"bad_credentials"}`; code != http.StatusBadRequest || strings.TrimSpace(body) != want {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
}

// leavingProvider answers no countries, after the user signed out.
type leavingProvider struct {
	refusingProvider
	leave func() error
}

func (p leavingProvider) Countries(context.Context) ([]Country, error) {
	return nil, errors.Join(ErrProviderDown, p.leave())
}

func TestAListThatFailsAfterASignOutNamesTheProviderThatWasAsked(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	m.providers[ProviderNordVPN] = leavingProvider{leave: m.SignOut}
	resp := request(t, http.MethodGet, managerServer(t, m).URL+"/api/countries", "true")
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"error":"NordVPN did not send the list. Check the internet connection of your NAS, or try again later.","code":"provider_down"}`
	if resp.StatusCode != http.StatusBadGateway || strings.TrimSpace(string(body)) != want || m.config().signedIn() {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
}

func TestAProviderThatDoesNotWorkYetIsRefusedLikeAnUnknownOne(t *testing.T) {
	m, net := fakeManager(t, oneApp().withoutCredentials())
	m.providers = newProviders(http.DefaultClient)
	srv := managerServer(t, m)
	ids := []string{"unknown", ""}
	for _, p := range registry {
		if _, ok := m.providers[p.id]; !ok {
			ids = append(ids, p.id)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("refused: %q", ids)
	}
	for _, id := range ids {
		if err := m.SignIn(context.Background(), id, Credentials{Token: "x", Conf: "x"}); !errors.Is(err, ErrUnknownProvider) {
			t.Errorf("%q: %v", id, err)
		}
		code, body := post(t, srv, "signin", `{"provider":"`+id+`","token":"x","conf":"x"}`)
		if want := `{"error":"This provider is not supported. Choose another one.","code":"bad_request"}`; code != http.StatusBadRequest || strings.TrimSpace(body) != want {
			t.Errorf("%q: %d %s", id, code, body)
		}
	}
	if m.config().signedIn() {
		t.Error("signed in")
	}
	expectCalls(t, "refused", net.take())
}

func TestASavedProviderThatIsNotKnownIsNotTriedAgainAndTheAppsStayBlocked(t *testing.T) {
	cfg := oneApp()
	cfg.Provider = "newer"
	m, net := fakeManager(t, cfg)
	m.connect()
	m.wg.Wait()
	v := m.View()
	if st := v.Status; st.State != StateError || st.Code != "bad_request" || st.Error != "This provider is not supported. Choose another one." || !st.RetryAt.IsZero() {
		t.Errorf("status %+v", st)
	}
	if v.Protection != "blocked" || v.ProviderName != "newer" {
		t.Errorf("protection %s, name %q", v.Protection, v.ProviderName)
	}
	expectCalls(t, "connect", net.take(), blocked, "tunnel down", blocked)
	for _, later := range []time.Duration{0, time.Minute, 24 * time.Hour} {
		if m.tick(time.Now().Add(later), true) {
			t.Errorf("tried again after %s", later)
		}
		expectCalls(t, "check", net.take(), blocked)
	}
	if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"}); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()
	if st := m.View().Status; st.State != StateConnected {
		t.Errorf("after a sign-in: %+v", st)
	}
}

func TestASignInWithAnotherProviderForgetsTheLocation(t *testing.T) {
	cfg := oneApp()
	cfg.Country, cfg.City = "FR", "Paris"
	m, _ := fakeManager(t, cfg)
	m.providers["surfshark"] = m.providers[ProviderNordVPN]
	for _, c := range []struct{ provider, country string }{{ProviderNordVPN, "FR"}, {"surfshark", ""}} {
		if err := m.SignIn(context.Background(), c.provider, Credentials{Token: "new"}); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if v := m.View(); v.Country != c.country || v.Provider != c.provider {
			t.Errorf("%s: %q %q", c.provider, v.Country, v.City)
		}
	}
}
