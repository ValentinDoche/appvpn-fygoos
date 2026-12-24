//go:build linux

package appvpn

import (
	"fmt"
	"log"
	"sync"
)

// network changes the NAS's tunnel and rules. The tests replace it to check
// the order of the operations.
type network interface {
	// apply replaces the rules with the given ones; doing it again with the
	// same ones changes nothing.
	apply(firewallRules) error
	// removeRules deletes every rule: the apps use the home connection.
	removeRules() error
	// ruleUIDs returns the users that the rules in place send to the tunnel.
	ruleUIDs() ([]int, error)
	// blockInPlace reports whether the rules in place hold these users, by the
	// routing and by the firewall.
	blockInPlace(uids []int) (bool, error)
	// raiseJumps puts our jumps above the rules of other programs, without a gap.
	raiseJumps() error
	// tunnelUp replaces the tunnel, without the routes that lead the apps to it.
	tunnelUp(TunnelConfig) error
	// routeTunnel leads the apps' tables to the tunnel, whose server answered.
	routeTunnel(TunnelConfig) error
	tunnelDown()
	// clear ends the programs that a previous run may have left.
	clear()
	// tunnelState reads the interface and the last handshake.
	tunnelState() (tunnelState, error)
	// tunnelRouted reports whether both tables of the apps lead to the tunnel.
	tunnelRouted() (bool, error)
	// repairTunnel puts back the interface's settings and the routes, and asks
	// the server for a new handshake. It only adds routes to the tunnel.
	repairTunnel(TunnelConfig) error
	// close waits for the end of the programs that tunnelDown stopped.
	close()
}

// kernel is the real network. There is no lock in the operations: they come one
// at a time (netMu), but for tunnelState, which is read meanwhile.
type kernel struct {
	openVPN openVPNRunner
	cleared bool           // no client of a previous run is left
	ending  *openVPNClient // stopped, to wait for

	mu     sync.Mutex
	client *openVPNClient // of the tunnel in place, ended or not; nil for WireGuard
}

func newKernel() *kernel { return &kernel{openVPN: newOpenVPNRunner()} }

func (*kernel) apply(fr firewallRules) error { return applyRules(fr) }
func (*kernel) ruleUIDs() ([]int, error)     { return currentRuleUIDs() }
func (*kernel) tunnelRouted() (bool, error)  { return tunnelRouted() }

func (*kernel) blockInPlace(uids []int) (bool, error) { return blockInPlace(uids) }
func (*kernel) raiseJumps() error                     { return raiseJumps() }

func (k *kernel) removeRules() error {
	k.stopClient()
	return removeRules()
}

func (k *kernel) tunnelDown() {
	k.stopClient()
	tunnelDown()
}

func (k *kernel) tunnelUp(tc TunnelConfig) error {
	k.stopClient()
	k.close()
	if tc.OpenVPN == nil {
		return tunnelUp(tc)
	}
	// Not only the first time: a client may have started something that stays.
	if err := k.openVPN.removeStrays(); err != nil {
		return fmt.Errorf("%w: %w", errClientBroken, err)
	}
	tunnelDown()
	if err := k.openVPN.addTun(); err != nil {
		return err
	}
	c, err := k.openVPN.start(*tc.OpenVPN)
	if err != nil {
		return err
	}
	k.setClient(c)
	return nil
}

func (*kernel) routeTunnel(tc TunnelConfig) error {
	if tc.OpenVPN != nil { // its address was not known before
		if err := configureLink(tc); err != nil {
			return err
		}
	}
	return routeTunnel()
}

func (k *kernel) repairTunnel(tc TunnelConfig) error {
	if tc.OpenVPN != nil { // the client shows by itself that it works
		return k.routeTunnel(tc)
	}
	return repairTunnel(tc)
}

func (k *kernel) tunnelState() (tunnelState, error) {
	c := k.currentClient()
	if c == nil {
		return readTunnel()
	}
	st, err := readLink()
	client := c.state()
	select {
	case <-c.done:
		st.ended = openVPNError(c.end) // now with its cause
	default:
		if client.connected && client.ended == nil {
			st.handshake, st.link = client.alive, client.link
		}
	}
	return st, err
}

func (k *kernel) clear() {
	if k.cleared {
		return
	}
	if err := k.openVPN.removeStrays(); err != nil {
		log.Printf("tunnel: %v", err)
		return
	}
	k.cleared = true
}

// stopClient asks the client to end. Its interface may be removed at once: it
// then only has its server to tell.
func (k *kernel) stopClient() {
	k.clear()
	if c := k.currentClient(); c != nil {
		c.stop()
		k.setClient(nil)
		k.ending = c
	}
}

// close waits until the client that was stopped has ended: two at a time could
// open the same interface.
func (k *kernel) close() {
	if k.ending != nil {
		<-k.ending.done
		k.ending = nil
	}
}

func (k *kernel) currentClient() *openVPNClient {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.client
}

func (k *kernel) setClient(c *openVPNClient) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.client = c
}
