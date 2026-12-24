package appvpn

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func anyPort(uint16) bool { return true }

// askPIAPort asks for a port on the server paris1, as when its tunnel is up.
func askPIAPort(p *pia, claim portClaim, usable func(uint16) bool) (forwardedPort, portClaim, error) {
	tc := TunnelConfig{Server: "paris1", PortVia: netip.MustParseAddr("127.0.0.1")}
	return p.forwardPort(context.Background(), piaUser, tc, claim, new(net.Dialer), usable)
}

// piaPort is askPIAPort for a request that must work.
func piaPort(t *testing.T, p *pia, claim portClaim) (uint16, portClaim) {
	t.Helper()
	got, claim, err := askPIAPort(p, claim, anyPort)
	if err != nil || got.Renew != 10*time.Minute {
		t.Fatalf("%+v, %v", got, err)
	}
	return got.Port, claim
}

func TestPIASendsThePayloadAndTheSignatureBackByteForByte(t *testing.T) {
	f, p := newFakePIA(t)
	f.forward = []uint16{47047, 50000}
	port, claim := piaPort(t, p, portClaim{})
	if text, _ := base64.StdEncoding.DecodeString(claim.Payload); port != 47047 || !strings.Contains(string(text), piaPortEnd) {
		t.Errorf("port %d, payload %s", port, text)
	}
	again, same := piaPort(t, p, claim) // the fake checks the signature of the text
	if again != port || same != claim || f.granted != 1 || !slices.Equal(f.bound, []string{claim.Payload, claim.Payload}) {
		t.Errorf("then port %d, %d signatures, %d bound, same claim %v", again, f.granted, len(f.bound), same == claim)
	}
}

func TestPIAAsksForANewPortOnlyWhenTheOldOneIsRefusedOrOver(t *testing.T) {
	old := func(end string) portClaim {
		payload := base64.StdEncoding.EncodeToString([]byte(`{"token":"canary","port":40000,"expires_at":"` + end + `"}`))
		return portClaim{payload, signPort(payload)}
	}
	refuse := func(code int, body string) func(old portClaim) func(url.Values) (int, string) {
		return func(old portClaim) func(url.Values) (int, string) {
			return func(q url.Values) (int, string) {
				if q.Get("payload") == old.Payload {
					return code, body
				}
				return 200, `{"status":"OK"}`
			}
		}
	}
	const future, past = "2099-01-01T00:00:00Z", "2020-01-01T00:00:00Z"
	for name, c := range map[string]struct {
		end    string
		answer func(portClaim) func(url.Values) (int, string)
		port   uint16 // 0: none, and the claim is kept
		class  error
	}{
		"accepted":                       {future, refuse(200, `{"status":"OK"}`), 40000, nil},
		"over for our clock, not for it": {past, refuse(200, `{"status":"OK"}`), 40000, nil},
		"bad signature":                  {future, refuse(401, ""), 47047, nil},
		"busy":                           {future, refuse(409, ""), 47047, nil},
		"refused in the answer":          {future, refuse(200, `{"status":"ERROR","message":"no"}`), 47047, nil},
		"over":                           {past, refuse(500, ""), 47047, nil},
		"server in trouble":              {future, refuse(500, ""), 0, ErrProviderDown},
		"not the expected answer":        {future, refuse(200, "<html>"), 0, ErrProviderDown},
		"too many requests":              {future, refuse(429, ""), 0, ErrRateLimited},
		"no end, server in trouble":      {"", refuse(500, ""), 0, ErrProviderDown},
	} {
		t.Run(name, func(t *testing.T) {
			f, p := newFakePIA(t)
			f.forward = []uint16{47047}
			claim := old(c.end)
			f.bind = c.answer(claim)
			got, kept, err := askPIAPort(p, claim, anyPort)
			expectNoPIASecret(t, err)
			if got.Port != c.port || !errors.Is(err, c.class) {
				t.Errorf("port %d, %v; want %d, %v", got.Port, err, c.port, c.class)
			}
			if wantOld := c.port != 47047; (kept == claim) != wantOld || kept == (portClaim{}) {
				t.Errorf("old claim kept: %v", kept == claim)
			}
		})
	}
	t.Run("not one of PIA", func(t *testing.T) {
		f, p := newFakePIA(t)
		f.forward = []uint16{47047}
		for _, payload := range []string{"", "%", "bm90IEpTT04=", base64.StdEncoding.EncodeToString([]byte(`{"port":0}`))} {
			if port, _ := piaPort(t, p, portClaim{payload, "x"}); port != 47047 {
				t.Errorf("%q: port %d", payload, port)
			}
		}
		if len(f.bound) != 4 {
			t.Errorf("%d bound: an unreadable one was sent", len(f.bound))
		}
	})
}

func TestPIAAsksForAFewPortsUntilOneIsUsable(t *testing.T) {
	for name, c := range map[string]struct {
		ports []uint16
		want  uint16
		class error
		asked int
	}{
		"of the system, then taken": {[]uint16{1023, 5000, 47047}, 47047, nil, 3},
		"first free one":            {[]uint16{1024}, 1024, nil, 1},
		"all taken":                 {[]uint16{5000}, 0, errPortUnusable, 3},
	} {
		f, p := newFakePIA(t)
		f.forward = c.ports
		got, claim, err := askPIAPort(p, portClaim{}, func(port uint16) bool { return port != 5000 })
		if got.Port != c.want || !errors.Is(err, c.class) || f.granted != c.asked || (claim == portClaim{}) != (c.want == 0) {
			t.Errorf("%s: port %d, %v, asked %d times", name, got.Port, err, f.granted)
		}
		if want := min(int(c.want), 1); len(f.bound) != want {
			t.Errorf("%s: %d bound", name, len(f.bound))
		}
	}
}

func TestPIAStopsAfterThreeRefusedPortsAndTriesTheSameOneAgainAfterASilence(t *testing.T) {
	f, p := newFakePIA(t)
	f.forward = []uint16{47047, 47048}
	code := 401
	f.bind = func(url.Values) (int, string) { return code, "" }
	if _, claim, err := askPIAPort(p, portClaim{}, anyPort); !errors.Is(err, errPortRefused) || f.granted != 3 || claim != (portClaim{}) {
		t.Errorf("refused: %v, asked %d times, claim %v", err, f.granted, claim != portClaim{})
	}
	f.change(func() { code, f.granted = 503, 0 })
	_, claim, err := askPIAPort(p, portClaim{}, anyPort)
	if !errors.Is(err, ErrProviderDown) || f.granted != 1 {
		t.Errorf("no answer: %v, asked %d times", err, f.granted)
	}
	f.change(func() { f.bind = nil })
	if port, same := piaPort(t, p, claim); port != 47047 || same != claim || f.granted != 1 {
		t.Errorf("then port %d, asked %d times", port, f.granted)
	}
}

func TestPIARenewsARefusedTokenOnceForAPort(t *testing.T) {
	f, p := newFakePIA(t)
	f.forward = []uint16{47047}
	if err := p.Verify(context.Background(), piaUser); err != nil {
		t.Fatal(err)
	}
	f.change(func() { f.tokens = 7 }) // the token is not good any more
	if port, _ := piaPort(t, p, portClaim{}); port != 47047 || f.count("/token") != 2 {
		t.Errorf("port %d, %d tokens", port, f.count("/token"))
	}
	f.change(func() { f.forward = nil })
	_, _, err := askPIAPort(p, portClaim{}, anyPort) // refused twice: with the token kept, then a new one
	expectNoPIASecret(t, err)
	if !errors.Is(err, errPortRefused) || f.count("/token") != 3 {
		t.Errorf("%v, %d tokens", err, f.count("/token"))
	}
	f.change(func() { f.token = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) } })
	p.dropToken(fmt.Sprintf("%s%d", piaToken, f.tokens))
	if _, _, err := askPIAPort(p, portClaim{}, anyPort); !errors.Is(err, errLoginRefused) {
		t.Errorf("refused password: %v", err)
	}
}

func TestPIAGivesThePortSecretsOnlyToAServerWithItsCertificate(t *testing.T) {
	for _, bad := range []string{"ca", "name", "date", "dead"} {
		f, p := newFakePIA(t)
		f.forward = []uint16{47047}
		if err := p.Verify(context.Background(), piaUser); err != nil {
			t.Fatal(err)
		}
		f.bad["paris1"] = bad
		payload := base64.StdEncoding.EncodeToString([]byte(`{"token":"canary","port":40000}`))
		for _, claim := range []portClaim{{}, {payload, "canary"}} {
			_, kept, err := askPIAPort(p, claim, anyPort)
			expectNoPIASecret(t, err)
			if !errors.Is(err, ErrProviderDown) || kept != claim {
				t.Errorf("%s: %v", bad, err)
			}
		}
		if n := f.count("/getSignature") + f.count("/bindPort"); n != 0 {
			t.Errorf("%s: %d requests", bad, n)
		}
	}
}

func TestPIAFollowsNoRedirectForAPort(t *testing.T) {
	f, p := newFakePIA(t)
	f.forward = []uint16{47047}
	f.bind = func(url.Values) (int, string) { return http.StatusFound, "" }
	if _, _, err := askPIAPort(p, portClaim{}, anyPort); !errors.Is(err, ErrProviderDown) || f.count("/bindPort") != 1 {
		t.Errorf("%v, %d requests", err, f.count("/bindPort"))
	}
}

func TestPIAStopsAskingForAPortWhenCancelled(t *testing.T) {
	f, p := newFakePIA(t)
	f.forward = []uint16{47047}
	f.bad["paris1"] = "silent"
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	payload := base64.StdEncoding.EncodeToString([]byte(`{"token":"canary","port":40000,"expires_at":"2020-01-01T00:00:00Z"}`))
	start := time.Now()
	_, kept, err := p.forwardPort(ctx, piaUser, TunnelConfig{Server: "paris1", PortVia: netip.MustParseAddr("127.0.0.1")},
		portClaim{payload, "x"}, new(net.Dialer), anyPort)
	if !errors.Is(err, ErrProviderDown) || kept.Payload != payload || time.Since(start) > 3*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

func TestPIAAsksTheGatewayOfTheTunnelWhenItIsUsable(t *testing.T) {
	for name, c := range map[string]struct {
		vip     string
		forward bool
		want    string
	}{
		"its own address":             {`"10.10.0.1"`, true, "10.10.0.1"},
		"none":                        {`""`, true, "127.0.0.1"},
		"not an address":              {`"x"`, true, "127.0.0.1"},
		"IPv6":                        {`"2001:db8::1"`, true, "127.0.0.1"},
		"loopback":                    {`"127.0.0.9"`, true, "127.0.0.1"},
		"the NAS":                     {`"192.168.1.2"`, true, "127.0.0.1"},
		"ours in the tunnel":          {`"10.10.0.5"`, true, "127.0.0.1"},
		"a region that forwards none": {`"10.10.0.1"`, false, "invalid IP"},
	} {
		f, p := newFakePIA(t)
		f.regions[0]["port_forward"] = c.forward
		f.addKey = func(piaRequest) (int, string) { return 200, strings.Replace(piaAccepted, `"10.10.0.1"`, c.vip, 1) }
		if got := piaTunnels(t, p, Location{})[0].PortVia.String(); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestPIAChoosesTheServersThatForwardAPort(t *testing.T) {
	f, p := newFakePIA(t)
	place := func(name, code string, geo, forward bool, server string) map[string]any {
		m := piaPlace(name, code, geo, server)
		m["port_forward"] = forward
		return m
	}
	f.regions = []map[string]any{place("US Chicago", "US", false, false, "us"), place("CA Toronto", "CA", false, false, "ca1"),
		place("CA Montreal", "CA", false, true, "ca2"), place("Algeria", "DZ", true, true, "dz"), place("France", "FR", false, true, "fr")}
	for _, c := range []struct {
		loc  Location
		want string
	}{
		{Location{}, "ca1 ca2 fr us"},
		{Location{ForwardsPort: true}, "ca2 fr"},
		{Location{Country: "CA"}, "ca1 ca2"},
		{Location{Country: "CA", ForwardsPort: true}, "ca2"},
		{Location{Country: "CA", City: "Toronto", ForwardsPort: true}, "ca1"},
		{Location{Country: "US", ForwardsPort: true}, "us"},
	} {
		list, err := p.servers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range list.at(c.loc) {
			got = append(got, r.Servers.WG[0].CN)
		}
		slices.Sort(got)
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%+v: %s, want %s", c.loc, s, c.want)
		}
	}
	countries, err := p.Countries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var without []string
	for _, c := range countries {
		if c.NoPort {
			without = append(without, c.Code)
		}
		for _, city := range c.Cities {
			if city.NoPort {
				without = append(without, city.Name)
			}
		}
	}
	if want := []string{"Toronto", "US", "Chicago"}; !slices.Equal(without, want) {
		t.Errorf("without a port: %v, want %v", without, want)
	}
	one := &piaList{regions: []piaRegion{{Name: "US Chicago", Country: "US"}}}
	if len(one.at(Location{ForwardsPort: true})) != 1 {
		t.Error("no server when none forwards a port")
	}
}
