package sessions

import (
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/dirent"
)

// OpenResearch (orx) runs coding agents in isolated homes under
// <dataDir>/agents/ so their sessions and state stay separate from the
// user's standalone CLIs:
//
//   - agents/opencode/opencode.db (OPENCODE_DB)
//   - agents/codex, agents/one-shot/codex, agents/profiles/<id> (CODEX_HOME)
//   - agents/claude, agents/one-shot/claude, agents/profiles/<id> (CLAUDE_CONFIG_DIR)
//   - agents/cursor (CURSOR_CONFIG_DIR / CURSOR_DATA_DIR)
//
// Antigravity CLI and OpenResearch's ACP harnesses (dsh, devin, grok, kimi,
// minimax, omp, pi, zcode) run in their standard homes, which magpie reads
// already. Each isolated OpenResearch store is read under its own agent
// (opencode, codex, claude, cursor) and marked read-only so magpie never
// mutates or deletes OpenResearch-managed history.

// OpenResearchDir is OpenResearch's data folder.
func OpenResearchDir() string { return appdir.OpenResearchDir() }

func openResearchAgentsDir() string {
	d := OpenResearchDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "agents")
}

// openResearchOpenCodeDBs are the SQLite databases OpenResearch keeps for
// OpenCode (agents/opencode/opencode.db).
func openResearchOpenCodeDBs() []string {
	agents := openResearchAgentsDir()
	if agents == "" {
		return nil
	}
	return []string{filepath.Join(agents, "opencode", "opencode.db")}
}

// openResearchCodexDirs are the isolated Codex homes OpenResearch runs Codex
// in: agents/codex, agents/one-shot/codex, and any Codex account profile
// under agents/profiles/*.
func openResearchCodexDirs() []string {
	agents := openResearchAgentsDir()
	if agents == "" {
		return nil
	}
	out := []string{
		filepath.Join(agents, "codex"),
		filepath.Join(agents, "one-shot", "codex"),
	}
	profiles := filepath.Join(agents, "profiles")
	entries, _ := os.ReadDir(profiles)
	for _, e := range entries {
		if !dirent.IsFolder(profiles, e) {
			continue
		}
		dir := filepath.Join(profiles, e.Name())
		if dirOK(filepath.Join(dir, "sessions")) || dirOK(filepath.Join(dir, "archived_sessions")) {
			out = append(out, dir)
		}
	}
	return out
}

// openResearchClaudeDirs are the isolated Claude Code homes OpenResearch runs
// Claude Code in: agents/claude, agents/one-shot/claude, and any Claude
// account profile under agents/profiles/*.
func openResearchClaudeDirs() []string {
	agents := openResearchAgentsDir()
	if agents == "" {
		return nil
	}
	out := []string{
		filepath.Join(agents, "claude"),
		filepath.Join(agents, "one-shot", "claude"),
	}
	profiles := filepath.Join(agents, "profiles")
	entries, _ := os.ReadDir(profiles)
	for _, e := range entries {
		if !dirent.IsFolder(profiles, e) {
			continue
		}
		dir := filepath.Join(profiles, e.Name())
		if dirOK(filepath.Join(dir, "projects")) {
			out = append(out, dir)
		}
	}
	return out
}

// openResearchCursorDirs are the isolated Cursor CLI homes OpenResearch runs
// Cursor in (agents/cursor).
func openResearchCursorDirs() []string {
	agents := openResearchAgentsDir()
	if agents == "" {
		return nil
	}
	return []string{filepath.Join(agents, "cursor")}
}

func openResearchExtraDirs(ours, orx []string) []string {
	var out []string
	for _, d := range orx {
		dup := false
		for _, o := range ours {
			if sameDir(o, d) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, d)
		}
	}
	return out
}

// openResearchCodexFiles are the rollouts in OpenResearch's isolated Codex
// homes, read-only.
func openResearchCodexFiles() [][]file {
	if !Reads("codex") {
		return nil
	}
	ours := CodexDirs()
	var out [][]file
	for _, dir := range openResearchExtraDirs(ours, openResearchCodexDirs()) {
		if !dirOK(filepath.Join(dir, "sessions")) && !dirOK(filepath.Join(dir, "archived_sessions")) {
			continue
		}
		fs := codexFilesIn(dir)
		key := "openresearch-codex\x00" + dir
		s := sameFiles{last: keptFiles(key)}
		for _, f := range fs {
			f.readOnly = true
			s.add(f)
		}
		out = append(out, sameAsKept(key, &s))
	}
	return out
}
