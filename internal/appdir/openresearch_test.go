package appdir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenResearchDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ORX_DATA_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("APPDATA", "")
	t.Setenv("LOCALAPPDATA", "")

	// Default locations by OS
	if got, want := openResearchDirOn("linux", home), filepath.Join(home, ".local", "share", "openresearch"); got != want {
		t.Fatalf("linux default = %q, want %q", got, want)
	}
	if got, want := openResearchDirOn("darwin", home), filepath.Join(home, "Library", "Application Support", "openresearch"); got != want {
		t.Fatalf("darwin default = %q, want %q", got, want)
	}
	if got, want := openResearchDirOn("windows", home), filepath.Join(home, "AppData", "Local", "openresearch"); got != want {
		t.Fatalf("windows default = %q, want %q", got, want)
	}

	// XDG_DATA_HOME on Linux
	xdgData := filepath.Join(home, "xdg-data")
	t.Setenv("XDG_DATA_HOME", xdgData)
	if got, want := openResearchDirOn("linux", home), filepath.Join(xdgData, "openresearch"); got != want {
		t.Fatalf("linux XDG_DATA_HOME = %q, want %q", got, want)
	}

	// Saved dataDir in settings.json overrides default and XDG_DATA_HOME
	moved := filepath.Join(home, "moved-orx")
	cfgDir := filepath.Join(home, ".config", "openresearch")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "settings.json"), []byte(`{"dataDir":"`+filepath.ToSlash(moved)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := openResearchDirOn("linux", home), filepath.Clean(moved); got != want {
		t.Fatalf("linux saved dataDir = %q, want %q", got, want)
	}

	// ORX_DATA_DIR overrides settings.json
	envDir := filepath.Join(home, "env-orx")
	t.Setenv("ORX_DATA_DIR", envDir)
	if got := openResearchDirOn("linux", home); got != envDir {
		t.Fatalf("ORX_DATA_DIR = %q, want %q", got, envDir)
	}
}
