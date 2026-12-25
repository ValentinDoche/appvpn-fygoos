package appvpn

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestEachRefusedPeerIsLoggedOnce(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	uid := uint32(1000)
	a := NewAccess(func(*http.Request) (uint32, bool) { return uid, true }, nil)
	r := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	for range 3 {
		a.authorize(r) //nolint:errcheck // only the log matters
	}
	if got := strings.Count(out.String(), "refused socket peer uid=1000\n"); got != 1 {
		t.Errorf("logged %d times, want once:\n%s", got, out.String())
	}
	for range 100 {
		uid++
		a.authorize(r) //nolint:errcheck // only the log matters
	}
	if got := strings.Count(out.String(), "\n"); got != maxRefusalLogs {
		t.Errorf("%d lines, want at most %d", got, maxRefusalLogs)
	}
}

func TestUIDListsAreParsed(t *testing.T) {
	for list, want := range map[string][]uint32{"": nil, " ": nil, "0": {0}, "0, 123": {0, 123}} {
		if got, err := ParseUIDs(list); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %v %v, want %v", list, got, err, want)
		}
	}
	for _, list := range []string{"root", "1,", "-1", "4294967296"} {
		if got, err := ParseUIDs(list); err == nil {
			t.Errorf("%q accepted: %v", list, got)
		}
	}
}
