//go:build linux

package appvpn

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
	// tunnelUp replaces the tunnel, without the routes that lead the apps to it.
	tunnelUp(TunnelConfig) error
	// routeTunnel leads the apps' tables to the tunnel.
	routeTunnel() error
	tunnelDown()
	// tunnelState reads the interface and the last handshake.
	tunnelState() (tunnelState, error)
	// tunnelRouted reports whether both tables of the apps lead to the tunnel.
	tunnelRouted() (bool, error)
	// repairTunnel puts back the interface's settings and the routes, and asks
	// the server for a new handshake. It only adds routes to the tunnel.
	repairTunnel(TunnelConfig) error
}

// kernel is the real network.
type kernel struct{}

func (kernel) apply(fr firewallRules) error   { return applyRules(fr) }
func (kernel) removeRules() error             { return removeRules() }
func (kernel) ruleUIDs() ([]int, error)       { return currentRuleUIDs() }
func (kernel) tunnelUp(tc TunnelConfig) error { return tunnelUp(tc) }
func (kernel) routeTunnel() error             { return routeTunnel() }
func (kernel) tunnelDown()                    { tunnelDown() }

func (kernel) tunnelState() (tunnelState, error)  { return readTunnel() }
func (kernel) tunnelRouted() (bool, error)        { return tunnelRouted() }
func (kernel) repairTunnel(tc TunnelConfig) error { return repairTunnel(tc) }
