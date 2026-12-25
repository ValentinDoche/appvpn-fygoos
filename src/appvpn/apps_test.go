package appvpn

import (
	"os"
	"path/filepath"
	"testing"
)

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
