package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func TestAICheckpointKeyAndGateRestore(t *testing.T) {
	run := domain.Run{ID: "run-1", ExecutionContext: domain.TelemetryContext{ProjectID: "p"}}
	key := aiCheckpointKey(run, "node-1", 2, 1)
	if key == "" || len(key) > 190 {
		t.Fatalf("checkpoint key = %q", key)
	}
	if again := aiCheckpointKey(run, "node-1", 2, 1); again != key {
		t.Fatalf("checkpoint key must be deterministic: %q vs %q", key, again)
	}
	workspace := t.TempDir()
	submitPath := gateResultPath("node-1", 2)
	gate := &domain.GateResult{Decision: "pass", Reason: "verified", Summary: "ok"}
	if err := restoreCheckpointGateResult(workspace, submitPath, gate); err != nil {
		t.Fatal(err)
	}
	got := checkpointGateResult(workspace, submitPath)
	if got == nil || got.Decision != "pass" || got.Reason != "verified" {
		t.Fatalf("restored gate = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(workspace, filepath.FromSlash(submitPath))); err != nil {
		t.Fatalf("gate file not written: %v", err)
	}
}

func TestClassifyBuildFailure(t *testing.T) {
	cases := map[string]string{
		"npm ERR! ERESOLVE unable to resolve dependency tree": "dependency",
		"sh: vite: command not found":                         "environment",
		"src/App.tsx(3,1): error TS2322: Type mismatch":       "code",
		"some unknown failure":                                "unknown",
	}
	for output, want := range cases {
		if got := classifyBuildFailure(output); got != want {
			t.Errorf("classify %q = %q, want %q", output, got, want)
		}
	}
	if label := buildFailureKindLabel("dependency"); label == "" {
		t.Fatal("missing failure label")
	}
}

func TestExecutionSlotQueuesWhenLimitReached(t *testing.T) {
	store, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	t.Setenv("LOOPFORGE_MAX_CONCURRENT_AI", "1")
	e := New(store, nil)
	e.instanceID = "test-instance"

	run := domain.Run{
		ID: "run-slot", Status: "running",
		Nodes: map[string]*domain.NodeRun{"node-a": {NodeID: "node-a", Status: "running"}},
	}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	releaseA, err := e.acquireExecutionSlot(context.Background(), execKindAI, "run-slot", "node-a", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	// A second holder must queue until the first releases.
	acquired := make(chan struct{})
	go func() {
		releaseB, err := e.acquireExecutionSlot(context.Background(), execKindAI, "run-slot", "node-b", 1, 1)
		if err != nil {
			t.Errorf("second slot: %v", err)
			return
		}
		close(acquired)
		releaseB()
	}()
	select {
	case <-acquired:
		t.Fatal("second slot acquired before first released")
	case <-time.After(250 * time.Millisecond):
	}
	if got := e.repo.ExecSlotCount(execKindAI); got != 1 {
		t.Fatalf("slot count = %d", got)
	}
	releaseA()
	select {
	case <-acquired:
	case <-time.After(3 * time.Second):
		t.Fatal("queued slot did not acquire after release")
	}
}
