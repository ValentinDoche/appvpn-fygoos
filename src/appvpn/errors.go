//go:build linux

package appvpn

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Classes of the errors shown in the window, which never compares sentences.
const (
	codeBadCredentials   = "bad_credentials"
	codeInvalidKey       = "invalid_key"
	codeRateLimited      = "rate_limited"
	codeProviderDown     = "provider_down"
	codeNoServer         = "no_server"
	codeNoHandshake      = "no_handshake"
	codeRulesFailed      = "rules_failed"
	codeRulesRemain      = "rules_remain"
	codeConfigUnreadable = "config_unreadable"
	codeTunnelKept       = "tunnel_kept"
	codeBadRequest       = "bad_request"
	codeLoginNeeded      = "login_needed" // the OpenVPN file needs a user name and a password
	codePortRefused      = "port_refused"
	codePortUnusable     = "port_unusable"
	codeInvalidAddress   = "invalid_address" // of the web interface of qBittorrent
)

// The sentences of design/COPY.md used in several places. Some start with the
// name of the provider.
const (
	textBadRequest     = "App VPN did not understand this request. Reload the window, then try again."
	textUnknownVPN     = "This provider is not supported. Choose another one."
	textConfigLost     = "Your settings could not be read. Sign in again, then choose your apps again."
	textRateLimited    = " received too many requests."
	textRulesFailed    = "The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center."
	textRulesRemain    = "You are signed out, but some apps may stay blocked. App VPN keeps trying to unblock them."
	textLoginNotTaken  = " did not accept this username or password. Check both, then try again."
	textLoginMissing   = " username and password are missing. Enter them again in Settings."
	textLoginRefused   = " refused your username or password. Update your password to connect again."
	textTokenNotTaken  = " did not accept this token. Check it or create a new one."
	textTokenRefused   = " refused your token. Update it to connect again."
	textUnexplained    = "Something went wrong. Try again. If it happens again, download the diagnostics in Settings."
	textUnexplainedVPN = "The VPN could not start. App VPN keeps trying. If it lasts, download the diagnostics in Settings."
)

// errorCode is the class of an error, "" when the window has nothing special to
// do about it. The order counts: an error may wrap another one.
func errorCode(err error) string {
	var file *fileError
	switch {
	case errors.Is(err, ErrTunnelKept):
		return codeTunnelKept
	case errors.Is(err, ErrRulesFailed):
		return codeRulesFailed
	case errors.Is(err, ErrRulesRemain):
		return codeRulesRemain
	case errors.As(err, &file):
		return file.code
	case errors.Is(err, errLoginNeeded):
		return codeLoginNeeded
	case errors.Is(err, errServerCompresses), errors.Is(err, errPublicAddress), errors.Is(err, errOwnNetwork): // a silent server too, for the next attempts
		return ""
	case errors.Is(err, errPortRefused):
		return codePortRefused
	case errors.Is(err, errPortUnusable):
		return codePortUnusable
	case errors.Is(err, errAddressForm), errors.Is(err, errAddressAway):
		return codeInvalidAddress
	case errors.Is(err, errPrivateKeyInvalid): // before the class that it wraps
		return codeInvalidKey
	case errors.Is(err, ErrBadCredentials):
		return codeBadCredentials
	case errors.Is(err, ErrRateLimited):
		return codeRateLimited
	case errors.Is(err, ErrProviderDown):
		return codeProviderDown
	case errors.Is(err, ErrNoServer):
		return codeNoServer
	case errors.Is(err, errNoHandshake):
		return codeNoHandshake
	case errors.Is(err, ErrInvalidWireGuard):
		return codeInvalidFile
	case errors.Is(err, ErrSignInFirst), errors.Is(err, ErrConfigUnreadable):
		return codeConfigUnreadable
	case errors.Is(err, errBadRequest), errors.Is(err, errNoRequestedWith), errors.Is(err, ErrUnknownApp),
		errors.Is(err, ErrDockerApp), errors.Is(err, ErrBadLocation), errors.Is(err, ErrUnknownProvider):
		return codeBadRequest
	}
	return ""
}

// userMessage turns the error of a connection into a sentence. The error itself
// goes to the log only.
func userMessage(err error, cfg Config) string {
	var file *fileError
	switch {
	case errors.As(err, &file):
		return file.text
	case errors.Is(err, errNoAccountKey): // of provider_nordvpn.go only
		return "NordVPN did not send a key for this account. Check your subscription in your Nord Account, then try again."
	case errors.Is(err, errSubscription):
		return "Your " + cfg.providerName() + " subscription has expired. Renew it, then try again."
	case errors.Is(err, errKeyRefused):
		return cfg.providerName() + " did not accept the key of this NAS. Check your subscription, then try again."
	case errors.Is(err, errLoginNeeded):
		return "This file needs a username and password."
	case errors.Is(err, errLoginUnusable):
		return "OpenVPN can't use this username or password. Each has 127 characters at most, on one line."
	case errors.Is(err, errServerRefusedLogin):
		return "The VPN server refused your username or password. They may differ from those of your account. Update your password to connect again."
	case errors.Is(err, errSecondFactor):
		return "The VPN server asks for a code besides your password, which App VPN can't give. Ask your provider for a file that does not need one."
	case errors.Is(err, errServerCompresses):
		return "This VPN server uses compression, which App VPN refuses. Ask your provider for a file without it, then replace this one."
	case errors.Is(err, errPublicAddress):
		return "This VPN server gives your NAS a public address, which App VPN refuses. Ask your provider for another file, then replace this one."
	case errors.Is(err, errLoginMissing) && cfg.asksOpenVPN():
		return "The username and password of your OpenVPN file are missing. Enter them again in Settings."
	case errors.Is(err, errLoginMissing):
		return "Your " + cfg.providerName() + textLoginMissing
	case errors.Is(err, errPrivateKeyMissing):
		return "Your " + cfg.providerName() + " private key is missing. Enter it again in Settings."
	case errors.Is(err, errPrivateKeyInvalid):
		return "This is not a WireGuard private key. Check it, or create a new one at " + cfg.providerName() + "."
	case errors.Is(err, errOwnNetwork) && cfg.asksFile():
		return "Your home network uses the same addresses as this VPN. App VPN can't connect from this network."
	case errors.Is(err, errOwnNetwork):
		return "Your home network uses the same addresses as " + cfg.providerName() + "'s VPN. App VPN can't connect from this network."
	case errors.Is(err, ErrBadCredentials) && cfg.asksLogin():
		return cfg.providerName() + textLoginRefused
	case errors.Is(err, ErrBadCredentials):
		return cfg.providerName() + textTokenRefused
	case errors.Is(err, ErrRateLimited):
		return cfg.providerName() + textRateLimited // the window adds the time of the next try
	case errors.Is(err, errServerNotFound) && cfg.asksOpenVPN():
		return "Can't find the server of your OpenVPN file. Check the internet connection of your NAS, or replace the file."
	case errors.Is(err, errServerNotFound):
		return "Can't find the server of your WireGuard file. Check the internet connection of your NAS, or replace the file."
	case errors.Is(err, ErrProviderDown):
		return "The request to " + cfg.providerName() + " failed. Check the internet connection of your NAS."
	case errors.Is(err, ErrNoServer) && cfg.Country == "":
		return "No server is available now. App VPN keeps trying."
	case errors.Is(err, ErrNoServer):
		return "No server is available in this location. Choose another location."
	case errors.Is(err, ErrUnknownProvider): // saved by a newer version
		return textUnknownVPN
	case errors.Is(err, errTunnelLost):
		return "The VPN connection was lost. App VPN keeps trying."
	case errors.Is(err, errNoHandshake) && cfg.asksFile():
		return "The VPN server does not answer. If it lasts, download a new file from your provider and replace this one."
	case errors.Is(err, errNoHandshake) && cfg.asksKey(): // a key that the provider deleted gets no other answer
		return "The VPN server does not answer. If it lasts, your private key may be wrong or deleted. Create a new one at " +
			cfg.providerName() + ", then update it."
	case errors.Is(err, errNoHandshake):
		return "The VPN server does not answer. App VPN keeps trying."
	}
	return textUnexplainedVPN
}

// portMessage turns the error of a request for a port into a sentence.
func portMessage(err error, cfg Config) string {
	name := cfg.providerName()
	switch {
	case errors.Is(err, errPortUnusable):
		return name + " gave only ports that your NAS can't use. App VPN keeps trying."
	case errors.Is(err, errSubscription):
		return userMessage(err, cfg)
	case errors.Is(err, ErrBadCredentials):
		return name + " refused your username or password, so App VPN has no port. Update your password in Settings."
	case errors.Is(err, ErrRateLimited):
		return name + textRateLimited + " App VPN asks for a port again later."
	case errors.Is(err, ErrProviderDown):
		return name + " did not answer when asked for a port. App VPN keeps trying."
	}
	return name + " refused to give a port. App VPN keeps trying."
}

// askedConfig is cfg with the provider that the failed request asked, if any.
func askedConfig(err error, cfg Config) Config {
	if asked := (*providerError)(nil); errors.As(err, &asked) {
		cfg.Provider = asked.provider
	}
	return cfg
}

// actionMessage turns the error of an action of the user into a sentence:
// textUnexplained when it is not one we know.
func actionMessage(err error, cfg Config) string {
	cfg = askedConfig(err, cfg)
	var file *fileError
	switch {
	case errors.Is(err, ErrTunnelKept):
		cause, _, _ := strings.Cut(userMessage(err, cfg), ". ")
		return strings.TrimSuffix(cause, ".") + ". Your current connection is kept."
	case errors.Is(err, ErrRulesFailed):
		return "Your change is saved. " + textRulesFailed
	case errors.Is(err, ErrRulesRemain):
		return textRulesRemain
	case errors.Is(err, errPrivateKeyMissing), errors.Is(err, errPrivateKeyInvalid),
		errors.Is(err, errLoginNeeded), errors.Is(err, errLoginUnusable):
		return userMessage(err, cfg)
	case errors.Is(err, ErrBadCredentials) && cfg.asksLogin():
		return cfg.providerName() + textLoginNotTaken
	case errors.Is(err, ErrBadCredentials):
		return cfg.providerName() + textTokenNotTaken
	case errors.Is(err, ErrRateLimited) && retryAfter(err) > 0:
		return cfg.providerName() + textRateLimited + " Try again in " + duration(retryAfter(err)) + "."
	case errors.Is(err, ErrRateLimited):
		return cfg.providerName() + textRateLimited + " Try again later."
	case errors.As(err, &file), errors.Is(err, errNoAccountKey), errors.Is(err, errSubscription), errors.Is(err, errKeyRefused),
		errors.Is(err, errOwnNetwork), errors.Is(err, ErrProviderDown), errors.Is(err, ErrNoServer):
		return userMessage(err, cfg)
	case errors.Is(err, ErrUnknownProvider):
		return textUnknownVPN
	case errors.Is(err, ErrUnknownApp):
		return "This app can't use the VPN now. Reload the window."
	case errors.Is(err, ErrDockerApp):
		return "Docker apps can't use the VPN yet. Choose another app."
	case errors.Is(err, ErrBadLocation):
		return "This location does not exist. Choose another one."
	case errors.Is(err, ErrSignInFirst):
		return "Your settings could not be read. Sign in again first."
	case errors.Is(err, errAddressForm):
		return "Enter an address and a port, such as 127.0.0.1:8080."
	case errors.Is(err, errAddressAway):
		return "This address is not the one of your NAS. Use 127.0.0.1 with the port of qBittorrent."
	case errors.Is(err, errNotSaved):
		return "Your change could not be saved. The storage of your NAS may be full. Check it, then try again."
	case errors.Is(err, errBadRequest):
		return textBadRequest
	}
	return textUnexplained
}

// duration is written as in the window: "12 s", "4 min", "2 min 10 s".
func duration(d time.Duration) string {
	s := int((d + time.Second - 1) / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s%60 == 0:
		return fmt.Sprintf("%d min", s/60)
	}
	return fmt.Sprintf("%d min %d s", s/60, s%60)
}

// errorAnswer is the body of every error of the API.
type errorAnswer struct {
	Error      string `json:"error"`
	Code       string `json:"code,omitempty"`
	RetryAfter int    `json:"retryAfter,omitempty"` // seconds, when the provider gave a delay
}

func writeError(w http.ResponseWriter, status int, err error, text string) {
	writeJSON(w, status, errorAnswer{text, errorCode(err), int((retryAfter(err) + time.Second - 1) / time.Second)})
}
