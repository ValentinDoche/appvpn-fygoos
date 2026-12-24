//go:build linux

package appvpn

// Class of the end of an OpenVPN client, for the rest of the program: it
// guarantees that an ordinary end leads to the next server or to a reconnection,
// and that the others (login, second factor, broken client) keep their own cause.

import (
	"errors"
	"fmt"
)

// openVPNError turns managementState.ended into the errors of connect.go.
func openVPNError(st managementState) error {
	switch {
	case !errors.Is(st.ended, errClientEnded):
		return st.ended
	case st.connected:
		return fmt.Errorf("%w: %w", errTunnelLost, st.ended)
	}
	return fmt.Errorf("%w: %w", errNoHandshake, st.ended)
}
