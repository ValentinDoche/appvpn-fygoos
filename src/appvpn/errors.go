package appvpn

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Errors for requests the UI should not send.
var (
	ErrBadLocation = errors.New("bad location")
	ErrUnknownApp  = errors.New("unknown app")
	ErrSignInFirst = errors.New("the saved settings cannot be read: sign in first")
	ErrDockerApp   = errors.New("Docker apps cannot use the VPN")
	// The change is saved, and the periodic check applies it again.
	ErrRulesFailed = errors.New("the network rules could not be applied")
	ErrRulesRemain = errors.New("the network rules could not all be removed")
	errNotSaved    = errors.New("save settings")
)

// How a connection ends.
var (
	errNoHandshake = errors.New("the server does not answer")
	errTunnelLost  = errors.New("the tunnel was lost")
	// ErrTunnelKept: no server was found for a reconnection asked by the user, so
	// the tunnel in place stays.
	ErrTunnelKept = errors.New("the current connection is kept")
)

// providerError is a request that a provider refused or did not answer: its
// sentence names the provider that was asked, not the current one.
type providerError struct {
	provider string
	err      error
}

func (e *providerError) Error() string { return e.err.Error() }
func (e *providerError) Unwrap() error { return e.err }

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

// sentence is what the window says of an error.
type sentence func(err error, cfg Config) string

// knownError is a row of knownErrors.
type knownError struct {
	is   error  // nil: any fileError
	code string // "" when it adds none; else a class, noCode or fileCode
	// connecting is what the state says when a connection fails, action what the
	// answer to an action of the user says. nil: nothing of its own.
	connecting, action sentence
}

const (
	noCode   = "-"    // no class, not even the one of an error that comes with it
	fileCode = "file" // the one of the fileError
)

func (k knownError) matches(err error) bool {
	if k.is == nil {
		_, ok := errors.AsType[*fileError](err)
		return ok
	}
	return errors.Is(err, k.is)
}

// knownErrors lists the errors that the window tells apart. The order counts: an
// error may wrap another one. The first row that matches and has what is asked
// for, code or sentence, gives it.
func knownErrors() []knownError {
	// The same sentence for a connection and for an action.
	both := func(is error, code string, s sentence) knownError { return knownError{is, code, s, s} }
	connecting := func(is error, code string, s sentence) knownError { return knownError{is, code, s, nil} }
	action := func(is error, code string, s sentence) knownError { return knownError{is, code, nil, s} }
	return []knownError{
		// These come with their cause.
		action(ErrTunnelKept, codeTunnelKept, sayTunnelKept),
		action(ErrRulesFailed, codeRulesFailed, say("Your change is saved. "+textRulesFailed)),
		action(ErrRulesRemain, codeRulesRemain, say(textRulesRemain)),

		both(nil, fileCode, sayFile),
		both(errNoAccountKey, "", // of provider_nordvpn.go only
			say("NordVPN did not send a key for this account. Check your subscription in your Nord Account, then try again.")),
		both(errSubscription, "", sayName("Your ", " subscription has expired. Renew it, then try again.")),
		both(errKeyRefused, "", sayName("", " did not accept the key of this NAS. Check your subscription, then try again.")),
		both(errLoginNeeded, codeLoginNeeded, say("This file needs a username and password.")),
		// What the server of a file does. noCode: a silent server has one, which would
		// hide the reason at the next attempts.
		connecting(errSecondFactor, "",
			say("The VPN server asks for a code besides your password, which App VPN can't give. Ask your provider for a file that does not need one.")),
		connecting(errServerCompresses, noCode,
			say("This VPN server uses compression, which App VPN refuses. Ask your provider for a file without it, then replace this one.")),
		connecting(errPublicAddress, noCode,
			say("This VPN server gives your NAS a public address, which App VPN refuses. Ask your provider for another file, then replace this one.")),
		both(errOwnNetwork, noCode, sayOwnNetwork),
		action(errPortRefused, codePortRefused, nil), // the sentences of these two: portMessage
		action(errPortUnusable, codePortUnusable, nil),
		action(errAddressForm, codeInvalidAddress, say("Enter an address and a port, such as 127.0.0.1:8080.")),
		action(errAddressAway, codeInvalidAddress, say("This address is not the one of your NAS. Use 127.0.0.1 with the port of qBittorrent.")),

		// These wrap ErrBadCredentials, which gives what they leave out.
		both(errLoginUnusable, "", say("OpenVPN can't use this username or password. Each has 127 characters at most, on one line.")),
		connecting(errServerRefusedLogin, "",
			say("The VPN server refused your username or password. They may differ from those of your account. Update your password to connect again.")),
		connecting(errLoginMissing, "", sayLoginMissing),
		both(errPrivateKeyMissing, "", sayName("Your ", " private key is missing. Enter it again in Settings.")),
		both(errPrivateKeyInvalid, codeInvalidKey, sayName("This is not a WireGuard private key. Check it, or create a new one at ", ".")),
		{ErrBadCredentials, codeBadCredentials, sayRefused, sayNotTaken},

		{ErrRateLimited, codeRateLimited, sayName("", textRateLimited), sayRateLimited}, // the window adds the time of the next try to the first one

		both(errServerNotFound, "", sayServerNotFound), // wraps the next one
		both(ErrProviderDown, codeProviderDown, sayName("The request to ", " failed. Check the internet connection of your NAS.")),
		both(ErrNoServer, codeNoServer, sayNoServer),
		both(ErrUnknownProvider, codeBadRequest, say(textUnknownVPN)), // saved by a newer version
		connecting(errTunnelLost, "", say("The VPN connection was lost. App VPN keeps trying.")),
		connecting(errNoHandshake, codeNoHandshake, sayNoHandshake),

		action(ErrInvalidWireGuard, codeInvalidFile, nil),
		action(ErrSignInFirst, codeConfigUnreadable, say("Your settings could not be read. Sign in again first.")),
		action(ErrConfigUnreadable, codeConfigUnreadable, nil),
		action(ErrUnknownApp, codeBadRequest, say("This app can't use the VPN now. Reload the window.")),
		action(ErrDockerApp, codeBadRequest, say("Docker apps can't use the VPN yet. Choose another app.")),
		action(ErrBadLocation, codeBadRequest, say("This location does not exist. Choose another one.")),
		action(errNotSaved, "", say("Your change could not be saved. The storage of your NAS may be full. Check it, then try again.")),
		action(errBadRequest, codeBadRequest, say(textBadRequest)),
		action(errNoRequestedWith, codeBadRequest, nil), // its text is the sentence, see access.go
	}
}

// errorCode is the class of an error, "" when the window has nothing special to
// do about it.
func errorCode(err error) string {
	for _, k := range knownErrors() {
		if k.code == "" || !k.matches(err) {
			continue
		}
		switch k.code {
		case noCode:
			return ""
		case fileCode:
			file, _ := errors.AsType[*fileError](err)
			return file.code
		}
		return k.code
	}
	return ""
}

// userMessage turns the error of a connection into a sentence. The error itself
// goes to the log only.
func userMessage(err error, cfg Config) string {
	for _, k := range knownErrors() {
		if k.connecting != nil && k.matches(err) {
			return k.connecting(err, cfg)
		}
	}
	return textUnexplainedVPN
}

// actionMessage turns the error of an action of the user into a sentence:
// textUnexplained when it is not one we know.
func actionMessage(err error, cfg Config) string {
	cfg = askedConfig(err, cfg)
	for _, k := range knownErrors() {
		if k.action != nil && k.matches(err) {
			return k.action(err, cfg)
		}
	}
	return textUnexplained
}

// say is a sentence that never changes.
func say(text string) sentence {
	return func(error, Config) string { return text }
}

// sayName is a sentence with the name of the provider.
func sayName(before, after string) sentence {
	return func(_ error, cfg Config) string { return before + cfg.providerName() + after }
}

func sayFile(err error, _ Config) string {
	file, _ := errors.AsType[*fileError](err)
	return file.text
}

func sayTunnelKept(err error, cfg Config) string {
	cause, _, _ := strings.Cut(userMessage(err, cfg), ". ")
	return strings.TrimSuffix(cause, ".") + ". Your current connection is kept."
}

func sayOwnNetwork(_ error, cfg Config) string {
	whose := "this VPN"
	if !cfg.asksFile() {
		whose = cfg.providerName() + "'s VPN"
	}
	return "Your home network uses the same addresses as " + whose + ". App VPN can't connect from this network."
}

func sayLoginMissing(_ error, cfg Config) string {
	if cfg.asksOpenVPN() {
		return "The username and password of your OpenVPN file are missing. Enter them again in Settings."
	}
	return "Your " + cfg.providerName() + textLoginMissing
}

func sayRefused(_ error, cfg Config) string {
	if cfg.asksLogin() {
		return cfg.providerName() + textLoginRefused
	}
	return cfg.providerName() + textTokenRefused
}

func sayNotTaken(_ error, cfg Config) string {
	if cfg.asksLogin() {
		return cfg.providerName() + textLoginNotTaken
	}
	return cfg.providerName() + textTokenNotTaken
}

func sayRateLimited(err error, cfg Config) string {
	when := "later"
	if after := retryAfter(err); after > 0 {
		when = "in " + duration(after)
	}
	return cfg.providerName() + textRateLimited + " Try again " + when + "."
}

func sayServerNotFound(_ error, cfg Config) string {
	file := "WireGuard"
	if cfg.asksOpenVPN() {
		file = "OpenVPN"
	}
	return "Can't find the server of your " + file + " file. Check the internet connection of your NAS, or replace the file."
}

func sayNoServer(_ error, cfg Config) string {
	if cfg.Country == "" {
		return "No server is available now. App VPN keeps trying."
	}
	return "No server is available in this location. Choose another location."
}

func sayNoHandshake(_ error, cfg Config) string {
	switch {
	case cfg.asksFile():
		return "The VPN server does not answer. If it lasts, download a new file from your provider and replace this one."
	case cfg.asksKey(): // a key that the provider deleted gets no other answer
		return "The VPN server does not answer. If it lasts, your private key may be wrong or deleted. Create a new one at " +
			cfg.providerName() + ", then update it."
	}
	return "The VPN server does not answer. App VPN keeps trying."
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
		return name + " refused your username or password. Update your password."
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
