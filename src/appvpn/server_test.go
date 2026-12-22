//go:build linux

package appvpn

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testPrefix = "/app/appvpn"

func testServer(t *testing.T, socket bool) (*httptest.Server, string) {
	t.Helper()
	apps := t.TempDir()
	m, err := New(Options{StateDir: t.TempDir(), AppsDir: apps, AppName: "appvpn"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(Handler(m, testPrefix, func(*http.Request) bool { return socket }))
	t.Cleanup(srv.Close)
	return srv, apps
}

func post(t *testing.T, url, admin string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"killSwitch":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", requestedWith)
	if admin != "" {
		req.Header.Set("X-Trim-Isadmin", admin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestChangesFromThePortAreRefused(t *testing.T) {
	srv, _ := testServer(t, false)
	if code := post(t, srv.URL+testPrefix+"/api/options", ""); code != http.StatusForbidden {
		t.Errorf("code = %d, want 403", code)
	}
}

func TestChangesFromANonAdminAreRefused(t *testing.T) {
	srv, _ := testServer(t, true)
	if code := post(t, srv.URL+testPrefix+"/api/options", "false"); code != http.StatusForbidden {
		t.Errorf("code = %d, want 403", code)
	}
}

func TestChangesWithoutTheCustomHeaderAreRefused(t *testing.T) {
	srv, _ := testServer(t, true)
	resp, err := http.Post(srv.URL+testPrefix+"/api/options", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("code = %d, want 403", resp.StatusCode)
	}
}

func TestStateIsReadableWithAndWithoutPrefix(t *testing.T) {
	srv, apps := testServer(t, false)
	if err := os.MkdirAll(filepath.Join(apps, "qbittorrent-nox", "var"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apps, "qbittorrent-nox", "manifest"), []byte("display_name=qBittorrent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{testPrefix + "/api/state", "/api/state"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, err)
		}
		body := string(data)
		if os.Getuid() != 0 && !strings.Contains(body, `"title":"qBittorrent"`) {
			t.Errorf("%s: app missing in %s", path, body)
		}
		if !strings.Contains(body, `"canEdit":false`) {
			t.Errorf("%s: canEdit should be false on the port", path)
		}
	}
}

func TestThePageHasAContentSecurityPolicy(t *testing.T) {
	srv, _ := testServer(t, true)
	resp, err := http.Get(srv.URL + testPrefix + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Errorf("code %d, CSP %q", resp.StatusCode, resp.Header.Get("Content-Security-Policy"))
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
