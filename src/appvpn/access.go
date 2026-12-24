//go:build linux

package appvpn

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	requestedWith  = "appvpn" // X-Requested-With on changes: forces a CORS preflight cross-site
	adminHeader    = "X-Trim-Isadmin"
	maxRefusalLogs = 20 // distinct refusals logged, so a local process can't fill the log
)

// Reasons to refuse an API request, shown to the user.
var (
	errNotFromFygoOS   = errors.New("Open App VPN from the FygoOS desktop, as an admin.") //nolint:staticcheck // a sentence for the UI
	errNoRequestedWith = errors.New(textBadRequest)                                       //nolint:staticcheck // a sentence for the UI
)

// Access decides who may use the API. The socket is open to every local user,
// so what a request says about itself (X-Trim-* headers) only counts when the
// process that sent it is the FygoOS gateway, known by its UID.
type Access struct {
	peerUID func(*http.Request) (uid uint32, ok bool)
	uids    []uint32

	mu     sync.Mutex
	logged map[string]bool
}

// NewAccess allows root and the users in uids. peerUID returns the UID of the
// process connected to the socket, ok only for requests from the socket
// (gateway.PeerUID).
func NewAccess(peerUID func(*http.Request) (uint32, bool), uids []uint32) *Access {
	return &Access{peerUID: peerUID, uids: append([]uint32{0}, uids...), logged: map[string]bool{}}
}

// ParseUIDs reads a comma-separated list of UIDs; empty means none.
func ParseUIDs(list string) ([]uint32, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	var uids []uint32
	for s := range strings.SplitSeq(list, ",") {
		uid, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
		if err != nil {
			return nil, fmt.Errorf("bad UID %q in %q", s, list)
		}
		uids = append(uids, uint32(uid))
	}
	return uids, nil
}

// authorize returns nil if r comes from the FygoOS window of an admin and, for
// a change, from our own page.
func (a *Access) authorize(r *http.Request) error {
	uid, ok := a.peerUID(r)
	if !ok {
		a.logOnce("refused request: not from the socket, or its peer is unknown")
		return errNotFromFygoOS
	}
	if !slices.Contains(a.uids, uid) {
		a.logOnce(fmt.Sprintf("refused socket peer uid=%d", uid))
		return errNotFromFygoOS
	}
	if v := r.Header.Values(adminHeader); !isAdmin(v) {
		a.logOnce(fmt.Sprintf("refused request from uid=%d: %d %s header(s), %.60q", uid, len(v), adminHeader, strings.Join(v, "|")))
		return errNotFromFygoOS
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Requested-With") != requestedWith {
		return errNoRequestedWith
	}
	return nil
}

// isAdmin wants exactly one value that does not say no. Several values, or a
// list in one, mean that someone added theirs to the one of FygoOS.
func isAdmin(values []string) bool {
	if len(values) != 1 || strings.Contains(values[0], ",") {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(values[0])) {
	case "", "0", "false", "no":
		return false
	}
	return true
}

// logOnce logs each distinct message once, up to maxRefusalLogs of them.
func (a *Access) logOnce(msg string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.logged[msg] || len(a.logged) >= maxRefusalLogs {
		return
	}
	a.logged[msg] = true
	log.Print(msg)
}
