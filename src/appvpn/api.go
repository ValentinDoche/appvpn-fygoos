//go:build linux

package appvpn

import (
	"encoding/json"
	"log"
	"net/http"
	"path/filepath"
	"slices"
)

// Request bodies of the POST actions.
type (
	signInRequest struct {
		Provider string `json:"provider"`
		Token    string `json:"token"`
		Conf     string `json:"conf"`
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
	}
)

func (a api) signIn(r *http.Request, body json.RawMessage) error {
	var req signInRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return err
	}
	return a.m.SignIn(r.Context(), req.Provider, Credentials{Token: req.Token, Conf: req.Conf})
}

func (a api) signOut(*http.Request, json.RawMessage) error { return a.m.SignOut() }

func (a api) location(_ *http.Request, body json.RawMessage) error {
	var req locationRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return err
	}
	return a.m.SetLocation(Location{Country: req.Country, City: req.City})
}

func (a api) reconnect(*http.Request, json.RawMessage) error {
	a.m.Reconnect()
	return nil
}

func (a api) app(_ *http.Request, body json.RawMessage) error {
	var req appRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return err
	}
	return a.m.SetApp(req.Name, req.On)
}

func (a api) options(_ *http.Request, body json.RawMessage) error {
	var req optionsRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return err
	}
	return a.m.SetOptions(req.KillSwitch, req.BlockIPv6)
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
	m.mu.Unlock()

	lines, err := lastLogLines(m.opts.StateDir, diagnosticsLogLines)
	if err != nil {
		log.Printf("diagnostics: %v", err)
	}
	return diagnostics{
		Version: unquote(iniValue(filepath.Join(m.opts.AppsDir, m.opts.AppName, "manifest"), "", "version")),
		State:   status.State, Provider: cfg.Provider, Server: status.Server,
		Attempt: status.Attempt, RetryAt: status.RetryAt,
		KillSwitch: cfg.KillSwitch, IPv6Blocked: cfg.ipv6Blocked(), RulesFailed: rulesFailed,
		Apps: slices.Clone(cfg.Apps), Network: networkState(run), Log: lines,
	}.text(newScrubber(cfg, tunnel, status.DNS, homeIP, lines))
}
