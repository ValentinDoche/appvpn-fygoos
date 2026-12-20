//go:build linux

package appvpn

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

//go:embed ui
var uiFiles embed.FS

const (
	maxBody         = 64 << 10 // a WireGuard file fits easily
	requestedWith   = "appvpn" // X-Requested-With on changes: forces a CORS preflight cross-site
	contentSecurity = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
		"connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'none'"
)

// Handler serves the UI and the API under prefix (with or without it: the
// gateway may strip it). fromSocket tells whether a request came through the
// FygoOS window; only those, from an admin, may change anything.
func Handler(m *Manager, prefix string, fromSocket func(*http.Request) bool) http.Handler {
	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		panic(err) // the ui folder is embedded at build time
	}
	a := api{m: m, fromSocket: fromSocket}
	mux := http.NewServeMux()
	mux.Handle("GET /", uiHandler(http.FileServerFS(ui)))
	mux.HandleFunc("GET /api/state", a.state)
	mux.HandleFunc("GET /api/countries", a.countries)
	mux.HandleFunc("POST /api/signin", a.change(a.signIn))
	mux.HandleFunc("POST /api/signout", a.change(a.signOut))
	mux.HandleFunc("POST /api/location", a.change(a.location))
	mux.HandleFunc("POST /api/reconnect", a.change(a.reconnect))
	mux.HandleFunc("POST /api/apps", a.change(a.app))
	mux.HandleFunc("POST /api/options", a.change(a.options))
	mux.HandleFunc("POST /api/leaktest", a.change(a.leakTest))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == prefix {
			http.Redirect(w, r, prefix+"/", http.StatusMovedPermanently)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
		if r2.URL.Path == "" {
			r2.URL.Path = "/"
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r2)
	})
}

func uiHandler(files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Revalidate every time: a new package must not run with an old app.js.
		w.Header().Set("Cache-Control", "no-cache")
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Content-Security-Policy", contentSecurity)
		}
		files.ServeHTTP(w, r)
	})
}

type api struct {
	m          *Manager
	fromSocket func(*http.Request) bool
}

// canEdit: through the FygoOS window, and not from a user FygoOS reports as
// a non-admin.
func (a api) canEdit(r *http.Request) bool {
	if !a.fromSocket(r) {
		return false
	}
	switch strings.ToLower(r.Header.Get("X-Trim-Isadmin")) {
	case "0", "false", "no":
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v) //nolint:errcheck // the client may be gone
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (a api) state(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.m.View(a.canEdit(r)))
}

func (a api) countries(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	list, err := a.m.Countries(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Cannot load the locations from the provider.")
		return
	}
	if list == nil {
		list = []Country{}
	}
	writeJSON(w, http.StatusOK, list)
}

// change wraps the POST actions: FygoOS window and admin only, JSON body,
// answer with the new state.
func (a api) change(action func(*http.Request, json.RawMessage) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Requested-With") != requestedWith {
			writeError(w, http.StatusForbidden, "Missing X-Requested-With header.")
			return
		}
		if !a.canEdit(r) {
			writeError(w, http.StatusForbidden, "Open App VPN from the FygoOS desktop, as an admin, to make changes.")
			return
		}
		var body json.RawMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "Bad request.")
			return
		}
		if err := action(r, body); err != nil {
			writeError(w, http.StatusBadRequest, actionMessage(err))
			return
		}
		writeJSON(w, http.StatusOK, a.m.View(true))
	}
}

// actionMessage turns an error from a user action into a sentence.
func actionMessage(err error) string {
	switch {
	case errors.Is(err, ErrBadCredentials):
		return "The provider refused these credentials."
	case errors.Is(err, ErrProviderDown):
		return "Cannot reach the provider. Check the NAS's internet connection."
	case errors.Is(err, ErrInvalidWireGuard):
		return "This WireGuard file can't be used: " + err.Error() + "."
	case errors.Is(err, ErrUnknownProvider):
		return "This provider is not supported yet."
	case errors.Is(err, ErrUnknownApp):
		return "This app is not installed."
	case errors.Is(err, ErrDockerApp):
		return "Apps that run in Docker cannot use the VPN yet."
	case errors.Is(err, ErrBadLocation):
		return "Unknown location."
	default:
		return "Something went wrong: " + err.Error()
	}
}
