package appvpn

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

func TestNetnsSurfsharkConnectsWithTheKeyAndBlocksTheAppsWhenItIsNotKnown(t *testing.T) {
	l := newLab(t)
	b64 := base64.StdEncoding.EncodeToString
	tc := l.wireGuardAtHome(surfsharkPort)
	dns := surfsharkDNS[0]
	l.sh(fmt.Sprintf("nsenter -t %d -n sh -ec 'ip route add %s dev %[3]s; ip addr add %[4]s/32 dev %[3]s'", l.provider, surfsharkAddress, wgServerIf, dns))
	l.sh(fmt.Sprintf("nsenter -t %d -n ip addr add %s/32 dev lo", l.home, dns)) // reached by the home connection otherwise

	f, s := newFakeSurfshark(t)
	s.networks = readOwnNetworks
	place := surfsharkCity("France", "FR", "Paris", "fr-par.prod", 1)
	place["pubKey"] = b64(tc.PeerKey)
	f.places = []map[string]any{place}
	f.names["fr-par.prod.surfshark.com"] = []netip.Addr{netip.MustParseAddr("192.168.1.1"), tc.Endpoint.Addr()}

	cfg := oneApp()
	cfg.Provider, cfg.Token, cfg.Key = ProviderSurfshark, "", b64(tc.PrivateKey)
	m, _ := fakeManager(t, cfg)
	m.net = newKernel()
	locked(m, func() { m.providers[ProviderSurfshark] = s })
	expect := func(when, web string) {
		t.Helper()
		l.expect(when, appUID, "tcp4", "1.1.1.1:80", web)
		l.expect(when, appUID, "udp4", "192.168.1.1:53", web)
		l.expect(when, appUID, "udp4", dns+":53", web)
		l.expect(when, otherUID, "tcp4", "1.1.1.1:80", "home")
	}
	m.mu.Lock()
	err := m.applyRulesLocked()
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	expect("before the connection", "blocked")
	home := func(when string) { // not while the leaks are watched, which counts these packets
		t.Helper()
		l.expect(when, appUID, "tcp4", "192.168.1.1:80", "home")
	}
	home("before the connection")
	w := l.watchLeaks()
	w.expectNone("connection", w.during(func() {
		m.connect()
		m.wg.Wait()
		expectState(t, "connected", m, StateConnected)
		expect("connected", "tunnel")
	}))
	if st := m.View().Status; st.City != "Paris" || st.DNS != dns || st.Server != "fr-par.prod.surfshark.com" {
		t.Errorf("status %+v", st)
	}

	// A key that the server does not know: silence, and nothing else.
	other, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(key []byte) {
		t.Helper()
		if err := m.SignIn(context.Background(), ProviderSurfshark, Credentials{Key: b64(key)}); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
	}
	w.expectNone("unknown key", w.during(func() {
		signIn(other.Bytes())
		expectState(t, "unknown key", m, StateError)
		expect("unknown key", "blocked")
	}))
	if st := m.View().Status; st.Code != "no_handshake" || !strings.Contains(st.Error, "your private key may be wrong or deleted") {
		t.Errorf("unknown key: %+v", st)
	}
	w.expectNone("key updated", w.during(func() {
		signIn(tc.PrivateKey)
		expectState(t, "key updated", m, StateConnected)
		expect("key updated", "tunnel")
	}))
	w.stop()
	text := m.Diagnostics(output)
	for _, secret := range []string{b64(tc.PrivateKey), b64(other.Bytes()), surfsharkDomain, vpnServer} {
		if strings.Contains(text, secret) {
			t.Errorf("%s in the diagnostics:\n%s", secret, text)
		}
	}
	m.Stop()
	expect("stopped", "blocked")
	home("stopped")
}
