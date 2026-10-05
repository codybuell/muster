package tmuxenv

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSharedCodexDaemonCannotOwnClientPane(t *testing.T) {
	oldAnc, oldArgv, oldTable, oldRun, oldDir := AncestorPIDs, ProcessArgv, codexProcessTable, Run, SocketDir
	t.Cleanup(func() {
		AncestorPIDs, ProcessArgv, codexProcessTable, Run, SocketDir = oldAnc, oldArgv, oldTable, oldRun, oldDir
	})
	AncestorPIDs = func() []int { return []int{1, 20, 30} }
	ProcessArgv = func(pid int) string {
		if pid == 20 {
			return "/bin/codex app-server --listen unix:// --managed-daemon"
		}
		return "shell"
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "default"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	SocketDir = func() string { return dir }
	Run = func(args ...string) (string, error) {
		if contains(args, "list-panes") {
			return "100\t%1\t$1\tassistant\t111\n200\t%2\t$2\tbellhop\t222", nil
		}
		return "", nil
	}
	table := "101 100 codex resume assistant-id\n201 200 codex resume bellhop-id\n100 1 zsh\n200 1 zsh"
	codexProcessTable = func() string { return table }
	t.Setenv("TMUX", filepath.Join(dir, "default")+",9,1")
	t.Setenv("TMUX_PANE", "%1")
	t.Setenv("CODEX_THREAD_ID", "")
	t.Setenv("CODEX_SESSION_ID", "")
	if c := CaptureFromAncestry(); c.PaneID != "" {
		t.Fatalf("shared parent proves nothing: %+v", c)
	}
	if c := CaptureEnv(); c.PaneID != "" {
		t.Fatalf("inherited environment proves nothing: %+v", c)
	}
	t.Setenv("CODEX_THREAD_ID", "bellhop-id")
	if c := CaptureEnv(); c.PaneID != "%2" || c.Project != "bellhop" {
		t.Fatalf("wrong conversation: %+v", c)
	}
	table += "\n202 100 codex resume bellhop-id"
	if c := CaptureEnv(); c.PaneID != "" {
		t.Fatalf("ambiguous client must not be guessed: %+v", c)
	}
	if c := CaptureCodexThread("missing"); c.PaneID != "" {
		t.Fatal("missing thread inherited a pane")
	}
}

func TestSharedCodexDaemonRequiresExecutableAndFlag(t *testing.T) {
	oldAnc, oldArgv := AncestorPIDs, ProcessArgv
	t.Cleanup(func() { AncestorPIDs, ProcessArgv = oldAnc, oldArgv })
	AncestorPIDs = func() []int { return []int{1} }
	for _, args := range []string{"codex app-server", "sh -c codex app-server --managed-daemon", "codex resume --managed-daemon"} {
		ProcessArgv = func(int) string { return args }
		if SharedCodexDaemon() {
			t.Fatalf("false boundary: %s", args)
		}
	}
}
