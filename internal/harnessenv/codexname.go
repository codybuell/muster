package harnessenv

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // read-only look at Codex's own state db; the store already links this driver
)

// CodexHome is Codex's state directory: $CODEX_HOME, else ~/.codex.
func CodexHome() string {
	if v := os.Getenv("CODEX_HOME"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// codexStateDB returns the newest Codex state database (state_<N>.sqlite —
// Codex bumps N on schema changes and migrates forward, so the highest N is
// the live one). "" when there is none.
func codexStateDB() string {
	matches, _ := filepath.Glob(filepath.Join(CodexHome(), "state_*.sqlite"))
	if len(matches) == 0 {
		return ""
	}
	sort.Slice(matches, func(i, j int) bool { return codexStateN(matches[i]) > codexStateN(matches[j]) })
	return matches[0]
}

func codexStateN(path string) int {
	base := strings.TrimSuffix(filepath.Base(path), ".sqlite")
	n, _ := strconv.Atoi(strings.TrimPrefix(base, "state_"))
	return n
}

// CodexThreadName returns the user-set name of a Codex thread (its `/rename`,
// "rename the current thread"), read from Codex's state database: table
// threads, column name, keyed by the thread id — the value Codex hooks send
// as session_id. This is Codex's counterpart to Claude Code's transcript
// custom-title (CustomTitle): Codex payloads carry no transcript_path, and
// the rollout file records no rename, so the state db is the one place the
// name lives. Read-only, best-effort: "" for an unknown id, an unnamed
// thread, a missing db, or any error — hooks never fail on harness state.
func CodexThreadName(threadID string) string {
	if threadID == "" {
		return ""
	}
	path := codexStateDB()
	if path == "" {
		return ""
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(1000)")
	if err != nil {
		return ""
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var name sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT name FROM threads WHERE id = ?`, threadID).Scan(&name); err != nil {
		return ""
	}
	return strings.TrimSpace(name.String)
}

// ConversationName is the ONE place a hook asks "what did the operator name
// this conversation inside the harness" (fork). Claude Code: the transcript
// custom-title written by /rename. Codex: the thread name from its state db.
// Other harnesses: "" (no known naming surface). "" always means "unnamed",
// never an error; callers fall back to the tmux session name.
//
// This is what lets identity come from the agent itself — tmux session for
// the project, pane for the seat, the harness name for the alias and label —
// instead of an exported MUSTER_ALIAS and a `muster label` per launch.
func ConversationName(model string, c Capture) string {
	switch model {
	case "codex":
		return CodexThreadName(c.SessionID)
	default:
		return CustomTitle(c.TranscriptPath)
	}
}
