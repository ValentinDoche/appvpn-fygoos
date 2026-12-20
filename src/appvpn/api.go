//go:build linux

package appvpn

import (
	"encoding/json"
	"net/http"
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
