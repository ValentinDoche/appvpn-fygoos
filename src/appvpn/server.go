//go:build linux

package appvpn

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"
)

//go:embed ui
var uiFiles embed.FS

const (
	maxBody         = 768 << 10 // an OpenVPN file and its companions, 64 KB each at most, with their line breaks escaped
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
	mux.HandleFunc("POST /api/qbittorrent", a.change(a.qbittorrent))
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
			writeError(w, http.StatusForbidden, err, err.Error())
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

// errorAnswer is the body of every error of the API.
type errorAnswer struct {
	Error      string `json:"error"`
	Code       string `json:"code,omitempty"`
	RetryAfter int    `json:"retryAfter,omitempty"` // seconds, when the provider gave a delay
}

func writeError(w http.ResponseWriter, status int, err error, text string) {
	writeJSON(w, status, errorAnswer{text, errorCode(err), int((retryAfter(err) + time.Second - 1) / time.Second)})
}

// state answers at once. An error counts as no answer in the window: it stops
// trusting the state that it shows, and never shows this sentence.
func (a api) state(w http.ResponseWriter, _ *http.Request) {
	v, err := a.m.CurrentView()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err, "App VPN is not responding. Try again.")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a api) countries(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	list, err := a.m.Countries(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err, a.m.countriesMessage(err))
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

// refuse answers the error of an action. One that has no sentence of its own is
// logged: the window does not show it. Not when the window was closed meanwhile.
func (a api) refuse(w http.ResponseWriter, err error) {
	text := actionMessage(err, a.m.config())
	if text == textUnexplained && !errors.Is(err, context.Canceled) || errors.Is(err, errNotSaved) {
		log.Printf("action: %v", err)
	}
	writeError(w, http.StatusBadRequest, err, text)
}

// change wraps the POST actions: JSON body, answer with the new state.
func (a api) change(action func(*http.Request, json.RawMessage) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body)
		if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
			a.refuse(w, errFileTooLarge) // nothing else is that long
			return
		}
		if err != nil {
			a.refuse(w, errBadRequest)
			return
		}
		if err := action(r, body); err != nil {
			a.refuse(w, err)
			return
		}
		writeJSON(w, http.StatusOK, a.m.View())
	}
}
