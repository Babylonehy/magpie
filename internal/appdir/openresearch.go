package appdir

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// OpenResearchDir is OpenResearch's (orx) data folder, where it keeps its
// isolated agent homes under agents/ (codex, claude, opencode/opencode.db,
// cursor, one-shot/*, profiles/*): $ORX_DATA_DIR, else the dataDir saved in
// OpenResearch's settings.json, else the platform's local data folder
// ($XDG_DATA_HOME/openresearch or ~/.local/share/openresearch on Linux,
// ~/Library/Application Support/openresearch on macOS,
// %LOCALAPPDATA%\openresearch on Windows).
func OpenResearchDir() string {
	home, _ := os.UserHomeDir()
	return OpenResearchDirIn(home)
}

// OpenResearchDirIn is OpenResearchDir with home as the user's home folder.
func OpenResearchDirIn(home string) string {
	return openResearchDirOn(runtime.GOOS, home)
}

func openResearchDirOn(goos, home string) string {
	if d := strings.TrimSpace(Getenv("ORX_DATA_DIR")); d != "" {
		return d
	}
	if d := openResearchSavedDataDir(goos, home); d != "" {
		return d
	}
	return openResearchDefaultDataDir(goos, home)
}

func openResearchSavedDataDir(goos, home string) string {
	for _, cfg := range openResearchConfigDirs(goos, home) {
		b, err := os.ReadFile(filepath.Join(cfg, "settings.json"))
		if err != nil {
			continue
		}
		var s struct {
			DataDir string `json:"dataDir"`
		}
		if json.Unmarshal(b, &s) != nil {
			continue
		}
		d := strings.TrimSpace(s.DataDir)
		if d == "" {
			continue
		}
		if rootedOn(goos, d) {
			return filepath.Clean(d)
		}
	}
	return ""
}

func openResearchConfigDirs(goos, home string) []string {
	var out []string
	switch goos {
	case "windows":
		if d := strings.TrimSpace(Getenv("APPDATA")); d != "" {
			out = append(out, filepath.Join(d, "openresearch"))
		}
		if home != "" {
			out = append(out, filepath.Join(home, "AppData", "Roaming", "openresearch"))
		}
	case "darwin":
		if home != "" {
			out = append(out, filepath.Join(home, "Library", "Application Support", "openresearch"))
		}
		if d := strings.TrimSpace(Getenv("XDG_CONFIG_HOME")); d != "" {
			out = append(out, filepath.Join(d, "openresearch"))
		} else if home != "" {
			out = append(out, filepath.Join(home, ".config", "openresearch"))
		}
	default:
		if d := strings.TrimSpace(Getenv("XDG_CONFIG_HOME")); d != "" {
			out = append(out, filepath.Join(d, "openresearch"))
		} else if home != "" {
			out = append(out, filepath.Join(home, ".config", "openresearch"))
		}
	}
	return out
}

func openResearchDefaultDataDir(goos, home string) string {
	switch goos {
	case "windows":
		if d := strings.TrimSpace(Getenv("LOCALAPPDATA")); d != "" {
			return filepath.Join(d, "openresearch")
		}
		if home == "" {
			return ""
		}
		return filepath.Join(home, "AppData", "Local", "openresearch")
	case "darwin":
		if home == "" {
			return ""
		}
		appSup := filepath.Join(home, "Library", "Application Support", "openresearch")
		if _, _, isDir, err := DirStat(appSup); err == nil && isDir {
			return appSup
		}
		if d := strings.TrimSpace(Getenv("XDG_DATA_HOME")); d != "" {
			if p := filepath.Join(d, "openresearch"); dirExists(p) {
				return p
			}
		}
		if p := filepath.Join(home, ".local", "share", "openresearch"); dirExists(p) {
			return p
		}
		return appSup
	default:
		if d := strings.TrimSpace(Getenv("XDG_DATA_HOME")); d != "" {
			return filepath.Join(d, "openresearch")
		}
		if home == "" {
			return ""
		}
		return filepath.Join(home, ".local", "share", "openresearch")
	}
}

func dirExists(p string) bool {
	_, _, isDir, err := DirStat(p)
	return err == nil && isDir
}

func rootedOn(goos, p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	if goos == "windows" {
		if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
			return true
		}
		return strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "/")
	}
	return false
}
