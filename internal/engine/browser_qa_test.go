package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/runtime"
)

func TestBrowserAcceptanceQAGateBlocksUntilPassed(t *testing.T) {
	e, s := newRecoveryEngine(t)
	e.executeRuns = false
	if err := s.PutWorkflow(gateRaceWorkflow()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	run := gateRaceRun("run-browser-qa-gate", "waiting", false)
	run.Nodes["accept"] = &domain.NodeRun{
		NodeID: "accept", Status: "waiting_approval", Attempt: 1,
		BrowserVerification: &domain.BrowserVerification{
			Frontend: true, Evidence: "vite.config.ts", Required: true, Attempt: 1,
			OpenedAt: now, OpenedBy: 7, QAStatus: domain.BrowserQAPending,
		},
	}
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	frontendFacts(run.ID, e)

	if _, err := e.ConfirmBrowserAcceptance(run.ID, "accept", 7, "验收人"); err == nil || !strings.Contains(err.Error(), "自动") {
		t.Fatalf("confirm while QA pending err = %v", err)
	}
	got, _ := s.RunState(run.ID)
	got.Nodes["accept"].BrowserVerification.QAStatus = domain.BrowserQAFailed
	if err := s.PutRun(got); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ConfirmBrowserAcceptance(run.ID, "accept", 7, "验收人"); err == nil || !strings.Contains(err.Error(), "自动") {
		t.Fatalf("confirm while QA failed err = %v", err)
	}
	if err := e.Approve(run.ID, "accept", "批准"); err == nil || !strings.Contains(err.Error(), "自动") {
		t.Fatalf("approve while QA failed err = %v", err)
	}

	got, _ = s.RunState(run.ID)
	got.Nodes["accept"].BrowserVerification.QAStatus = domain.BrowserQAPassed
	if err := s.PutRun(got); err != nil {
		t.Fatal(err)
	}
	confirmed, err := e.ConfirmBrowserAcceptance(run.ID, "accept", 7, "验收人")
	if err != nil || confirmed.ConfirmedAt.IsZero() {
		t.Fatalf("confirm after QA passed = %+v err=%v", confirmed, err)
	}
	if err := e.Approve(run.ID, "accept", "批准"); err != nil {
		t.Fatalf("approve after QA passed and confirmed err = %v", err)
	}
}

func TestBrowserAcceptanceQAStartsAutomaticallyAtGate(t *testing.T) {
	e, s := newRecoveryEngine(t)
	e.executeRuns = false
	enablePreview(t, e, s)
	workflow := gateRaceWorkflow()
	workflow.Preview = &domain.PreviewContract{Enabled: true, Kind: domain.PreviewKindStatic, SourcePath: "dist"}
	if err := s.PutWorkflow(workflow); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	run := gateRaceRun("run-browser-autoqa", "running", false)
	run.WorkflowSnapshot = workflow
	run.Nodes["accept"] = &domain.NodeRun{NodeID: "accept", Status: "running", Attempt: 1}
	run.UpdatedAt = now
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	frontendFacts(run.ID, e)
	e.browserQARun = func(context.Context, runtime.BrowserQAOptions) (runtime.BrowserQAResult, error) {
		return runtime.BrowserQAResult{Report: domain.BrowserQAReport{
			Status: domain.BrowserQAPassed,
			Checks: []domain.BrowserQACheck{{ID: "page-load", Group: "load", Name: "页面加载", Status: domain.BrowserQACheckPassed}},
		}}, nil
	}
	if err := s.PutPreview(domain.RunPreview{
		ID: domain.PreviewID(run.ID), RunID: run.ID, Kind: domain.PreviewKindStatic,
		Status: domain.PreviewReady, SourcePath: "dist", StorageKey: "ready-site",
		EntryFile: "index.html", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	e.waitApproval(run.ID, domain.WorkflowNode{ID: "accept", Type: "approval"}, "等待人工确认")
	deadline := time.Now().Add(3 * time.Second)
	for {
		got, _ := s.RunState(run.ID)
		nr := got.Nodes["accept"]
		if nr != nil && nr.BrowserVerification != nil && nr.BrowserVerification.QAStatus == domain.BrowserQAPassed && nr.BrowserVerification.QAReportID != "" {
			if !nr.BrowserVerification.OpenedAt.IsZero() {
				t.Fatalf("automatic QA must run before the human opens the preview: %+v", nr.BrowserVerification)
			}
			if nr.Status != "waiting_approval" {
				t.Fatalf("automatic QA must keep the gate waiting: node=%s", nr.Status)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("automatic QA did not start/finish on its own: %+v", nr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
