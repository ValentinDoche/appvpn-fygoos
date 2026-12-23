//go:build linux

package appvpn

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const testPrefix = "/app/appvpn"

const fygoUID = 990 // stands for the user of the FygoOS gateway

// peer is the process a test server believes is connected.
type peer struct {
	uid    uint32
	socket bool
}

func (p peer) UID(*http.Request) (uint32, bool) { return p.uid, p.socket }

var fromFygoOS = peer{fygoUID, true}

func testServer(t *testing.T, p peer) (*httptest.Server, string) {
	t.Helper()
	apps := t.TempDir()
	m, err := New(Options{StateDir: t.TempDir(), AppsDir: apps, AppName: "appvpn"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(Handler(m, testPrefix, NewAccess(p.UID, []uint32{fygoUID})))
	t.Cleanup(srv.Close)
	return srv, apps
}

// request sends the headers of a change from our page, plus one X-Trim-Isadmin
// per value in admin.
func request(t *testing.T, method, url string, admin ...string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(`{"killSwitch":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", requestedWith)
	for _, v := range admin {
		req.Header.Add(adminHeader, v)
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestTheAPIOnlyAnswersAnAdminInTheFygoOSWindow(t *testing.T) {
	for _, c := range []struct {
		name  string
		peer  peer
		admin []string
		want  int
	}{
		{"FygoOS, admin", fromFygoOS, []string{"true"}, http.StatusOK},
		{"root, admin", peer{0, true}, []string{"true"}, http.StatusOK},
		{"another local user", peer{1000, true}, []string{"true"}, http.StatusForbidden},
		{"not the socket", peer{0, false}, []string{"true"}, http.StatusForbidden},
		{"no admin header", fromFygoOS, nil, http.StatusForbidden},
		{"empty admin header", fromFygoOS, []string{""}, http.StatusForbidden},
		{"non-admin", fromFygoOS, []string{"False"}, http.StatusForbidden},
		{"two admin headers", fromFygoOS, []string{"true", "false"}, http.StatusForbidden},
		{"the same admin header twice", fromFygoOS, []string{"true", "true"}, http.StatusForbidden},
		{"two admin values in one header", fromFygoOS, []string{"true, false"}, http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, _ := testServer(t, c.peer)
			for path, method := range map[string]string{
				testPrefix + "/api/state": http.MethodGet, "/api/state": http.MethodGet,
				"/api/countries": http.MethodGet, "/api/options": http.MethodPost,
				"/api/diagnostics": http.MethodPost,
			} {
				if got := request(t, method, srv.URL+path, c.admin...).StatusCode; got != c.want {
					t.Errorf("%s %s = %d, want %d", method, path, got, c.want)
				}
			}
		})
	}
}

func TestEveryAPIPathIsRefusedToOtherUsers(t *testing.T) {
	srv, _ := testServer(t, peer{1000, true})
	for _, path := range []string{"signin", "signout", "location", "reconnect", "apps", "options", "leaktest", "diagnostics", "unknown"} {
		if got := request(t, http.MethodPost, srv.URL+testPrefix+"/api/"+path, "true").StatusCode; got != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", path, got)
		}
	}
}

func TestChangesWithoutTheCustomHeaderAreRefused(t *testing.T) {
	srv, _ := testServer(t, fromFygoOS)
	for _, path := range []string{"options", "diagnostics"} {
		req, err := http.NewRequest(http.MethodPost, srv.URL+testPrefix+"/api/"+path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(adminHeader, "true")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: code = %d, want 403", path, resp.StatusCode)
		}
	}
}

func TestTheDiagnosticsAreATextFileToDownload(t *testing.T) {
	srv, _ := testServer(t, fromFygoOS)
	resp := request(t, http.MethodPost, srv.URL+testPrefix+"/api/diagnostics", "true")
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(data), "App VPN ") {
		t.Errorf("code %d, err %v, body %s", resp.StatusCode, err, data)
	}
	h := resp.Header
	if !strings.HasPrefix(h.Get("Content-Type"), "text/plain") || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") ||
		h.Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", h)
	}
	if got := request(t, http.MethodGet, srv.URL+testPrefix+"/api/diagnostics", "true").StatusCode; got == http.StatusOK {
		t.Error("a GET is answered: another page could ask for it")
	}
}

func TestTheDiagnosticsOfTheServerHoldNoSecret(t *testing.T) {
	m, _ := fakeManager(t, canaryConfig())
	writeState(t, m.opts.StateDir, logFile, canaryLog())
	m.status = Status{State: StateConnected, Server: canaryHost, DNS: canaryDNS, PublicIP: "198.51.100.9"}
	m.tunnel = &liveTunnel{TunnelConfig: canaryTunnel()}
	m.leak = &LeakResult{IP: canaryHomeIP, HomeIP: true}
	text := m.Diagnostics(canaryCommands)
	expectNoCanary(t, text)
	for _, want := range []string{"State: connected", "Server: <vpn-server>", "Apps: mine", "<home-ip>"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q missing in:\n%s", want, text)
		}
	}
}

func TestTheDiagnosticsShowTheAttemptAndTheNextOne(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	m.status = Status{State: StateError, Attempt: 4, RetryAt: time.Date(2026, 12, 23, 10, 11, 12, 0, time.Local)}
	text := m.Diagnostics(canaryCommands)
	for _, want := range []string{"State: error\n", "Attempt: 4\n", "Next attempt: 2026/12/23 10:11:12\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q missing in:\n%s", want, text)
		}
	}
}

func TestEachRefusedPeerIsLoggedOnce(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	uid := uint32(1000)
	a := NewAccess(func(*http.Request) (uint32, bool) { return uid, true }, nil)
	r := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	for range 3 {
		a.authorize(r) //nolint:errcheck // only the log matters
	}
	if got := strings.Count(out.String(), "refused socket peer uid=1000\n"); got != 1 {
		t.Errorf("logged %d times, want once:\n%s", got, out.String())
	}
	for range 100 {
		uid++
		a.authorize(r) //nolint:errcheck // only the log matters
	}
	if got := strings.Count(out.String(), "\n"); got != maxRefusalLogs {
		t.Errorf("%d lines, want at most %d", got, maxRefusalLogs)
	}
}

func TestUIDListsAreParsed(t *testing.T) {
	for list, want := range map[string][]uint32{"": nil, " ": nil, "0": {0}, "0, 123": {0, 123}} {
		if got, err := ParseUIDs(list); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %v %v, want %v", list, got, err, want)
		}
	}
	for _, list := range []string{"root", "1,", "-1", "4294967296"} {
		if got, err := ParseUIDs(list); err == nil {
			t.Errorf("%q accepted: %v", list, got)
		}
	}
}

func TestStateIsReadableWithAndWithoutPrefix(t *testing.T) {
	srv, apps := testServer(t, fromFygoOS)
	if err := os.MkdirAll(filepath.Join(apps, "qbittorrent-nox", "var"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apps, "qbittorrent-nox", "manifest"), []byte("display_name=qBittorrent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{testPrefix + "/api/state", "/api/state"} {
		resp := request(t, http.MethodGet, srv.URL+path, "true")
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, err)
		}
		body := string(data)
		if os.Getuid() != 0 && !strings.Contains(body, `"title":"qBittorrent"`) {
			t.Errorf("%s: app missing in %s", path, body)
		}
		if !strings.Contains(body, `"canEdit":true`) {
			t.Errorf("%s: canEdit should be true for an admin", path)
		}
	}
}

func TestEveryResponseHasTheSecurityHeaders(t *testing.T) {
	srv, _ := testServer(t, fromFygoOS)
	for path, want := range map[string]int{
		testPrefix:                http.StatusMovedPermanently,
		testPrefix + "/":          http.StatusOK,
		testPrefix + "/app.js":    http.StatusOK,
		testPrefix + "/none":      http.StatusNotFound,
		testPrefix + "/api/state": http.StatusForbidden, // no admin header
	} {
		resp := request(t, http.MethodGet, srv.URL+path)
		if resp.StatusCode != want {
			t.Errorf("%s: code %d, want %d", path, resp.StatusCode, want)
		}
		csp := resp.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'self'") {
			t.Errorf("%s: CSP %q", path, csp)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers %v", path, resp.Header)
		}
	}
}

// A missing or refused module leaves the window empty, with nothing in the log.
func TestEveryScriptOfThePageIsServedAsJavaScript(t *testing.T) {
	srv, _ := testServer(t, fromFygoOS)
	get := func(name string) (body, kind string) {
		t.Helper()
		resp := request(t, http.MethodGet, srv.URL+testPrefix+"/"+name)
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: code %d, err %v", name, resp.StatusCode, err)
		}
		return string(data), resp.Header.Get("Content-Type")
	}
	page, _ := get("")
	entry := regexp.MustCompile(`<script type="module" src="([^"]+)"></script>`).FindStringSubmatch(page)
	if entry == nil {
		t.Fatalf("no module in the page:\n%s", page)
	}
	imports := regexp.MustCompile(`(?m)^import\b[^"]*"([^"]+)";$`)
	found := []string{entry[1]}
	for i := 0; i < len(found); i++ {
		code, kind := get(found[i])
		if !strings.HasPrefix(kind, "text/javascript") {
			t.Errorf("%s: type %q", found[i], kind)
		}
		for _, m := range imports.FindAllStringSubmatch(code, -1) {
			name := path.Clean(m[1])
			if !strings.HasPrefix(m[1], "./") {
				t.Errorf("%s imports %q: only our own files", found[i], m[1])
			} else if !slices.Contains(found, name) {
				found = append(found, name)
			}
		}
	}
	files, err := uiFiles.ReadDir("ui")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".js") && !slices.Contains(found, f.Name()) {
			t.Errorf("%s is never imported", f.Name())
		}
	}
}

func TestOurOwnAppIsNotListed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("files created by root are owned by root")
	}
	apps := t.TempDir()
	if err := os.MkdirAll(filepath.Join(apps, "mine", "var"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(apps, "appvpn", "var"), 0o755); err != nil {
		t.Fatal(err)
	}
	list, err := listApps(apps, "appvpn")
	if err != nil || len(list) != 1 || list[0].Name != "mine" || list[0].UID != os.Getuid() {
		t.Errorf("apps = %+v, want only mine", list)
	}
}

func TestDockerAppsAreMarked(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if usesDocker(dir) {
		t.Error("no resource file: not Docker")
	}
	resource := `{"docker-project":{"projects":[{"name":"x","path":"docker"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "config", "resource"), []byte(resource), 0o644); err != nil {
		t.Fatal(err)
	}
	if !usesDocker(dir) {
		t.Error("docker-project: Docker")
	}
}

func TestAppTitlesAreTranslatedFromI18n(t *testing.T) {
	dir := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "a", "manifest"), "display_name=\"${common.display_name}\"\n")
	write(filepath.Join(dir, "a", "i18n", "en-US"), "[common]\ndisplay_name=\"Tailscale\"\n")
	write(filepath.Join(dir, "b", "manifest"), "display_name=${common.displayName}\n")
	write(filepath.Join(dir, "c", "manifest"), "display_name=Sonarr\n")
	for name, want := range map[string]string{"a": "Tailscale", "b": "b", "c": "Sonarr", "d": "d"} {
		if got := appTitle(filepath.Join(dir, name), name); got != want {
			t.Errorf("%s: title %q, want %q", name, got, want)
		}
	}
}

func TestARateLimitIsExplainedToTheUser(t *testing.T) {
	err := fmt.Errorf("NordVPN: %w", &rateLimitError{time.Minute})
	for _, text := range []string{actionMessage(err), userMessage(err)} {
		if !strings.HasPrefix(text, "The provider asks to wait") {
			t.Errorf("message %q", text)
		}
	}
}
