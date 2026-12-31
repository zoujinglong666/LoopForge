package repo

import (
	"testing"
	"time"

	"agentflow/internal/domain"
)

func TestExecSlotsEnforceLimitAndRelease(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	ok, active, err := s.AcquireExecSlot("ai", 2, "slot-1", "owner", "run-1", "node-1", time.Hour)
	if err != nil || !ok || active != 1 {
		t.Fatalf("first slot: ok=%v active=%d err=%v", ok, active, err)
	}
	ok, active, err = s.AcquireExecSlot("ai", 2, "slot-2", "owner", "run-2", "node-2", time.Hour)
	if err != nil || !ok || active != 2 {
		t.Fatalf("second slot: ok=%v active=%d err=%v", ok, active, err)
	}
	ok, active, err = s.AcquireExecSlot("ai", 2, "slot-3", "owner", "run-3", "node-3", time.Hour)
	if err != nil || ok || active != 2 {
		t.Fatalf("third slot should queue: ok=%v active=%d err=%v", ok, active, err)
	}
	// A different kind has its own quota.
	ok, _, err = s.AcquireExecSlot("build", 1, "slot-b1", "owner", "run-1", "node-b", time.Hour)
	if err != nil || !ok {
		t.Fatalf("build slot: ok=%v err=%v", ok, err)
	}
	if err := s.ReleaseExecSlot("ai", "slot-1"); err != nil {
		t.Fatal(err)
	}
	ok, active, err = s.AcquireExecSlot("ai", 2, "slot-3", "owner", "run-3", "node-3", time.Hour)
	if err != nil || !ok || active != 2 {
		t.Fatalf("slot after release: ok=%v active=%d err=%v", ok, active, err)
	}
	if got := s.ExecSlotCount("build"); got != 1 {
		t.Fatalf("build count = %d", got)
	}
}

func TestExecSlotsDropExpiredHolders(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ok, _, err := s.AcquireExecSlot("ai", 1, "slot-old", "owner", "run-1", "node-1", time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("old slot: ok=%v err=%v", ok, err)
	}
	time.Sleep(10 * time.Millisecond)
	ok, _, err = s.AcquireExecSlot("ai", 1, "slot-new", "owner", "run-2", "node-2", time.Hour)
	if err != nil || !ok {
		t.Fatalf("expired slot should be reclaimed: ok=%v err=%v", ok, err)
	}
}

func TestNodeInvocationCheckpointRoundTrip(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	gate := &domain.GateResult{Decision: "pass", Reason: "ok"}
	inv := NodeInvocation{ID: "run:node-1-1", RunID: "run", NodeID: "node", Attempt: 1, Seq: 1, Output: "done", SessionID: "sess-1", GateResult: gate}
	if err := s.SaveNodeInvocation(inv); err != nil {
		t.Fatal(err)
	}
	got, ok := s.NodeInvocation("run", "run:node-1-1")
	if !ok || got.Output != "done" || got.SessionID != "sess-1" || got.GateResult == nil || got.GateResult.Decision != "pass" {
		t.Fatalf("checkpoint = %+v ok=%v", got, ok)
	}
	if _, ok := s.NodeInvocation("other", "run:node-1-1"); ok {
		t.Fatal("checkpoint must be scoped to its run")
	}
}

func TestLightweightIssueAndRunVisibilityQueries(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.PutIssue(domain.Issue{ID: "iss-vis", ProjectID: "proj-vis", Title: "visibility", Status: "todo", Source: "github", LatestTaskID: "task-1"}); err != nil {
		t.Fatal(err)
	}
	projects := s.IssueProjects()
	if projects["iss-vis"] != "proj-vis" {
		t.Fatalf("issue projects = %+v", projects)
	}
	links := s.IssueTaskLinks()
	if link := links["iss-vis"]; link.Status != "todo" || link.Source != "github" || link.LatestTaskID != "task-1" {
		t.Fatalf("issue task links = %+v", links)
	}
	run := domain.Run{
		ID: "run-vis", Status: "succeeded",
		ExecutionContext: domain.TelemetryContext{ProjectID: "proj-vis", ResponsibleUserID: 42},
		Nodes:            map[string]*domain.NodeRun{},
	}
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	contexts := s.RunExecutionContexts()
	ctx, ok := contexts["run-vis"]
	if !ok || ctx.ProjectID != "proj-vis" || ctx.ResponsibleUserID != 42 {
		t.Fatalf("run contexts = %+v", contexts)
	}
}

func TestBuildJobPersistsAcrossUpdates(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	job := BuildJob{RunID: "run-b", NodeID: "preview-build", Attempt: 1, InvocationKey: "run-b:preview-build:1", Status: BuildJobRunning, PID: 123, PGID: 123, Detached: true, LogPath: "/tmp/out.log"}
	if err := s.SaveBuildJob(job); err != nil {
		t.Fatal(err)
	}
	job.Status = BuildJobSucceeded
	job.Summary = "built"
	job.ExitCode = 0
	if err := s.SaveBuildJob(job); err != nil {
		t.Fatal(err)
	}
	got, ok := s.BuildJob("run-b", "preview-build", 1)
	if !ok || got.Status != BuildJobSucceeded || got.Summary != "built" || got.PID != 123 {
		t.Fatalf("build job = %+v ok=%v", got, ok)
	}
	jobs := s.BuildJobsForRun("run-b")
	if len(jobs) != 1 || jobs[0].Summary != "built" {
		t.Fatalf("jobs = %+v", jobs)
	}
}
