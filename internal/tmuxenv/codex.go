package tmuxenv

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// SharedCodexDaemon reports a process boundary that cannot prove which TUI
// owns this request. Its inherited TMUX environment belongs to its FIRST
// client, not to the conversation currently running a tool or hook.
func SharedCodexDaemon() bool {
	for _, pid := range AncestorPIDs() {
		args := strings.Fields(ProcessArgv(pid))
		if len(args) > 2 && filepath.Base(args[0]) == "codex" && args[1] == "app-server" &&
			argvHasToken(args, "--managed-daemon") {
			return true
		}
	}
	return false
}

var codexProcessTable = func() string {
	out, err := exec.Command("ps", "-axww", "-o", "pid=,ppid=,command=").Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// CaptureCodexThread locates an explicitly resumed conversation's TUI, not
// the shared server's parent. A missing or multiply attached conversation is
// deliberately unproven: never guess from cwd, names or a shared daemon.
func CaptureCodexThread(threadID string) Capture {
	if threadID == "" {
		return Capture{}
	}
	parents := map[int]int{}
	var clients []int
	for _, line := range strings.Split(codexProcessTable(), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		parent, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil {
			continue
		}
		parents[pid] = parent
		if filepath.Base(f[2]) != "codex" {
			continue
		}
		for i := 3; i+1 < len(f); i++ {
			if f[i] == "resume" && f[i+1] == threadID {
				clients = append(clients, pid)
				break
			}
		}
	}
	if len(clients) != 1 {
		return Capture{}
	}
	ancestors := []int{}
	pid := clients[0]
	for i := 0; i < ancestryGuard && pid > 1; i++ {
		ancestors = append(ancestors, pid)
		pid = parents[pid]
	}
	return captureFromPIDs(ancestors)
}
