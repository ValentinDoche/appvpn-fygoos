//go:build linux

package appvpn

import (
	"errors"
	"testing"
)

func TestTheEndOfAnOpenVPNClientHasTheClassOfTheOtherTunnels(t *testing.T) {
	signedIn := Config{Provider: ProviderPIA}
	for name, c := range map[string]struct {
		st   managementState
		want error
		code string
	}{
		"runs":           {managementState{connected: true}, nil, ""},
		"no answer":      {managementState{ended: clientEnded("no answer")}, errNoHandshake, codeNoHandshake},
		"lost":           {managementState{connected: true, ended: errClientEnded}, errTunnelLost, ""},
		"refused":        {managementState{ended: errServerRefusedLogin}, ErrBadCredentials, codeBadCredentials},
		"second factor":  {managementState{ended: errSecondFactor}, errSecondFactor, ""},
		"broken client":  {managementState{ended: clientBroken("x")}, errClientBroken, ""},
		"no login saved": {managementState{ended: errLoginMissing}, errLoginMissing, codeBadCredentials},
	} {
		err := openVPNError(c.st)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
			continue
		}
		if err != nil && errorCode(err) != c.code {
			t.Errorf("%s: code %q, want %q", name, errorCode(err), c.code)
		}
		if c.code == "" && errors.Is(err, errNoHandshake) {
			t.Errorf("%s: %v would try the next server", name, err)
		}
	}
	_, err := parseOpenVPN(plainOVPN + "up /bin/sh\n")
	if errorCode(err) != codeInvalidFile || userMessage(err, signedIn) == textUnexplainedVPN {
		t.Errorf("a refused file: code %q, sentence %q", errorCode(err), userMessage(err, signedIn))
	}
}
