package appvpn

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

// defaultQBittorrent is where its web interface usually is.
const defaultQBittorrent = "127.0.0.1:8080"

const (
	qbtTimeout = 5 * time.Second // for each request
	qbtMaxBody = 1 << 20         // its settings are some 10 KB

	qbtRetry = 30 * time.Second // until it has the port
	qbtCheck = time.Minute      // once it has it
)

// What came out of the last try, in View.
const (
	qbtOff         = "off"
	qbtWaiting     = "waiting" // no port to give
	qbtSetting     = "setting"
	qbtSet         = "set"
	qbtNoAnswer    = "no_answer"
	qbtLoginNeeded = "login_needed"
	qbtOther       = "not_qbittorrent"
	qbtNotChosen   = "not_chosen" // the program there does not belong to a chosen app
)

var (
	errAddressForm = errors.New("not an IPv4 address with a port")
	errAddressAway = errors.New("not an address of the NAS")
)

// parseQBittorrentAddress accepts what a browser shows, but for a name: nothing is
// looked up.
func parseQBittorrentAddress(text string) (netip.AddrPort, error) {
	text = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(text), "http://"), "/")
	addr, err := netip.ParseAddrPort(text)
	if err != nil || !addr.Addr().Is4() || addr.Port() == 0 {
		return netip.AddrPort{}, errAddressForm
	}
	return addr, nil
}

// ownAddress reports whether the kernel keeps on the NAS what is sent to a.
func (n ownNetworks) ownAddress(a netip.Addr) bool { return a.IsLoopback() || n.has(a) }

// errQBT ends a try with this state.
type errQBT string

func (e errQBT) Error() string { return "qBittorrent: " + string(e) }

// qbtClient speaks to the web interface of qBittorrent on the NAS, without a
// login. ready is asked before each request: it tells whether the program that
// listens there may get it. An answer is never logged nor shown: the settings of
// qBittorrent hold passwords.
type qbtClient struct {
	addr  netip.AddrPort
	ready func() error
}

// setPort gives the port to qBittorrent, only when it has another one. It also
// turns off its request to the home router for the same port (UPnP).
func (q qbtClient) setPort(ctx context.Context, port uint16) string {
	for try := 0; ; try++ {
		have, err := q.settings(ctx)
		if err == nil && have == (qbtSettings{port, false}) {
			return qbtSet
		}
		if err == nil && try == 0 {
			err = q.change(ctx, qbtSettings{port, false})
			if err == nil {
				continue // read it back
			}
		}
		if state := errQBT(""); errors.As(err, &state) {
			return string(state)
		}
		return qbtSetting // accepted, and not there yet
	}
}

// qbtSettings are the only ones that App VPN reads and writes.
type qbtSettings struct {
	ListenPort uint16 `json:"listen_port"`
	UPnP       bool   `json:"upnp"`
}

func (q qbtClient) settings(ctx context.Context) (qbtSettings, error) {
	body, err := q.request(ctx, http.MethodGet, "/api/v2/app/preferences", nil)
	if err != nil {
		return qbtSettings{}, err
	}
	var got struct {
		ListenPort *int  `json:"listen_port"`
		UPnP       *bool `json:"upnp"`
	}
	if json.Unmarshal(body, &got) != nil || got.ListenPort == nil || got.UPnP == nil || *got.ListenPort < 0 || *got.ListenPort > 65535 {
		return qbtSettings{}, errQBT(qbtOther)
	}
	return qbtSettings{uint16(*got.ListenPort), *got.UPnP}, nil
}

func (q qbtClient) change(ctx context.Context, s qbtSettings) error {
	text, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = q.request(ctx, http.MethodPost, "/api/v2/app/setPreferences", url.Values{"json": {string(text)}})
	return err
}

func (q qbtClient) request(ctx context.Context, method, path string, form url.Values) ([]byte, error) {
	if err := q.ready(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, qbtTimeout)
	defer cancel()
	origin := "http://" + q.addr.String()
	req, err := http.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	// As its own page does: it refuses the changes that come from another one.
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", origin+"/")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := q.client().Do(req)
	if err != nil {
		return nil, errQBT(qbtNoAnswer)
	}
	defer resp.Body.Close()
	switch code := resp.StatusCode; {
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return nil, errQBT(qbtLoginNeeded)
	case code >= 500: // a proxy in front of it says that it is stopped
		return nil, errQBT(qbtNoAnswer)
	case code != http.StatusOK && code != http.StatusNoContent:
		return nil, errQBT(qbtOther)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, qbtMaxBody+1))
	if err != nil {
		return nil, errQBT(qbtNoAnswer)
	}
	if len(body) > qbtMaxBody {
		return nil, errQBT(qbtOther)
	}
	return body, nil
}

// client opens its sockets from the address that it asks: the kernel refuses that
// when the NAS does not have it any more, so nothing ever leaves the NAS.
func (q qbtClient) client() *http.Client {
	dialer := &net.Dialer{LocalAddr: net.TCPAddrFromAddrPort(netip.AddrPortFrom(q.addr.Addr(), 0))}
	return directClientBy(dialer, nil, "", q.addr)
}

// mayAsk is ready for the programs that listen now: each one that could answer
// at this address must belong to a chosen app.
func mayAsk(list []listener, addr netip.AddrPort, chosen []int) error {
	found := false
	for _, l := range list {
		if l.proto != "tcp" || !l.receives(addr) {
			continue
		}
		if found = true; !slices.Contains(chosen, l.uid) {
			return errQBT(qbtNotChosen)
		}
	}
	if !found {
		return errQBT(qbtNoAnswer)
	}
	return nil
}
