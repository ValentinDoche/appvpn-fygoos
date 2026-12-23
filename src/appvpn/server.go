//go:build linux

package appvpn

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

//go:embed ui
var uiFiles embed.FS

const (
	maxBody         = 64 << 10 // a WireGuard file fits easily
	contentSecurity = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
		"connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'none'; frame-ancestors 'self'"
)

// Handler serves the UI and the API under prefix (with or without it: the
// gateway may strip it). The page is public; every API request must pass
// access.
func Handler(m *Manager, prefix string, access *Access) http.Handler {
	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		panic(err) // the ui folder is embedded at build time
	}
	a := api{m: m}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", a.state)
	mux.HandleFunc("GET /api/countries", a.countries)
	mux.HandleFunc("POST /api/signin", a.change(a.signIn))
	mux.HandleFunc("POST /api/signout", a.change(a.signOut))
	mux.HandleFunc("POST /api/location", a.change(a.location))
	mux.HandleFunc("POST /api/reconnect", a.change(a.reconnect))
	mux.HandleFunc("POST /api/apps", a.change(a.app))
	mux.HandleFunc("POST /api/options", a.change(a.options))
	mux.HandleFunc("POST /api/leaktest", a.change(a.leakTest))
	mux.HandleFunc("POST /api/diagnostics", a.diagnostics)
	guarded := authorized(access, mux)

	root := http.NewServeMux()
	root.Handle("GET /", uiHandler(http.FileServerFS(ui)))
	root.Handle("GET /api/", guarded)
	root.Handle("POST /api/", guarded)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurity)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.URL.Path == prefix {
			http.Redirect(w, r, prefix+"/", http.StatusMovedPermanently)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
		if r2.URL.Path == "" {
			r2.URL.Path = "/"
		}
		root.ServeHTTP(w, r2)
	})
}

func uiHandler(files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Revalidate every time: a new package must not run with an old app.js.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}

// authorized passes only the requests access allows to next.
func authorized(access *Access, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := access.authorize(r); err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		next.ServeHTTP(w, r)
	})
}

// api holds the handlers behind authorized.
type api struct{ m *Manager }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v) //nolint:errcheck // the client may be gone
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (a api) state(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.m.View(true))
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

// diagnostics answers a text file to send with a bug report. It changes
// nothing: it is a POST so that only our own page can ask for it.
func (a api) diagnostics(w http.ResponseWriter, _ *http.Request) {
	text := a.m.Diagnostics(output)
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="appvpn-diagnostics.txt"`)
	h.Set("Cache-Control", "no-store")
	io.WriteString(w, text) //nolint:errcheck // the client may be gone
}

// change wraps the POST actions: JSON body, answer with the new state.
func (a api) change(action func(*http.Request, json.RawMessage) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
	case errors.Is(err, ErrTunnelKept):
		return userMessage(err) + " The current connection is kept."
	case errors.Is(err, ErrBadCredentials):
		return "The provider refused these credentials."
	case errors.Is(err, ErrRateLimited):
		return "The provider asks to wait. Try again in a few minutes."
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
	case errors.Is(err, ErrRulesFailed):
		return "The change is saved, but the protection rules could not be applied. App VPN keeps trying."
	case errors.Is(err, ErrRulesRemain):
		return "Signed out, but some protection rules could not be removed: apps may stay blocked. App VPN keeps trying."
	case errors.Is(err, ErrBadLocation):
		return "Unknown location."
	default:
		return "Something went wrong: " + err.Error()
	}
}
