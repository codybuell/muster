package mcpserver

import (
	"encoding/json"
	"sort"
	"sync"

	"github.com/schuettc/muster/internal/harnessenv"
	"github.com/schuettc/muster/internal/tmuxenv"
)

// captureCallerTmux resolves the pane this MCP server serves: the environment
// when the harness passed $TMUX/$TMUX_PANE through, else the process-ancestry
// walk (fork). Codex spawns MCP servers with a scrubbed environment, so
// without the fallback every tool call here read as paneless and the session
// could never find its own registration. The env read stays per call (cheap,
// and tests vary it); the ancestry walk — a tmux round trip per socket — runs
// once, since the pane cannot change for the life of the process.
var captureCallerTmux = func() tmuxenv.Capture {
	if c := tmuxenv.CaptureEnv(); c.SocketPath != "" && c.PaneID != "" {
		return c
	}
	ancestryOnce.Do(func() { ancestry = tmuxenv.CaptureFromAncestry() })
	return ancestry
}
var captureCallerHarness = harnessenv.FromEnv

var (
	ancestryOnce sync.Once
	ancestry     tmuxenv.Capture
)

type callerIdentity struct {
	Agent       rosterRow
	Proven      bool
	Registered  bool
	LiveAliases []string
}

func resolveCallerIdentity() (callerIdentity, error) {
	c := captureCallerTmux()
	h := captureCallerHarness()
	socketPath, sessionID, sessionCreated := c.SocketPath, c.SessionID, c.SessionCreated
	if socketPath == "" || c.PaneID == "" {
		socketPath, sessionID, sessionCreated = "", h.SessionID, 0
	}
	if sessionID == "" {
		return callerIdentity{}, nil
	}

	// pane_id scopes the lineage to THIS pane (fork): several agents in one
	// tmux session each own only their own aliases. Paneless callers send "".
	paneID := ""
	if socketPath != "" {
		paneID = c.PaneID
	}
	raw, err := callDaemon("session_aliases", map[string]any{
		"socket_path": socketPath, "session_id": sessionID, "session_created": sessionCreated, "pane_id": paneID,
	})
	if err != nil {
		return callerIdentity{}, err
	}
	var lineage struct {
		Aliases []string `json:"aliases"`
	}
	if err := json.Unmarshal(raw, &lineage); err != nil {
		return callerIdentity{}, err
	}
	if len(lineage.Aliases) == 0 {
		return callerIdentity{Proven: true}, nil
	}

	raw, err = callDaemon("list_agents", nil)
	if err != nil {
		return callerIdentity{}, err
	}
	var rows []rosterRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return callerIdentity{}, err
	}
	owned := make(map[string]bool, len(lineage.Aliases))
	for _, alias := range lineage.Aliases {
		owned[alias] = true
	}
	var live []rosterRow
	for _, row := range rows {
		if owned[row.Alias] && !row.Departed {
			live = append(live, row)
		}
	}
	if len(live) == 0 {
		return callerIdentity{Proven: true}, nil
	}
	sort.Slice(live, func(i, j int) bool { return live[i].Alias < live[j].Alias })
	primary := live[0]
	if socketPath != "" {
		for _, row := range live {
			if row.SocketPath == socketPath && row.SessionID == sessionID && row.PaneID == c.PaneID && row.SessionCreated == sessionCreated {
				primary = row
				break
			}
		}
	}
	aliases := make([]string, len(live))
	for i, row := range live {
		aliases[i] = row.Alias
	}
	return callerIdentity{Agent: primary, Proven: true, Registered: true, LiveAliases: aliases}, nil
}

func agentViewOf(row rosterRow) AgentView {
	return AgentView{
		Alias: row.Alias, Role: row.Role, ModelType: row.ModelType,
		SessionName: row.SessionName, DeviceName: row.DeviceName,
		Project: row.Project, Label: row.Label, LabelManual: row.LabelManual,
		Departed: row.Departed, RegisteredAt: row.RegisteredAt, LastSeen: row.LastSeen,
	}
}
