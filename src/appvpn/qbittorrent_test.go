package appvpn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeQBittorrent plays the web interface, with the checks of the real one.
type fakeQBittorrent struct {
	*httptest.Server
	mu     sync.Mutex
	port   int
	upnp   bool
	stuck  bool             // says yes and changes nothing
	answer http.HandlerFunc // nil: as qBittorrent
	asked  []string
}

const qbtPassword = "canary-mail-password"

func (f *fakeQBittorrent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	f.asked = append(f.asked, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(body)))
	if f.answer != nil {
		f.answer(w, r)
		return
	}
	origin := "http://" + r.Host
	if r.Host != f.Listener.Addr().String() || r.Header.Get("Origin") != origin || !strings.HasPrefix(r.Header.Get("Referer"), origin+"/") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/v2/app/preferences":
		fmt.Fprintf(w, `{"mail_notification_password":"%s","listen_port":%d,"random_port":false,"upnp":%v}`, qbtPassword, f.port, f.upnp)
	case "POST /api/v2/app/setPreferences":
		form := string(body)
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || form != "json=%7B%22listen_port%22%3A47047%2C%22upnp%22%3Afalse%7D" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !f.stuck {
			f.port, f.upnp = 47047, false
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newFakeQBittorrent(t *testing.T) *fakeQBittorrent {
	t.Helper()
	f := &fakeQBittorrent{port: 6881, upnp: true}
	f.Server = httptest.NewServer(f)
	t.Cleanup(f.Close)
	return f
}

func (f *fakeQBittorrent) addr() netip.AddrPort {
	return netip.MustParseAddrPort(f.Listener.Addr().String())
}

func (f *fakeQBittorrent) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	asked := f.asked
	f.asked = nil
	return asked
}

func (f *fakeQBittorrent) client() qbtClient { return qbtClient{f.addr(), func() error { return nil }} }

const (
	qbtRead  = "GET /api/v2/app/preferences"
	qbtWrite = "POST /api/v2/app/setPreferences json=%7B%22listen_port%22%3A47047%2C%22upnp%22%3Afalse%7D"
)

func TestThePortIsWrittenInQBittorrentOnlyWhenItDiffers(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://192.0.2.1:9")
	f := newFakeQBittorrent(t)
	set := func(when, want string, requests ...string) {
		t.Helper()
		if got := f.client().setPort(context.Background(), 47047); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
		if got := f.take(); !slices.Equal(got, requests) {
			t.Errorf("%s: asked %q", when, got)
		}
	}
	set("another port", qbtSet, qbtRead, qbtWrite, qbtRead)
	set("the same", qbtSet, qbtRead)
	f.upnp = true
	set("UPnP turned on again", qbtSet, qbtRead, qbtWrite, qbtRead)
	f.port, f.stuck = 1, true
	set("a change that it ignores", qbtSetting, qbtRead, qbtWrite, qbtRead)
}

func TestWhatIsNotAnOpenQBittorrentIsTold(t *testing.T) {
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	text := func(s string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, s) }
	}
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		want   string
	}{
		"401":                 {status(401), qbtLoginNeeded},
		"403":                 {status(403), qbtLoginNeeded},
		"redirect":            {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) }, qbtOther},
		"404":                 {status(404), qbtOther},
		"stopped, by a proxy": {status(502), qbtNoAnswer},
		"a page":              {text("<html>"), qbtOther},
		"no port":             {text(`{"upnp":true}`), qbtOther},
		"no UPnP":             {text(`{"listen_port":1}`), qbtOther},
		"a port as a text":    {text(`{"listen_port":"1","upnp":true}`), qbtOther},
		"a port too high":     {text(`{"listen_port":65536,"upnp":true}`), qbtOther},
		"too long":            {text(`{"listen_port":47047,"upnp":false}` + strings.Repeat(" ", qbtMaxBody)), qbtOther},
		"cut": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "99")
			io.WriteString(w, "{")
		}, qbtNoAnswer},
	} {
		f := newFakeQBittorrent(t)
		f.answer = c.answer
		if got := f.client().setPort(context.Background(), 47047); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
		if got := f.take(); !slices.Equal(got, []string{qbtRead}) { // no login, nothing written, nothing followed
			t.Errorf("%s: asked %q", name, got)
		}
	}
}

func TestAQBittorrentThatStartsLateGetsThePort(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort(l.Addr().String())
	l.Close()
	q := qbtClient{addr, func() error { return nil }}
	if got := q.setPort(context.Background(), 47047); got != qbtNoAnswer {
		t.Errorf("stopped: %s", got)
	}
	f := &fakeQBittorrent{port: 6881}
	f.Server = httptest.NewUnstartedServer(f)
	f.Listener.Close()
	if f.Listener, err = net.Listen("tcp4", addr.String()); err != nil {
		t.Skip(err) // taken meanwhile
	}
	f.Start()
	defer f.Close()
	if got := q.setPort(context.Background(), 47047); got != qbtSet {
		t.Errorf("started: %s", got)
	}
}

func TestASilentQBittorrentIsNotWaitedForLong(t *testing.T) {
	f := newFakeQBittorrent(t)
	release := make(chan struct{})
	defer close(release)
	f.answer = func(http.ResponseWriter, *http.Request) { <-release }
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if got := f.client().setPort(ctx, 47047); got != qbtNoAnswer {
		t.Error(got)
	}
	if qbtTimeout > 10*time.Second {
		t.Error("a sample would wait")
	}
}

func TestNothingIsSentToAProgramThatIsNotAChosenApp(t *testing.T) {
	f := newFakeQBittorrent(t)
	at := f.addr().String()
	port := fmt.Sprint(f.addr().Port())
	for name, c := range map[string]struct{ sockets, want string }{
		"nobody":                     {"", qbtNoAnswer},
		"another program":            {"tcp/" + at + "/other", qbtNotChosen},
		"another one too":            {"tcp/" + at + "/app tcp/0.0.0.0:" + port + "/root", qbtNotChosen},
		"the app on another address": {"tcp/192.168.1.2:" + port + "/app", qbtNoAnswer},
		"the app with UDP":           {"udp/" + at + "/app", qbtNoAnswer},
	} {
		list := listenersOf(t, c.sockets)
		q := qbtClient{f.addr(), func() error { return mayAsk(list, f.addr(), []int{21001}) }}
		if got := q.setPort(context.Background(), 47047); got != c.want || len(f.take()) != 0 {
			t.Errorf("%s: %s, want %s and no request", name, got, c.want)
		}
	}
	// Asked again before the change: another program may have replaced it.
	list := listenersOf(t, "tcp/"+at+"/app")
	q := qbtClient{f.addr(), func() error {
		err := mayAsk(list, f.addr(), []int{21001})
		list = listenersOf(t, "tcp/"+at+"/other")
		return err
	}}
	if got := q.setPort(context.Background(), 47047); got != qbtNotChosen || !slices.Equal(f.take(), []string{qbtRead}) {
		t.Errorf("replaced: %s", got)
	}
}

func TestARequestNeverLeavesTheNAS(t *testing.T) {
	q := qbtClient{netip.MustParseAddrPort("192.0.2.1:8080"), func() error { return nil }} // not ours
	start := time.Now()
	_, err := q.client().Get("http://192.0.2.1:8080/")
	if op := (*net.OpError)(nil); !errors.As(err, &op) || time.Since(start) > 2*time.Second || !strings.Contains(err.Error(), "bind") {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

func TestTheAddressOfQBittorrentIsAnIPv4AddressOfTheNASWithItsPort(t *testing.T) {
	for text, want := range map[string]string{
		"127.0.0.1:8080": "127.0.0.1:8080", " http://127.0.0.1:48080/ ": "127.0.0.1:48080", "192.168.1.2:80": "192.168.1.2:80",
		"": "", "127.0.0.1": "", "127.0.0.1:0": "", "127.0.0.1:65536": "", "localhost:8080": "", "nas.local:8080": "", "[::1]:8080": "",
		"[::ffff:127.0.0.1]:8080": "", "https://127.0.0.1:8080": "", "127.0.0.1:8080/api": "", "user@127.0.0.1:8080": "", "127.1:8080": "",
	} {
		got, err := parseQBittorrentAddress(text)
		if want == "" && !errors.Is(err, errAddressForm) || want != "" && (err != nil || got.String() != want) {
			t.Errorf("%q: %v, %v", text, got, err)
		}
	}
	for addr, want := range map[string]bool{"127.0.0.1": true, "127.0.0.53": true, "192.168.1.2": true, "192.168.1.1": false, "0.0.0.0": false, "10.5.0.2": false} {
		if got := piaHome.ownAddress(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %v", addr, got)
		}
	}
}
