package appvpn

import (
	"slices"
	"sort"
	"time"
)

// AppView is an app in the UI.
type AppView struct {
	App
	Selected bool `json:"selected"`
	// Recovered: not selected since the settings were lost, still protected.
	Recovered bool `json:"recovered,omitempty"`
	// Protection: protected, blocked, exposed, unknown, off, stopped or unsupported.
	Protection string `json:"protection"`
}

// Account is the sign-in as the window may show it.
type Account struct {
	Provider string   `json:"provider"`
	Sign     signKind `json:"sign"`               // token, file, key, login or file_login; "" for a provider we don't know
	Username string   `json:"username,omitempty"` // of a login. The password is never sent
	TokenEnd string   `json:"tokenEnd,omitempty"` // last 4 characters of a long token
	FileName string   `json:"fileName,omitempty"`
}

// minShownToken: the end of a shorter token would say too much of it.
const minShownToken = 32

// account is nil when signed out.
func (c Config) account() *Account {
	if !c.signedIn() {
		return nil
	}
	a := &Account{Provider: c.Provider, Sign: findProvider(c.Provider).sign}
	switch a.Sign { // nothing of a key or a password
	case signLogin:
		a.Username = c.Username
	case signFile:
		a.FileName = c.ConfName
	case signFileLogin: // the login may be saved though the file needs none
		a.FileName, a.Username = c.ConfName, c.Username
	case signToken:
		if r := []rune(c.Token); len(r) >= minShownToken {
			a.TokenEnd = string(r[len(r)-4:])
		}
	}
	return a
}

// View is everything the UI shows, from GET /api/state.
type View struct {
	Version  string   `json:"version"` // of the package
	SignedIn bool     `json:"signedIn"`
	Account  *Account `json:"account,omitempty"`
	// Protection: protected, blocked, exposed, connecting, none or unknown.
	Protection string      `json:"protection"`
	Last       *LastTunnel `json:"last,omitempty"`
	Provider   string      `json:"provider"`
	// ProviderName is the one to show, while signed in.
	ProviderName string `json:"providerName,omitempty"`
	// Providers are the choices of the sign-in page, while signed out.
	Providers  []ProviderChoice `json:"providers,omitempty"`
	Status     Status           `json:"status"`
	Country    string           `json:"country"`
	City       string           `json:"city"`
	KillSwitch bool             `json:"killSwitch"`
	BlockIPv6  bool             `json:"blockIPv6"`
	// IPv6Blocked: in effect, by the option or by the kill switch.
	IPv6Blocked bool        `json:"ipv6Blocked"`
	Apps        []AppView   `json:"apps"`
	Speed       [][2]int64  `json:"speed"` // [down, up] bytes/s, oldest first
	TotalDown   uint64      `json:"totalDown"`
	TotalUp     uint64      `json:"totalUp"`
	Leak        *LeakResult `json:"leak"`
	LastLeak    *LastLeak   `json:"lastLeak,omitempty"`
	LeakRunning bool        `json:"leakRunning"` // or about to run
	// RulesFailed: the network rules could not be applied (the protection may be
	// incomplete) or, signed out, removed (apps may stay blocked).
	RulesFailed bool `json:"rulesFailed"`
	// PortForward, only while signed in with a provider that can forward a port.
	PortForward *PortView `json:"portForward,omitempty"`
}

// appViews are the installed apps, and those that are selected but cannot be
// read. Protected apps first, Docker apps (not supported) last.
func appViews(cfg Config, installed []App, facts protectionFacts) []AppView {
	views := []AppView{}
	listed := map[string]bool{}
	for _, a := range installed {
		listed[a.Name] = true
		views = append(views, AppView{App: a, Selected: cfg.hasApp(a.Name),
			Recovered: slices.Contains(cfg.RecoveredUIDs, a.UID)})
	}
	// A selected app that cannot be read is still blocked: show it, so that it
	// can be turned off (it may have been uninstalled).
	for _, name := range cfg.Apps {
		if !listed[name] {
			views = append(views, AppView{App: missingApp(name, cfg.AppUIDs[name]), Selected: true})
		}
	}
	for i := range views {
		views[i].Protection = facts.app(views[i])
	}
	rank := func(a AppView) int {
		switch {
		case a.Selected, a.Recovered:
			return 0
		case a.Docker:
			return 2
		}
		return 1
	}
	sort.SliceStable(views, func(i, j int) bool { return rank(views[i]) < rank(views[j]) })
	return views
}

// titleOfUser is the title of the chosen app with this user, "" when there is
// none.
func titleOfUser(views []AppView, uid int) string {
	for _, a := range views {
		if a.UID == uid && (a.Selected || a.Recovered) {
			return a.Title
		}
	}
	return ""
}

// Connection states shown in the UI.
const (
	StateDisconnected = "disconnected"
	StateConnecting   = "connecting"
	StateConnected    = "connected"
	StateError        = "error"
)

// Status is the tunnel's state.
type Status struct {
	State string `json:"state"`
	// Reconnecting: connecting, after a tunnel of this account that worked.
	Reconnecting bool `json:"reconnecting"`
	// Protocol is the name to show, WireGuard or OpenVPN; only in View.
	Protocol  string    `json:"protocol,omitempty"`
	Error     string    `json:"error,omitempty"`
	Code      string    `json:"code,omitempty"`    // class of the error
	RetryAt   time.Time `json:"retryAt,omitzero"`  // next connection, in StateError; zero: none, see retryLaterLocked
	Attempt   int       `json:"attempt,omitempty"` // connections tried since the last success, this one included
	Server    string    `json:"server,omitempty"`  // while connecting: the one tried now
	Country   string    `json:"country,omitempty"`
	City      string    `json:"city,omitempty"`
	DNS       string    `json:"dns,omitempty"`
	PublicIP  string    `json:"publicIP,omitempty"`
	Since     time.Time `json:"since,omitzero"`
	Handshake time.Time `json:"handshake,omitzero"`
}

// LastTunnel is where the last tunnel that worked led to.
type LastTunnel struct {
	Server  string `json:"server,omitempty"` // not for a WireGuard file: its server is private
	Country string `json:"country,omitempty"`
	City    string `json:"city,omitempty"`
}

// States of PortView.
const (
	portOff         = "off"
	portWaiting     = "waiting" // for the VPN
	portAsking      = "asking"
	portActive      = "active"
	portUnavailable = "unavailable" // this server forwards none
	portFailed      = "failed"
)

// PortView is the port forwarding as the window shows it.
type PortView struct {
	On    bool   `json:"on"`
	State string `json:"state"`
	Port  uint16 `json:"port,omitempty"` // when active
	App   string `json:"app,omitempty"`  // title of the chosen app that listens on it
	// Taken: a program that is not a chosen app uses it, so it is kept closed.
	Taken       bool            `json:"taken,omitempty"`
	Code        string          `json:"code,omitempty"`
	Error       string          `json:"error,omitempty"` // when failed
	QBittorrent QBittorrentView `json:"qbittorrent"`
}

// QBittorrentView is what App VPN does with the port in qBittorrent.
type QBittorrentView struct {
	On      bool   `json:"on"`
	Address string `json:"address"`
	State   string `json:"state"`
}
