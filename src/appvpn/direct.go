package appvpn

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"sync"
	"time"
)

// What the providers with their own list of servers share: requests that nothing
// may redirect, and the choice of the nearest server.

const (
	latencyTimeout = time.Second // for all the servers
	maxProbes      = 100         // at once

	// virtualMark ends the name of a virtual location: its servers are somewhere
	// else.
	virtualMark = " (virtual)"
)

// serverName is the name of a machine: it goes into a URL and the log.
var serverName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?){0,9}$`)

// directClient has no proxy and follows no redirect: a password or a token would
// go to another host. roots nil: the CAs of the system. With an address, it
// connects there and expects the certificate of name.
func directClient(roots *x509.CertPool, name string, addr netip.AddrPort) *http.Client {
	return directClientBy(new(net.Dialer), roots, name, addr)
}

// directClientBy is directClient with the sockets of this dialer.
func directClientBy(dialer *net.Dialer, roots *x509.CertPool, name string, addr netip.AddrPort) *http.Client {
	tr := &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: roots, ServerName: name, MinVersion: tls.VersionTLS12},
		DisableKeepAlives: true,
	}
	if addr.IsValid() {
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", addr.String())
		}
	}
	return &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// fetch sends the request and returns the status and the body, cut at limit.
// Its errors have a fixed text: one of the HTTP client quotes the URL. now is
// read once the answer is there, for the date of a Retry-After.
func fetch(client *http.Client, req *http.Request, limit int64, now func() time.Time) (*http.Response, []byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("no answer: %w", ErrProviderDown)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, nil, &rateLimitError{parseRetryAfter(resp.Header.Get("Retry-After"), now())}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, nil, fmt.Errorf("incomplete answer: %w", ErrProviderDown)
	}
	return resp, body, nil
}

// latencyFunc is connectTime, but for the tests.
type latencyFunc func(context.Context, netip.AddrPort) (time.Duration, error)

// connectTime is how long a TCP connection takes.
func connectTime(ctx context.Context, addr netip.AddrPort) (time.Duration, error) {
	start := time.Now()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp4", addr.String())
	if err != nil {
		return 0, err
	}
	conn.Close()
	return time.Since(start), nil
}

// nearest sorts the places by the time their server, at this address, takes to
// accept a connection. Those that do not answer in time go last, in the order
// they had, never left out.
func nearest[T any](ctx context.Context, places []T, address func(T) netip.AddrPort, latency latencyFunc) []T {
	if len(places) < 2 {
		return places
	}
	ctx, cancel := context.WithTimeout(ctx, latencyTimeout)
	defer cancel()
	type timed struct {
		place T
		took  time.Duration
	}
	list := make([]timed, len(places))
	eachAtOnce(places, maxProbes, func(i int, place T) {
		took, err := latency(ctx, address(place))
		if err != nil {
			took = time.Hour
		}
		list[i] = timed{place, took}
	})
	slices.SortStableFunc(list, func(a, b timed) int { return cmp.Compare(a.took, b.took) })
	res := make([]T, len(list))
	for i, t := range list {
		res[i] = t.place
	}
	return res
}

// eachAtOnce calls do for each item, at most limit at once, and waits for all.
func eachAtOnce[T any](items []T, limit int, do func(i int, item T)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, limit)
	for i, item := range items {
		wg.Go(func() {
			slots <- struct{}{} // never for long: do ends with its own context
			defer func() { <-slots }()
			do(i, item)
		})
	}
	wg.Wait()
}
