//go:build linux

package appvpn

import (
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"time"
)

// Request bodies of the POST actions.
type (
	signInRequest struct {
		Provider string `json:"provider"`
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
		Key      string `json:"key"`
		Conf     string `json:"conf"`
		ConfName string `json:"confName"`
		// Of an OpenVPN file, with Username and Password.
		File     string `json:"file"`
		FileName string `json:"fileName"`
		// Extra are the certificates and keys that File names.
		Extra []companion `json:"extra"`
	}
	locationRequest struct {
		Country string `json:"country"`
		City    string `json:"city"`
	}
	appRequest struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	optionsRequest struct {
		KillSwitch *bool `json:"killSwitch"`
		BlockIPv6  *bool `json:"blockIPv6"`
		// PortForward: only with a provider that can.
		PortForward *bool `json:"portForward"`
	}
	qbittorrentRequest struct {
		On      *bool   `json:"on"`
		Address *string `json:"address"` // left out: unchanged
	}
)

// maxLogin is the longest user name or password, in bytes.
const maxLogin = 256

func (a api) signIn(r *http.Request, body json.RawMessage) error {
	var req signInRequest
	if json.Unmarshal(body, &req) != nil {
		return errBadRequest // not the decoder's error: it may quote the body
	}
	if len(req.Conf) > maxConf {
		return errFileTooLarge
	}
	if len(req.File) > maxOpenVPNFile {
		return errOpenVPNTooLarge
	}
	if findProvider(req.Provider).sign == signFileLogin {
		text, err := withCompanions(req.File, req.Extra)
		if err != nil {
			return err
		}
		req.Conf, req.ConfName = text, req.FileName
	}
	if len(req.Username) > maxLogin || len(req.Password) > maxLogin {
		return errBadRequest
	}
	return a.m.SignIn(r.Context(), req.Provider, Credentials{Token: req.Token, Username: req.Username, Password: req.Password,
		Key: req.Key, Conf: req.Conf, ConfName: req.ConfName})
}

func (a api) signOut(*http.Request, json.RawMessage) error { return a.m.SignOut() }

func (a api) location(_ *http.Request, body json.RawMessage) error {
	var req locationRequest
	if json.Unmarshal(body, &req) != nil {
		return errBadRequest // not the decoder's error: it may quote the body
	}
	return a.m.SetLocation(Location{Country: req.Country, City: req.City})
}

func (a api) reconnect(*http.Request, json.RawMessage) error {
	return a.m.Reconnect()
}

func (a api) app(_ *http.Request, body json.RawMessage) error {
	var req appRequest
	if json.Unmarshal(body, &req) != nil {
		return errBadRequest // not the decoder's error: it may quote the body
	}
	return a.m.SetApp(req.Name, req.On)
}

func (a api) options(_ *http.Request, body json.RawMessage) error {
	var req optionsRequest
	if json.Unmarshal(body, &req) != nil {
		return errBadRequest // not the decoder's error: it may quote the body
	}
	if req.KillSwitch == nil && req.BlockIPv6 == nil && req.PortForward == nil {
		return errBadRequest // an unknown field must not look like a change
	}
	if req.PortForward != nil {
		if err := a.m.SetPortForward(*req.PortForward); err != nil {
			return err
		}
		if req.KillSwitch == nil && req.BlockIPv6 == nil {
			return nil
		}
	}
	return a.m.SetOptions(req.KillSwitch, req.BlockIPv6)
}

func (a api) qbittorrent(_ *http.Request, body json.RawMessage) error {
	var req qbittorrentRequest
	if json.Unmarshal(body, &req) != nil || req.On == nil {
		return errBadRequest
	}
	return a.m.SetQBittorrent(*req.On, req.Address)
}

func (a api) leakTest(r *http.Request, _ json.RawMessage) error {
	a.m.LeakTest(r.Context())
	return nil
}

// Diagnostics returns the state, the rules and the end of the log as a text
// without secrets nor addresses of the home connection.
func (m *Manager) Diagnostics(run commandRunner) string {
	m.mu.Lock()
	cfg, status, rulesFailed := m.cfg, m.status, m.rulesErr != nil
	var tunnel TunnelConfig
	if m.tunnel != nil {
		tunnel = m.tunnel.TunnelConfig
	}
	homeIP := ""
	if m.leak != nil && m.leak.HomeIP {
		homeIP = m.leak.IP
	}
	port := m.portViewLocked()
	m.mu.Unlock()

	lines, err := lastLogLines(m.opts.StateDir, diagnosticsLogLines)
	if err != nil {
		log.Printf("diagnostics: %v", err)
	}
	d := diagnostics{
		Version: m.version, Protocol: cfg.protocol(),
		State: status.State, Provider: cfg.Provider, Server: status.Server,
		Attempt: status.Attempt, RetryAt: status.RetryAt, Handshake: ago(status.Handshake, time.Now()),
		KillSwitch: cfg.KillSwitch, IPv6Blocked: cfg.ipv6Blocked(), RulesFailed: rulesFailed,
		Apps: slices.Clone(cfg.Apps), Network: networkState(run), Log: lines,
	}
	if port != nil {
		d.Port, d.QBittorrent = port.State, port.QBittorrent.State
	}
	return d.text(newScrubber(cfg, tunnel, status.DNS, homeIP, lines))
}
