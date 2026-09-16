package daemon

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/schuettc/muster/internal/paths"
	"github.com/schuettc/muster/internal/store"
)

// The fork's pane-scoped identity: several agents split across the panes of
// ONE tmux session are distinct actors on the bus. These tests pin the
// daemon-level consequences — a sibling pane is a real recipient, ownership
// of an inbox is per pane, session_aliases answers per pane, and the badge
// still lights (as the session's sum).

func TestNotifyReachesSiblingPane(t *testing.T) {
	n := &fakeNotifier{}
	sock, _ := startWithNotifierAndStore(t, n)
	call(t, sock, "register_agent", map[string]any{"alias": "a", "role": "peer", "model_type": "claude", "socket_path": "/s", "session_id": "$9", "session_created": 100, "pane_id": "%1"})
	call(t, sock, "register_agent", map[string]any{"alias": "b", "role": "peer", "model_type": "claude", "socket_path": "/s", "session_id": "$9", "session_created": 100, "pane_id": "%2"})

	call(t, sock, "send_message", map[string]any{"from": "a", "to_kind": "agent", "to_target": "b", "subject": "s", "body": "b"})

	notified := n.snap(&n.notified)
	counts := countsSnap(n)
	if len(notified) != 1 || notified[0] != "$9" || counts[0] != 1 {
		t.Fatalf("a message from pane %%1 to sibling pane %%2 must light the session badge once with count 1, got sessions=%v counts=%v", notified, counts)
	}

	// session_aliases answers per pane.
	var lineage struct {
		Aliases []string `json:"aliases"`
	}
	decode(t, call(t, sock, "session_aliases", map[string]any{"socket_path": "/s", "session_id": "$9", "session_created": 100, "pane_id": "%2"}), &lineage)
	if len(lineage.Aliases) != 1 || lineage.Aliases[0] != "b" {
		t.Fatalf("session_aliases for pane %%2 = %v, want [b]", lineage.Aliases)
	}

	// Pane %1 proving its own tuple does NOT own b's inbox: a peek.
	resp := call(t, sock, "get_inbox", map[string]any{
		"alias": "b", "caller_socket_path": "/s", "caller_session_id": "$9", "caller_session_created": 100, "caller_pane_id": "%1",
	})
	if m, _ := resp.Data.(map[string]any); m["marked_read"] != false {
		t.Fatalf("sibling pane must only peek, got %v", m)
	}
	// Pane %2 owns it. (Registrations reconcile the badge too, so count the
	// Clear this drain adds rather than the total.)
	before := len(n.snap(&n.cleared))
	resp = call(t, sock, "get_inbox", map[string]any{
		"alias": "b", "caller_socket_path": "/s", "caller_session_id": "$9", "caller_session_created": 100, "caller_pane_id": "%2",
	})
	if m, _ := resp.Data.(map[string]any); m["marked_read"] != true {
		t.Fatalf("owning pane must mark read, got %v", m)
	}
	if cleared := n.snap(&n.cleared); len(cleared) != before+1 || cleared[len(cleared)-1] != "$9" {
		t.Fatalf("draining the only unread pane must clear the session badge, got %v", cleared)
	}
}

type fakeNudger struct {
	mu    sync.Mutex
	panes []string
}

func (f *fakeNudger) Nudge(_, paneID, _ string, _ bool) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.panes = append(f.panes, paneID)
	return true, nil
}

func (f *fakeNudger) snap() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.panes...)
}

func TestAutoNudgeWakesPushlessHarnessOnce(t *testing.T) {
	dir := testHome(t)
	s, err := store.Open(filepath.Join(dir, "bus.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	d, err := Serve(paths.SocketPath(), s, &fakeNotifier{}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	nd := &fakeNudger{}
	d.SetAutoNudge(nd, []string{"codex"})
	sock := paths.SocketPath()

	call(t, sock, "register_agent", map[string]any{"alias": "cx", "role": "peer", "model_type": "codex", "socket_path": "/s", "session_id": "$1", "session_created": 100, "pane_id": "%3"})
	call(t, sock, "register_agent", map[string]any{"alias": "cl", "role": "peer", "model_type": "claude", "socket_path": "/s", "session_id": "$2", "session_created": 100, "pane_id": "%4"})
	call(t, sock, "register_agent", map[string]any{"alias": "peer", "role": "peer", "model_type": "claude", "socket_path": "/p", "session_id": "$5", "session_created": 100, "pane_id": "%9"})

	call(t, sock, "send_message", map[string]any{"from": "peer", "to_kind": "agent", "to_target": "cx", "subject": "one", "body": "b"})
	call(t, sock, "send_message", map[string]any{"from": "peer", "to_kind": "agent", "to_target": "cl", "subject": "claude", "body": "b"})
	deadline := time.Now().Add(2 * time.Second)
	for len(nd.snap()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := nd.snap(); len(got) != 1 || got[0] != "%3" {
		t.Fatalf("first mail to an idle codex pane must auto-nudge exactly that pane, got %v", got)
	}

	// A second thread while the first is still unread: already nudged, so no
	// second paste into a busy composer.
	call(t, sock, "send_message", map[string]any{"from": "peer", "to_kind": "agent", "to_target": "cx", "subject": "two", "body": "b"})
	time.Sleep(50 * time.Millisecond)
	if got := nd.snap(); len(got) != 1 {
		t.Fatalf("an agent already holding unread mail must not be nudged again, got %v", got)
	}
}
