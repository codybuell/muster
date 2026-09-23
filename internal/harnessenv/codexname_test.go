package harnessenv

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// seedCodexState writes a Codex-shaped state db (the columns the lookup
// touches) with one named and one unnamed thread.
func seedCodexState(t *testing.T, path string, rows map[string]any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE threads (id TEXT PRIMARY KEY, title TEXT NOT NULL, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	for id, name := range rows {
		if _, err := db.Exec(`INSERT INTO threads (id, title, name) VALUES (?, 'first message', ?)`, id, name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCodexThreadNameReadsNewestStateDB(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	// An older schema generation still on disk must lose to the newest one.
	seedCodexState(t, filepath.Join(home, "state_3.sqlite"), map[string]any{"t-1": "stale-name"})
	seedCodexState(t, filepath.Join(home, "state_5.sqlite"), map[string]any{"t-1": "ASTRA-B", "t-2": nil})

	if got := CodexThreadName("t-1"); got != "ASTRA-B" {
		t.Fatalf("named thread = %q, want ASTRA-B (from state_5, not state_3)", got)
	}
	if got := CodexThreadName("t-2"); got != "" {
		t.Fatalf("unnamed thread must read %q, got %q", "", got)
	}
	if got := CodexThreadName("nope"); got != "" {
		t.Fatalf("unknown thread must read %q, got %q", "", got)
	}
	if got := CodexThreadName(""); got != "" {
		t.Fatalf("empty id must read %q, got %q", "", got)
	}
}

func TestCodexThreadNameWithoutStateDB(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	if got := CodexThreadName("t-1"); got != "" {
		t.Fatalf("no state db must read %q, got %q", "", got)
	}
}

func TestConversationNameByModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	seedCodexState(t, filepath.Join(home, "state_1.sqlite"), map[string]any{"t-1": "ASTRA-A"})
	if got := ConversationName("codex", Capture{SessionID: "t-1"}); got != "ASTRA-A" {
		t.Fatalf("codex → thread name, got %q", got)
	}
	// claude → transcript custom-title; an empty transcript path reads unnamed.
	if got := ConversationName("claude", Capture{SessionID: "t-1"}); got != "" {
		t.Fatalf("claude with no transcript must read %q, got %q", "", got)
	}
	if got := ConversationName("cursor", Capture{SessionID: "t-1"}); got != "" {
		t.Fatalf("unknown harness must read %q, got %q", "", got)
	}
}
