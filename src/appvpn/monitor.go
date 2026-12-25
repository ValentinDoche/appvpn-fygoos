//go:build linux

package appvpn

import (
	"context"
	"log"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	sampleEvery     = 2 * time.Second
	checkEvery      = 15 // samples: every 30 s
	speedHistory    = 300
	handshakeMaxAge = 3 * time.Minute // WireGuard renews it every 2 minutes
)

// Sample is the tunnel speed over sampleEvery, in bytes per second.
type Sample struct{ Down, Up float64 }

type speedMeter struct {
	rx0, tx0, rx, tx uint64
	at               time.Time
	samples          []Sample
}

func (s *speedMeter) reset(now time.Time) {
	s.rx0, s.tx0 = tunnelCounter("rx_bytes"), tunnelCounter("tx_bytes")
	s.rx, s.tx, s.at, s.samples = s.rx0, s.tx0, now, nil
}

func (s *speedMeter) add(now time.Time) {
	rx, tx := tunnelCounter("rx_bytes"), tunnelCounter("tx_bytes")
	if dt := now.Sub(s.at).Seconds(); dt > 0 && rx >= s.rx && tx >= s.tx {
		s.samples = append(s.samples, Sample{float64(rx-s.rx) / dt, float64(tx-s.tx) / dt})
		if len(s.samples) > speedHistory {
			s.samples = s.samples[len(s.samples)-speedHistory:]
		}
	}
	s.rx, s.tx, s.at = rx, tx, now
}

// monitor samples the speed and looks up the users of the selected apps (one
// may have been reinstalled with a new user), the interface and the handshake.
// It keeps the forwarded port, and opens it only for the chosen apps.
// Every 30 s it puts back the rules and the routes to the tunnel (another program
// may have removed them). It reconnects a silent tunnel, and a failed one once
// its delay is over.
func (m *Manager) monitor(ctx context.Context) {
	ticker := time.NewTicker(sampleEvery)
	defer ticker.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if m.tick(now, n%checkEvery == 0) {
				m.connect()
			}
		}
	}
}

// tick returns true when the tunnel must reconnect.
func (m *Manager) tick(now time.Time, check bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.State == StateConnected {
		m.speed.add(now)
	}
	signedIn := m.cfg.signedIn()
	if signedIn {
		m.resolveAppsLocked()
	}
	if m.boot.saveErr != nil {
		m.saveBootBlockLocked()
	}
	if m.raiseJumps {
		m.raiseJumpsLocked()
	}
	m.ports.checkLocked(now)
	if failed := m.rulesErr != nil; failed || signedIn && (check || !slices.Equal(m.cfg.uidList(), m.uids) || m.ports.openLocked() != m.open) {
		if err := m.applyRulesLocked(); err == nil && failed && signedIn {
			m.leaks.dropLocked() // of a test made meanwhile
			m.retestLocked()
		}
	}
	switch {
	case !signedIn:
		return false
	case m.cancelAttempt != nil:
		m.watchKeptTunnelLocked()
		return false
	case m.tunnel != nil:
		if err := m.checkTunnelLocked(now, check); err != nil {
			return m.tunnelLostLocked(now, err)
		}
		return false
	case m.status.State == StateError && m.status.RetryAt.IsZero():
		return false // trying again cannot help
	}
	return !now.Before(m.status.RetryAt)
}

// watchKeptTunnelLocked stops saying connected when the tunnel kept during an
// attempt is gone, down or without its routes; with mu held. It only reads: the
// tunnel is in the hands of the attempt, and the check that follows it does the
// rest.
func (m *Manager) watchKeptTunnelLocked() {
	if m.status.State != StateConnected {
		return
	}
	if st, err := m.net.tunnelState(); err != nil || st.ended == nil && st.exists && st.up && !m.routesLost() {
		return
	}
	log.Printf("tunnel: %s or its routes were lost during a reconnection", tunnelIf)
	m.status.State = StateConnecting
	m.leaks.dropLocked() // no verdict without its tunnel
}

// routesLost reads the routes: false when they cannot be read.
func (m *Manager) routesLost() bool {
	routed, err := m.net.tunnelRouted()
	return err == nil && !routed
}

// checkTunnelLocked verifies the tunnel in place and repairs it if needed; with
// mu held. The state is connected only while the server answers. An error: the
// tunnel must be replaced. The routes are repaired only when routes is
// true.
func (m *Manager) checkTunnelLocked(now time.Time, routes bool) error {
	t := m.tunnel
	st, err := m.net.tunnelState()
	if err == nil && st.ended != nil {
		log.Printf("tunnel: %v: reconnecting", st.ended)
		m.serverFailedLocked(t.TunnelConfig)
		return st.ended
	}
	if err == nil && !st.exists {
		log.Printf("tunnel: %s is gone: reconnecting", tunnelIf)
		return errTunnelLost
	}
	t.saw(st.handshake, now)
	m.status.Handshake = t.handshake
	broken := ""
	if err == nil && !st.up {
		broken = "the interface was down"
	} else if err == nil && routes {
		var routed bool
		if routed, err = m.net.tunnelRouted(); err == nil && !routed {
			broken = "its routes were gone"
		}
	}
	if err != nil && (m.checkErr == nil || m.checkErr.Error() != err.Error()) {
		log.Printf("tunnel: cannot check it: %v", err)
	}
	m.checkErr = err

	switch {
	case broken != "" && (t.repaired.IsZero() || now.Sub(t.repaired) <= handshakeWait):
		return m.repairLocked(now, broken)
	case broken != "":
		log.Printf("tunnel: %s again and again: reconnecting", broken)
		return errTunnelLost
	case t.repaired.IsZero():
		// Routes lost during an attempt are put back at the next check of them:
		// not connected until then.
		if m.status.State != StateConnected && (routes || !m.routesLost()) {
			m.status.State = StateConnected
			m.leaks.dropLocked() // of a test made meanwhile
			log.Printf("tunnel: %s answers again", t.Server)
			m.retestLocked() // the result of a test cut by the repair was dropped
		}
		if now.Sub(t.alive) <= handshakeMaxAge {
			return nil
		}
		log.Printf("tunnel: no handshake from %s for %s: reconnecting", t.Server, handshakeMaxAge)
	case now.Sub(t.repaired) <= handshakeWait:
		return nil
	default:
		log.Printf("tunnel: no answer from %s after the repair: reconnecting", t.Server)
	}
	m.serverFailedLocked(t.TunnelConfig)
	return errNoHandshake
}

// repairLocked puts the tunnel back in place, with mu held. It counts as
// connected again after a new handshake. An error: it cannot be repaired.
func (m *Manager) repairLocked(now time.Time, reason string) error {
	t := m.tunnel
	m.netMu.Lock()
	err := m.net.repairTunnel(t.TunnelConfig)
	m.netMu.Unlock()
	m.status.State = StateConnecting
	m.leaks.dropLocked()
	if err != nil {
		log.Printf("tunnel: %s, the repair failed: %v: reconnecting", reason, err)
		return errTunnelLost
	}
	t.port.next = time.Time{} // to be asked again, once it answers
	if t.repaired.IsZero() {  // else still the same failure: one line, one deadline
		t.repaired = now
		log.Printf("tunnel: %s: repaired, waiting for %s", reason, t.Server)
	}
	return nil
}

// resolveAppsLocked updates and saves the UIDs of the selected apps; with mu
// held.
func (m *Manager) resolveAppsLocked() {
	uids, missing := resolveUIDs(m.cfg.Apps, m.cfg.AppUIDs, func(name string) (int, error) {
		return vpnUID(m.opts.AppsDir, name)
	})
	if !slices.Equal(missing, m.missing) {
		if len(missing) > 0 {
			log.Printf("cannot read %s: the last known user stays protected", strings.Join(missing, ", "))
		}
		m.missing = missing
	}
	if maps.Equal(uids, m.cfg.AppUIDs) {
		return
	}
	cfg := m.cfg
	cfg.AppUIDs = uids
	if err := m.saveLocked(cfg); err != nil {
		log.Print(err)
		m.cfg = cfg // the rules follow the new users anyway
		m.saveBootBlockLocked()
	}
}
