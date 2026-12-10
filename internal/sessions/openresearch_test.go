package sessions

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func openResearchSetup(t *testing.T) (home, orx string) {
	t.Helper()
	setup(t)
	home = t.TempDir()
	orx = filepath.Join(home, ".local", "share", "openresearch")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("ORX_DATA_DIR", orx)
	t.Setenv("OPENCODE_DB", "")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CURSOR_CONFIG_DIR", filepath.Join(home, ".cursor"))
	t.Setenv("CURSOR_DATA_DIR", filepath.Join(home, ".cursor"))
	Reset()
	resetCalls()
	t.Cleanup(func() {
		Reset()
		resetCalls()
	})
	return home, orx
}

func makeOrxOpenCodeV2(t *testing.T, path, sid, title, cwd, msgID, model, prov string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"CREATE TABLE session_v2 (id text PRIMARY KEY, project_id text NOT NULL, workspace_id text, parent_id text, slug text NOT NULL, directory text NOT NULL, path text, title text, version text NOT NULL, cost real DEFAULT 0 NOT NULL, tokens_input integer DEFAULT 0 NOT NULL, tokens_output integer DEFAULT 0 NOT NULL, tokens_reasoning integer DEFAULT 0 NOT NULL, tokens_cache_read integer DEFAULT 0 NOT NULL, tokens_cache_write integer DEFAULT 0 NOT NULL, agent text, model text, time_created integer NOT NULL, time_updated integer NOT NULL, time_archived integer)",
		"CREATE TABLE session_message (id text PRIMARY KEY, session_id text NOT NULL, type text NOT NULL, seq integer NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL)",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Add(-5 * time.Minute).UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO session_v2 (id, project_id, slug, directory, title, version, time_created, time_updated) VALUES (?, 'global', 'orx-slug', ?, ?, '2.5.1', ?, ?)`,
		sid, cwd, title, now, now+2000,
	); err != nil {
		t.Fatal(err)
	}
	userData := `{"text":"Investigate UA modeling papers","time":{"created":` + strconv.FormatInt(now, 10) + `}}`
	asstData := `{"agent":"build","model":{"id":"` + model + `","providerID":"` + prov + `","variant":"high"},"content":[{"type":"text","text":"Found the papers."}],"cost":0.05,"tokens":{"input":1200,"output":300,"reasoning":50,"cache":{"read":4000,"write":0}},"time":{"created":` + strconv.FormatInt(now+1000, 10) + `,"completed":` + strconv.FormatInt(now+2000, 10) + `}}`
	if _, err := db.Exec(`INSERT INTO session_message VALUES (?, ?, 'user', 0, ?, ?, ?)`, msgID+"_u", sid, now, now, userData); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session_message VALUES (?, ?, 'assistant', 1, ?, ?, ?)`, msgID, sid, now+1000, now+2000, asstData); err != nil {
		t.Fatal(err)
	}
}

func TestOpenResearchOpenCodeSessionsAndCalls(t *testing.T) {
	home, orx := openResearchSetup(t)

	// OpenResearch DB alone should make Found() detect opencode.
	const orxSID = "ses_orx000000000000000000001"
	orxDB := filepath.Join(orx, "agents", "opencode", "opencode.db")
	makeOrxOpenCodeV2(t, orxDB, orxSID, "UA modeling papers", "/work/orx", "msg_orx_01", "gemini-4-carbon", "google-ai-plan")

	if !slices.Contains(Found(), "opencode") {
		t.Fatalf("Found() = %v, want opencode from OpenResearch DB", Found())
	}

	// Standalone OpenCode DB beside OpenResearch DB: both should be listed and counted.
	const ownSID = "ses_own000000000000000000001"
	ownDB := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	makeOrxOpenCodeV2(t, ownDB, ownSID, "Terminal session", "/work/own", "msg_own_01", "gpt-6-astra", "openai")

	Reset()
	resetCalls()
	got := List(All)
	byID := map[string]Session{}
	for _, s := range got {
		if s.Agent == "opencode" {
			byID[s.ID] = s
		}
	}
	own, ok := byID[ownSID]
	if !ok || own.ReadOnly || own.Title != "Terminal session" {
		t.Fatalf("own opencode session = %+v (ok=%v)", own, ok)
	}
	orxSess, ok := byID[orxSID]
	if !ok || !orxSess.ReadOnly || orxSess.Resume != "" || orxSess.Title != "UA modeling papers" || orxSess.Cwd != "/work/orx" {
		t.Fatalf("orx opencode session = %+v (ok=%v)", orxSess, ok)
	}

	// Transcript of OpenResearch session must be readable.
	tr, err := TranscriptOf(orxSess)
	if err != nil {
		t.Fatalf("TranscriptOf(orx): %v", err)
	}
	if len(tr.Parts) < 2 || !strings.Contains(tr.Parts[0].Text, "UA modeling papers") {
		t.Fatalf("unexpected transcript parts: %+v", tr.Parts)
	}

	// Direct-provider calls from both DBs must be present in Calls().
	calls := map[string]Call{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "opencode" {
			if _, dup := calls[c.Msg]; dup {
				t.Fatalf("duplicate opencode call %s", c.Msg)
			}
			calls[c.Msg] = c
		}
	}
	c, ok := calls["msg_orx_01"]
	if !ok || c.Model != "gemini-4-carbon" || c.Upstream != "google-ai-plan" || c.Session != orxSID || c.Tokens.Input != 1200 || c.Tokens.Output != 350 {
		t.Fatalf("orx direct call = %+v (ok=%v)", c, ok)
	}
	if _, ok := calls["msg_own_01"]; !ok {
		t.Fatalf("standalone opencode call missing: %+v", calls)
	}

	// Deduplication: pointing OPENCODE_DB at the OpenResearch DB must not double-count.
	t.Setenv("OPENCODE_DB", orxDB)
	Reset()
	resetCalls()
	count := 0
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "opencode" && c.Msg == "msg_orx_01" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("deduped opencode call count = %d, want 1", count)
	}
}

func TestOpenResearchCodexSessions(t *testing.T) {
	_, orx := openResearchSetup(t)
	const mainID = "019a5c2e-0000-7000-8000-000000000101"
	const oneShotID = "019a5c2e-0000-7000-8000-000000000102"
	const profileID = "019a5c2e-0000-7000-8000-000000000103"

	putCindyRollout(t, filepath.Join(orx, "agents", "codex"), mainID)
	putCindyRollout(t, filepath.Join(orx, "agents", "one-shot", "codex"), oneShotID)
	putCindyRollout(t, filepath.Join(orx, "agents", "profiles", "acct-1"), profileID)

	if !slices.Contains(Found(), "codex") {
		t.Fatalf("Found() = %v, want codex", Found())
	}

	got := map[string]Session{}
	for _, s := range List(All) {
		if s.Agent == "codex" {
			got[s.ID] = s
		}
	}
	for _, id := range []string{mainID, oneShotID, profileID} {
		s, ok := got[id]
		if !ok {
			t.Fatalf("missing OpenResearch codex session %s (got %v)", id, got)
		}
		if !s.ReadOnly || s.Resume != "" || s.App != "" {
			t.Fatalf("codex session %s: readOnly=%v resume=%q app=%q", id, s.ReadOnly, s.Resume, s.App)
		}
	}

	seenCalls := map[string]int{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "codex" {
			seenCalls[c.Session]++
		}
	}
	for _, id := range []string{mainID, oneShotID, profileID} {
		if seenCalls[id] == 0 {
			t.Fatalf("no calls for OpenResearch codex session %s", id)
		}
	}
}

func putClaudeSession(t *testing.T, claudeHome, sid, prompt string) {
	t.Helper()
	dir := filepath.Join(claudeHome, "projects", "-work-orx")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339Nano)
	ts2 := time.Now().Add(-9 * time.Minute).UTC().Format(time.RFC3339Nano)
	lines := strings.Join([]string{
		`{"type":"user","cwd":"/work/orx","sessionId":"` + sid + `","uuid":"u-` + sid + `","timestamp":"` + ts + `","message":{"role":"user","content":"` + prompt + `"}}`,
		`{"type":"assistant","cwd":"/work/orx","sessionId":"` + sid + `","uuid":"a-` + sid + `","requestId":"req-` + sid + `","timestamp":"` + ts2 + `","message":{"id":"msg-` + sid + `","role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"Done."}],"usage":{"input_tokens":500,"output_tokens":120,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, sid+".jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenResearchClaudeSessions(t *testing.T) {
	_, orx := openResearchSetup(t)
	const mainID = "orx-claude-main-1"
	const oneShotID = "orx-claude-oneshot-1"
	const profileID = "orx-claude-profile-1"

	putClaudeSession(t, filepath.Join(orx, "agents", "claude"), mainID, "Main claude task")
	putClaudeSession(t, filepath.Join(orx, "agents", "one-shot", "claude"), oneShotID, "One-shot claude task")
	putClaudeSession(t, filepath.Join(orx, "agents", "profiles", "claude-work"), profileID, "Profile claude task")

	if !slices.Contains(Found(), "claude") {
		t.Fatalf("Found() = %v, want claude", Found())
	}

	got := map[string]Session{}
	for _, s := range List(All) {
		if s.Agent == "claude" {
			got[s.ID] = s
		}
	}
	for _, id := range []string{mainID, oneShotID, profileID} {
		s, ok := got[id]
		if !ok {
			t.Fatalf("missing OpenResearch claude session %s", id)
		}
		if !s.ReadOnly || s.Resume != "" {
			t.Fatalf("claude session %s: readOnly=%v resume=%q", id, s.ReadOnly, s.Resume)
		}
		one, found := FindOne("claude", id)
		if !found || !one.ReadOnly {
			t.Fatalf("FindOne(claude, %s) = (%+v, %v)", id, one, found)
		}
	}

	seenCalls := map[string]int{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent == "claude" {
			seenCalls[c.Session]++
		}
	}
	for _, id := range []string{mainID, oneShotID, profileID} {
		if seenCalls[id] == 0 {
			t.Fatalf("no calls for OpenResearch claude session %s", id)
		}
	}
}

func TestOpenResearchCursorSessions(t *testing.T) {
	_, orx := openResearchSetup(t)
	const chatID = "a1b2c3d4-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	now := time.Now().Add(-5 * time.Minute).UnixMilli()
	makeCursorChat(t, filepath.Join(orx, "agents", "cursor"), curChat{
		id:  chatID,
		cwd: "/work/orx-cursor",
		meta: map[string]any{
			"name":          "OpenResearch Cursor task",
			"createdAt":     now,
			"lastUsedModel": "gpt-6-astra",
		},
		metaJSON: map[string]any{
			"title":           "OpenResearch Cursor task",
			"createdAtMs":     now,
			"updatedAtMs":     now + 1000,
			"cwd":             "/work/orx-cursor",
			"hasConversation": true,
		},
		messages: []string{
			`{"role":"user","content":"<user_query>Audit the eval script</user_query>"}`,
			`{"role":"assistant","content":"Audited."}`,
		},
	})

	if !slices.Contains(Found(), "cursor") {
		t.Fatalf("Found() = %v, want cursor", Found())
	}

	var found Session
	for _, s := range List(All) {
		if s.Agent == "cursor" && s.ID == chatID {
			found = s
			break
		}
	}
	if found.ID != chatID || !found.ReadOnly || found.Resume != "" || found.Title != "OpenResearch Cursor task" || found.Cwd != "/work/orx-cursor" {
		t.Fatalf("orx cursor session = %+v", found)
	}
	tr, err := TranscriptOf(found)
	if err != nil {
		t.Fatalf("TranscriptOf(cursor): %v", err)
	}
	if len(tr.Parts) < 2 || !strings.Contains(tr.Parts[0].Text, "Audit the eval script") {
		t.Fatalf("unexpected cursor transcript: %+v", tr.Parts)
	}
}
