package appvpn

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// wrapCase is an error that wraps two others, and what the window says of it.
type wrapCase struct {
	err                      error
	cfg                      Config
	code, connecting, action string
}

// wraps are the errors that the code makes from two others, by the arguments
// of their fmt.Errorf. Either one could give the code and the sentence: the order
// of knownErrors decides.
func wraps() map[string][]wrapCase {
	const (
		general    = "The VPN could not start. App VPN keeps trying. If it lasts, download the diagnostics in Settings."
		unknown    = "Something went wrong. Try again. If it happens again, download the diagnostics in Settings."
		rules      = "The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center."
		down       = "The request to NordVPN failed. Check the internet connection of your NAS."
		home       = "Your home network uses the same addresses as this VPN. App VPN can't connect from this network."
		public     = "This VPN server gives your NAS a public address, which App VPN refuses. Ask your provider for another file, then replace this one."
		silent     = "The VPN server does not answer. App VPN keeps trying."
		silentFile = "The VPN server does not answer. If it lasts, download a new file from your provider and replace this one."
		lost       = "The VPN connection was lost. App VPN keeps trying."
		unreadable = "Your settings could not be read. Sign in again, then choose your apps again."
		kept       = " Your current connection is kept."
	)
	other := errors.New("exit status 1")
	nord, file := oneApp(), Config{Provider: ProviderOpenVPN}
	two := func(a, b error) error { return fmt.Errorf("%w: %w", a, b) }
	keeps := func(cause error, text string) wrapCase {
		return wrapCase{two(ErrTunnelKept, cause), nord, "tunnel_kept", text, text[:strings.Index(text, ".")+1] + kept}
	}
	ended := func(cause error) error { return two(errClientEnded, cause) }
	return map[string][]wrapCase{
		"ErrRulesFailed, err": {{two(ErrRulesFailed, other), nord, "rules_failed", general, "Your change is saved. " + rules}},
		"ErrRulesRemain, err": {{two(ErrRulesRemain, other), nord, "rules_remain", general,
			"You are signed out, but some apps may stay blocked. App VPN keeps trying to unblock them."}},
		"errNotSaved, err": {{two(errNotSaved, fs.ErrPermission), nord, "", general,
			"Your change could not be saved. The storage of your NAS may be full. Check it, then try again."}},
		"ErrConfigUnreadable, err":       {{two(ErrConfigUnreadable, errNewerConfig), nord, "config_unreadable", general, unknown}},
		"ErrConfigUnreadable, err, berr": {{fmt.Errorf("%w: %w; %w", ErrConfigUnreadable, other, fs.ErrNotExist), nord, "config_unreadable", general, unknown}},
		"args...":                        {{fmt.Errorf("2 network commands failed: %w; %w", other, other), nord, "", general, unknown}},

		// What a reconnection asked by the user may end with.
		"ErrTunnelKept, err": {
			keeps(ErrProviderDown, down),
			keeps(errServerNotFound, "Can't find the server of your WireGuard file. Check the internet connection of your NAS, or replace the file."),
			keeps(ErrNoServer, "No server is available now. App VPN keeps trying."),
			keeps(&rateLimitError{}, "NordVPN received too many requests."),
			keeps(ErrBadCredentials, "NordVPN refused your token. Update it to connect again."),
			keeps(errLoginRefused, "NordVPN refused your token. Update it to connect again."),
			keeps(errLoginMissing, "Your NordVPN username and password are missing. Enter them again in Settings."),
			keeps(errPrivateKeyMissing, "Your NordVPN private key is missing. Enter it again in Settings."),
			keeps(errPrivateKeyInvalid, "This is not a WireGuard private key. Check it, or create a new one at NordVPN."),
			keeps(errNoAccountKey, "NordVPN did not send a key for this account. Check your subscription in your Nord Account, then try again."),
			keeps(errSubscription, "Your NordVPN subscription has expired. Renew it, then try again."),
			keeps(errKeyRefused, "NordVPN did not accept the key of this NAS. Check your subscription, then try again."),
			keeps(errOwnNetwork, "Your home network uses the same addresses as NordVPN's VPN. App VPN can't connect from this network."),
		},
		"errNoHandshake, err": {{two(errNoHandshake, other), nord, "no_handshake", silent, unknown}},

		// The end of the OpenVPN client: the first two are those of openVPNError.
		"errNoHandshake, st.ended": {
			{openVPNError(managementState{ended: errClientEnded}), file, "no_handshake", silentFile, unknown},
			{openVPNError(managementState{ended: ended(errOwnNetwork)}), file, "", home, home},
			{openVPNError(managementState{ended: ended(errPublicAddress)}), file, "", public, unknown},
		},
		"errTunnelLost, st.ended":          {{openVPNError(managementState{ended: errClientEnded, connected: true}), file, "", lost, unknown}},
		"errClientEnded, errOwnNetwork":    {{ended(errOwnNetwork), file, "", home, home}},
		"errClientEnded, errPublicAddress": {{ended(errPublicAddress), file, "", public, unknown}},
		"errClientBroken, err":             {{two(errClientBroken, other), file, "", general, unknown}},

		// A list that cannot be read. The first one is never a known error.
		"err, ErrProviderDown": {{two(other, ErrProviderDown), nord, "provider_down", down, down}},
	}
}

func TestAnErrorMadeFromTwoOthersKeepsItsCodeAndItsSentences(t *testing.T) {
	for args, cases := range wraps() {
		for _, c := range cases {
			if got := errorCode(c.err); got != c.code {
				t.Errorf("%s: %v: code %q, want %q", args, c.err, got, c.code)
			}
			if got := userMessage(c.err, c.cfg); got != c.connecting {
				t.Errorf("%s: %v: connecting %q, want %q", args, c.err, got, c.connecting)
			}
			if got := actionMessage(c.err, c.cfg); got != c.action {
				t.Errorf("%s: %v: action %q, want %q", args, c.err, got, c.action)
			}
		}
	}
}

// A new one must say above what the window shows.
func TestEveryErrorMadeFromTwoOthersIsPinned(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	pinned, found := wraps(), map[string]bool{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || types.ExprString(call.Fun) != "fmt.Errorf" || wrapped(call.Args[0]) < 2 {
				return true
			}
			var args []string
			for _, a := range call.Args[1:] {
				args = append(args, types.ExprString(a))
			}
			key := strings.Join(args, ", ")
			if call.Ellipsis.IsValid() {
				key += "..."
			}
			found[key] = true
			if pinned[key] == nil {
				t.Errorf("%s: fmt.Errorf(..., %s) is not in wraps", path, key)
			}
			return true
		})
	}
	for key := range pinned {
		if !found[key] {
			t.Errorf("no fmt.Errorf(..., %s) any more", key)
		}
	}
}

// wrapped counts the errors that a format wraps, in all its parts.
func wrapped(format ast.Expr) (n int) {
	ast.Inspect(format, func(node ast.Node) bool {
		if lit, ok := node.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			text, _ := strconv.Unquote(lit.Value) // the parser accepted it
			n += strings.Count(text, "%w")
		}
		return true
	})
	return n
}
