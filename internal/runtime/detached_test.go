package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartDetachedRunsWithLogAndStatus(t *testing.T) {
	root := t.TempDir()
	sb := &managedSandbox{
		Sandbox: &localSandbox{id: "detached", workspace: root},
		slots:   make(chan struct{}, 1),
	}
	dir := filepath.Join(root, "job")
	start, err := StartDetached(context.Background(), sb, CommandSpec{
		Argv:            []string{"sh", "-c", "echo '[preview] stage-one'; echo hello; exit 0"},
		Provider:        "preview-build",
		OwnProcessGroup: true,
	}, dir)
	if err != nil {
		t.Fatalf("start detached: %v", err)
	}
	if start.PID <= 0 || start.PGID != start.PID {
		t.Fatalf("unexpected start: %+v", start)
	}
	deadline := time.Now().Add(5 * time.Second)
	var code int
	var ok bool
	for time.Now().Before(deadline) {
		if code, ok = DetachedExitCode(start.StatusPath); ok {
			break
		}
		if !DetachedProcessAlive(start.PID, start.PGID, start.ScriptPath) {
			if code, ok = DetachedExitCode(start.StatusPath); ok {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !ok || code != 0 {
		t.Fatalf("status: code=%d ok=%v", code, ok)
	}
	raw, err := os.ReadFile(start.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "[preview] stage-one") || !strings.Contains(string(raw), "hello") {
		t.Fatalf("log = %q", raw)
	}
}

func TestKillDetachedStopsProcessGroup(t *testing.T) {
	root := t.TempDir()
	sb := &managedSandbox{
		Sandbox: &localSandbox{id: "detached-kill", workspace: root},
		slots:   make(chan struct{}, 1),
	}
	dir := filepath.Join(root, "job")
	marker := filepath.Join(root, "started")
	start, err := StartDetached(context.Background(), sb, CommandSpec{
		Argv:            []string{"sh", "-c", "touch '" + marker + "'; sleep 30"},
		Provider:        "preview-build",
		OwnProcessGroup: true,
	}, dir)
	if err != nil {
		t.Fatalf("start detached: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !fileExists(marker) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !fileExists(marker) {
		t.Fatal("detached command did not start")
	}
	if !DetachedProcessAlive(start.PID, start.PGID, start.ScriptPath) {
		t.Fatal("detached wrapper should be alive")
	}
	KillDetached(start.PID, start.PGID)
	deadline = time.Now().Add(3 * time.Second)
	for DetachedProcessAlive(start.PID, start.PGID, start.ScriptPath) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if DetachedProcessAlive(start.PID, start.PGID, start.ScriptPath) {
		t.Fatal("kill detached did not stop the wrapper")
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
