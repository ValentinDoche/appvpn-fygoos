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
	handshakeMaxAge = 3 * time.Minute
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
// may have been reinstalled with a new user). Every 30 s it puts the rules back
// (another program may have removed them) and reconnects a silent or failed
// tunnel.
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
	if m.rulesErr != nil || signedIn && (check || !slices.Equal(m.cfg.uidList(), m.uids)) {
		m.applyRulesLocked()
	}
	if !signedIn || !check {
		return false
	}
	switch m.status.State {
	case StateConnected:
		if peers, err := wgStatus(tunnelIf); err == nil && len(peers) > 0 && !peers[0].handshake.IsZero() {
			m.status.Handshake = peers[0].handshake
		}
		last := m.status.Handshake
		if last.IsZero() {
			last = m.status.Since
		}
		if now.Sub(last) > handshakeMaxAge {
			log.Printf("no handshake from %s since %s: reconnecting", m.status.Server, last.Format(time.RFC3339))
			m.avoid = m.status.Server
			return true
		}
	case StateError, StateDisconnected:
		return now.After(m.retryAt)
	}
	return false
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
	}
}
