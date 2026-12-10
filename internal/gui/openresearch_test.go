package gui

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// TestOpenResearchGUIEndpoints verifies that the GUI's Sessions and Usage
// HTTP endpoints (/api/sessions, /api/sessions/transcript, /api/usage/requests,
// and /api/usage/requests/content) surface OpenResearch's isolated OpenCode,
// Codex, and Claude Code stores.
func TestOpenResearchGUIEndpoints(t *testing.T) {
	h := sandboxHome(t)
	orx := filepath.Join(h, ".local", "share", "openresearch")
	t.Setenv("ORX_DATA_DIR", orx)

	now := time.Now().Add(-5 * time.Minute).UTC()
	nowMs := now.UnixMilli()

	// 1. OpenResearch OpenCode v2 DB with a direct-provider reply
	const ocID = "ses_orxgui0000000000000001"
	ocDB := filepath.Join(orx, "agents", "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(ocDB), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ocDB)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE TABLE session_v2 (id text PRIMARY KEY, project_id text NOT NULL, workspace_id text, parent_id text, slug text NOT NULL, directory text NOT NULL, path text, title text, version text NOT NULL, cost real DEFAULT 0 NOT NULL, tokens_input integer DEFAULT 0 NOT NULL, tokens_output integer DEFAULT 0 NOT NULL, tokens_reasoning integer DEFAULT 0 NOT NULL, tokens_cache_read integer DEFAULT 0 NOT NULL, tokens_cache_write integer DEFAULT 0 NOT NULL, agent text, model text, time_created integer NOT NULL, time_updated integer NOT NULL, time_archived integer)",
		"CREATE TABLE session_message (id text PRIMARY KEY, session_id text NOT NULL, type text NOT NULL, seq integer NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL)",
	} {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(
		`INSERT INTO session_v2 (id, project_id, slug, directory, title, version, time_created, time_updated) VALUES (?, 'global', 'orx-gui', '/work/orx', 'ORX OpenCode GUI test', '2.5.1', ?, ?)`,
		ocID, nowMs, nowMs+2000,
	); err != nil {
		db.Close()
		t.Fatal(err)
	}
	userData := `{"text":"Summarize OpenResearch results","time":{"created":` + strconv.FormatInt(nowMs, 10) + `}}`
	asstData := `{"agent":"build","model":{"id":"gemini-4-carbon","providerID":"google-ai-plan","variant":"high"},"content":[{"type":"text","text":"Summary ready."}],"cost":0.05,"tokens":{"input":1200,"output":300,"reasoning":50,"cache":{"read":4000,"write":0}},"time":{"created":` + strconv.FormatInt(nowMs+1000, 10) + `,"completed":` + strconv.FormatInt(nowMs+2000, 10) + `}}`
	if _, err := db.Exec(`INSERT INTO session_message VALUES ('msg_orx_gui_u', ?, 'user', 0, ?, ?, ?)`, ocID, nowMs, nowMs, userData); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session_message VALUES ('msg_orx_gui_a', ?, 'assistant', 1, ?, ?, ?)`, ocID, nowMs+1000, nowMs+2000, asstData); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	// 2. OpenResearch isolated Codex rollout
	const cxID = "019a5c2e-0000-7000-8000-000000009735"
	const ownCX = "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"
	cxName := "rollout-2026-09-20T15-48-28-" + ownCX + ".jsonl"
	cxBytes, err := os.ReadFile(filepath.Join("..", "sessions", "testdata", "codex", "sessions", "2026", "09", "20", cxName))
	if err != nil {
		t.Fatal(err)
	}
	cxPath := filepath.Join(orx, "agents", "codex", "sessions", "2026", "09", "20", strings.Replace(cxName, ownCX, cxID, 1))
	if err := os.MkdirAll(filepath.Dir(cxPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cxPath, []byte(strings.ReplaceAll(string(cxBytes), ownCX, cxID)), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. OpenResearch isolated Claude Code session
	const ccID = "orx-gui-claude-1"
	ccPath := filepath.Join(orx, "agents", "claude", "projects", "-work-orx", ccID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(ccPath), 0o755); err != nil {
		t.Fatal(err)
	}
	ccBody := strings.Join([]string{
		`{"type":"user","cwd":"/work/orx","sessionId":"` + ccID + `","uuid":"u1","timestamp":"` + now.Format(time.RFC3339Nano) + `","message":{"role":"user","content":"Check Claude in ORX"}}`,
		`{"type":"assistant","cwd":"/work/orx","sessionId":"` + ccID + `","uuid":"a1","requestId":"req1","timestamp":"` + now.Add(time.Second).Format(time.RFC3339Nano) + `","message":{"id":"msg_cc_1","role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"Checked."}],"usage":{"input_tokens":400,"output_tokens":80,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(ccPath, []byte(ccBody), 0o600); err != nil {
		t.Fatal(err)
	}

	sessions.Reset()
	t.Cleanup(sessions.Reset)

	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	usageRoutes(mux, folderOnly{})

	// /api/sessions lists all three OpenResearch sessions as read-only
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("/api/sessions: %d %s", w.Code, w.Body)
	}
	var listed struct {
		Sessions []struct {
			Agent    string `json:"agent"`
			ID       string `json:"id"`
			Title    string `json:"title"`
			ReadOnly bool   `json:"read_only"`
			Resume   string `json:"resume"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, s := range listed.Sessions {
		if (s.Agent == "opencode" && s.ID == ocID) || (s.Agent == "codex" && s.ID == cxID) || (s.Agent == "claude" && s.ID == ccID) {
			if !s.ReadOnly || s.Resume != "" {
				t.Errorf("%s:%s want read_only=true and empty resume, got %+v", s.Agent, s.ID, s)
			}
			found[s.Agent+":"+s.ID] = true
		}
	}
	for _, want := range []string{"opencode:" + ocID, "codex:" + cxID, "claude:" + ccID} {
		if !found[want] {
			t.Fatalf("/api/sessions missing %s; got %+v", want, listed.Sessions)
		}
	}

	// /api/sessions/transcript returns OpenResearch OpenCode conversation
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/transcript?agent=opencode&id="+ocID, nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Summarize OpenResearch results") {
		t.Fatalf("/api/sessions/transcript: %d %s", w.Code, w.Body)
	}

	// /api/usage/requests lists OpenResearch direct-provider OpenCode & Claude calls
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/requests?days=7&limit=50", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("/api/usage/requests: %d %s", w.Code, w.Body)
	}
	body := w.Body.String()
	if !strings.Contains(body, "gemini-4-carbon") || !strings.Contains(body, ocID) {
		t.Fatalf("/api/usage/requests missing OpenResearch OpenCode direct call: %s", body)
	}
	if !strings.Contains(body, ccID) {
		t.Fatalf("/api/usage/requests missing OpenResearch Claude call: %s", body)
	}

	// /api/usage/requests/content resolves request content from OpenResearch's Codex rollout
	at := time.Date(2026, 9, 20, 15, 48, 36, 0, time.UTC)
	q := url.Values{
		"agent":   {"codex"},
		"session": {cxID},
		"from":    {at.Add(-time.Second).Format(time.RFC3339Nano)},
		"to":      {at.Add(time.Second).Format(time.RFC3339Nano)},
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/requests/content?"+q.Encode(), nil))
	var content contentJSON
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &content) != nil {
		t.Fatalf("/api/usage/requests/content: %d %s", w.Code, w.Body)
	}
	if !content.Found || !slices.ContainsFunc(content.Input, func(p sessions.Part) bool { return p.Text == "Add a README" }) {
		t.Fatalf("OpenResearch Codex request content: %+v", content)
	}
}
