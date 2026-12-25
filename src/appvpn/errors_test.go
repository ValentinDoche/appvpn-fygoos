package appvpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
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

// designSentence is what an error gives in the window.
type designSentence struct {
	err        error
	cfg        Config
	code, text string
}

const designRules = "The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center."

// checkSentences wants each error to have its code and its sentence, and the
// sentence to be in design/COPY.md, where a value is in braces. nord is how the
// design writes NordVPN there.
func checkSentences(t *testing.T, where, nord string, list []designSentence, message func(error, Config) string) {
	t.Helper()
	design, err := os.ReadFile("../../design/COPY.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if got := message(c.err, c.cfg); got != c.text || errorCode(c.err) != c.code {
			t.Errorf("%s, %v: %q %q, want %q %q", where, c.err, errorCode(c.err), got, c.code, c.text)
		}
		written := strings.NewReplacer("12 s.", "{duration}.", `"client.key"`, `"{file}"`, `"port"`, `"{option}"`, `("up")`, `("{option}")`,
			`("http-proxy-user-pass")`, `("{option}")`, `("management")`, `("{option}")`, `("secret")`, `("{option}")`, `("push")`, `("{option}")`, "Your change is saved. "+designRules, designRules, "NordVPN", nord,
			"as Private Internet Access's VPN", "as Surfshark's VPN").Replace(c.text)
		if errors.Is(c.err, ErrTunnelKept) {
			_, written, _ = strings.Cut(written, ". ")
		}
		if !strings.Contains(string(design), "| "+written) && !strings.Contains(string(design), ": "+written) {
			t.Errorf("%s: not in COPY.md: %q", where, written)
		}
	}
}

func TestEverySentenceIsTheOneOfTheDesign(t *testing.T) {
	type sentence = designSentence
	const rules = designRules
	nord, abroad, file, login, key, ovpn := oneApp(), oneApp(), oneApp(), oneApp(), oneApp(), oneApp()
	abroad.Country, file.Provider, login.Provider, key.Provider, ovpn.Provider = "FR", ProviderWireGuard, ProviderPIA, ProviderSurfshark, ProviderExpress
	limited := &rateLimitError{12 * time.Second}
	check := func(where string, list []sentence, message func(error, Config) string) {
		t.Helper()
		checkSentences(t, where, "NordVPN", list, message)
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
