package appvpn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"
)

// Port forwarding of PIA: the server gives a payload (the port, its end and the
// token of the account) and its signature, then opens the port for the tunnel that
// sends both back. They work on every server, about two months. The signature is
// that of the text received: it is never written again.
//
// All three are in the URL of a request: an error of the HTTP client quotes it.
const (
	piaPortPort    = 19999
	piaPortTimeout = 10 * time.Second // for each request
	piaPortRenew   = 10 * time.Minute // a server forgets a port after 15
	piaPortTries   = 3                // new ports asked in a row: each one is reserved
	minPort        = 1024             // below are the services of the system
)

// claimedPort reads the payload.
func claimedPort(payload string) (port uint16, end time.Time, err error) {
	text, err := base64.StdEncoding.DecodeString(payload)
	var got struct {
		Port uint16 `json:"port"`
		End  string `json:"expires_at"`
	}
	if err != nil || json.Unmarshal(text, &got) != nil || got.Port == 0 {
		return 0, time.Time{}, errors.New("unreadable") // the decoder's error may quote it
	}
	end, _ = time.Parse(time.RFC3339Nano, got.End) // only a help, see forwardPort
	return got.Port, end, nil
}

// payloadToken is the token of the account in a payload, "" when there is none.
func payloadToken(payload string) string {
	var got struct {
		Token string `json:"token"`
	}
	text, _ := base64.StdEncoding.DecodeString(payload)
	json.Unmarshal(text, &got) //nolint:errcheck // nothing to hide then
	return got.Token
}

func (p *pia) forwardPort(ctx context.Context, c Credentials, tc TunnelConfig, claim portClaim, dialer *net.Dialer, usable func(uint16) bool) (forwardedPort, portClaim, error) {
	ask := func(path string, query url.Values) ([]byte, error) {
		return p.askPort(ctx, dialer, tc, path, query)
	}
	bind := func(claim portClaim) error {
		_, err := ask("/bindPort", url.Values{"payload": {claim.Payload}, "signature": {claim.Signature}})
		return err
	}
	if port, end, err := claimedPort(claim.Payload); err == nil {
		err = bind(claim)
		switch {
		case err == nil:
			return forwardedPort{port, piaPortRenew}, claim, nil
		// The server decides when it ends, not our clock: that one only counts when
		// the server gives no reason.
		case !errors.Is(err, errPortRefused) && (end.IsZero() || p.now().Before(end)), ctx.Err() != nil:
			return forwardedPort{}, claim, err
		}
	}
	claim = portClaim{}

	last := error(nil)
	for range piaPortTries {
		next, err := p.newClaim(ctx, c, ask)
		if err != nil {
			return forwardedPort{}, claim, err
		}
		port, _, err := claimedPort(next.Payload)
		switch {
		case err != nil:
			return forwardedPort{}, claim, fmt.Errorf("PIA port: unreadable answer: %w", ErrProviderDown)
		case port < minPort || !usable(port):
			last = errPortUnusable
			continue
		}
		err = bind(next)
		if err == nil {
			return forwardedPort{port, piaPortRenew}, next, nil
		}
		if last = err; !errors.Is(err, errPortRefused) {
			return forwardedPort{}, next, err // no answer: the same one is tried again
		}
	}
	return forwardedPort{}, claim, fmt.Errorf("PIA: %w", last)
}

// newClaim asks for a new port. A refused token kept from before is renewed once.
func (p *pia) newClaim(ctx context.Context, c Credentials, ask func(string, url.Values) ([]byte, error)) (portClaim, error) {
	token, renewed := p.savedToken(c), false
	for {
		if token == "" {
			var err error
			if token, err = p.askToken(ctx, c); err != nil {
				return portClaim{}, err
			}
			renewed = true
		}
		body, err := ask("/getSignature", url.Values{"token": {token}})
		if errors.Is(err, errPortRefused) && !renewed && ctx.Err() == nil {
			p.dropToken(token)
			token = ""
			continue
		}
		if err != nil {
			return portClaim{}, err
		}
		var got portClaim
		if json.Unmarshal(body, &got) != nil || got.Payload == "" || got.Signature == "" {
			return portClaim{}, fmt.Errorf("PIA port: unreadable answer: %w", ErrProviderDown)
		}
		return got, nil
	}
}

// askPort sends a request to the server of the tunnel. errPortRefused: it
// answered no.
func (p *pia) askPort(ctx context.Context, dialer *net.Dialer, tc TunnelConfig, path string, query url.Values) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, piaPortTimeout)
	defer cancel()
	fail := func(what string, class error) ([]byte, error) {
		return nil, fmt.Errorf("PIA port: %s: %w", what, class)
	}
	u := url.URL{Scheme: "https", Host: net.JoinHostPort(tc.Server, strconv.Itoa(int(p.portPort))), Path: path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fail("bad name", ErrProviderDown) // the error quotes the URL
	}
	client := directClientBy(dialer, p.roots, tc.Server, netip.AddrPortFrom(tc.PortVia, p.portPort))
	resp, body, err := fetch(client, req, piaMaxAnswer, p.now)
	if err != nil {
		return nil, fmt.Errorf("PIA port: %w", err)
	}
	var got struct {
		Status string `json:"status"`
	}
	readable := json.Unmarshal(body, &got) == nil && got.Status != ""
	switch code := resp.StatusCode; {
	case code >= 400 && code < 500:
		return fail("HTTP "+strconv.Itoa(code), errPortRefused)
	case code != http.StatusOK:
		return fail("HTTP "+strconv.Itoa(code), ErrProviderDown)
	case !readable:
		return fail("unreadable answer", ErrProviderDown)
	case got.Status != "OK":
		return fail("status", errPortRefused)
	}
	return body, nil
}
