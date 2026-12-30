package engine

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/runtime"
)

func frontendFacts(runID string, e *Engine) {
	e.recordWorkspaceFacts(runID, &domain.RunnerTaskOutputs{
		Facts: &domain.RunnerWorkspaceFacts{Frontend: true, FrontendEvidence: "vite.config.ts"},
	})
}

func TestWaitApprovalRecordsFrontendBrowserRequirement(t *testing.T) {
	e, s := newRecoveryEngine(t)
	e.executeRuns = false
	now := time.Now().UTC()
	run := gateRaceRun("run-wait-frontend", "running", false)
	run.Nodes["accept"] = &domain.NodeRun{NodeID: "accept", Status: "running", Attempt: 3, ReworkCount: 2}
	run.UpdatedAt = now
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	frontendFacts(run.ID, e)
	e.waitApproval(run.ID, domain.WorkflowNode{ID: "accept"}, "等待人工验收")
	got, _ := s.RunState(run.ID)
	bv := got.Nodes["accept"].BrowserVerification
	if bv == nil || !bv.Required || !bv.Frontend || bv.Evidence != "vite.config.ts" {
		t.Fatalf("frontend browser verification = %+v", bv)
	}
	if bv.Attempt != 3 || bv.ReworkCount != 2 || !bv.OpenedAt.IsZero() || !bv.ConfirmedAt.IsZero() {
		t.Fatalf("verification must bind the current attempt and start unconfirmed: %+v", bv)
	}

	nonFrontend := gateRaceRun("run-wait-backend", "running", false)
	nonFrontend.Nodes["accept"] = &domain.NodeRun{NodeID: "accept", Status: "running", Attempt: 1}
	if err := s.PutRun(nonFrontend); err != nil {
		t.Fatal(err)
	}
	e.recordWorkspaceFacts(nonFrontend.ID, &domain.RunnerTaskOutputs{
		Facts: &domain.RunnerWorkspaceFacts{Frontend: false, FrontendEvidence: "go.mod"},
	})
	e.waitApproval(nonFrontend.ID, domain.WorkflowNode{ID: "accept"}, "等待人工验收")
	got, _ = s.RunState(nonFrontend.ID)
	if bv := got.Nodes["accept"].BrowserVerification; bv == nil || bv.Required {
		t.Fatalf("non-frontend browser verification = %+v", bv)
	}
}

func TestBrowserAcceptanceGateEnforcesOpenAndConfirmForFrontend(t *testing.T) {
	e, s := newRecoveryEngine(t)
	e.executeRuns = false
	if err := s.PutWorkflow(gateRaceWorkflow()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	run := gateRaceRun("run-browser-gate", "waiting", false)
	run.Nodes["accept"] = &domain.NodeRun{
		NodeID: "accept", Status: "waiting_approval", Attempt: 2, ReworkCount: 1,
		BrowserVerification: &domain.BrowserVerification{
			Frontend: true, Evidence: "vite.config.ts", Required: true, Attempt: 2, ReworkCount: 1,
		},
	}
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := e.Approve(run.ID, "accept", "批准"); err == nil || !strings.Contains(err.Error(), "打开浏览器") {
		t.Fatalf("approve before opening preview err = %v", err)
	}
	got, _ := s.RunState(run.ID)
	if got.Nodes["accept"].Status != "waiting_approval" || got.Status != "waiting" {
		t.Fatalf("blocked approve changed run: status=%s accept=%s", got.Status, got.Nodes["accept"].Status)
	}

	got.Nodes["accept"].BrowserVerification.OpenedAt = now
	got.Nodes["accept"].BrowserVerification.OpenedBy = 7
	got.UpdatedAt = now
	if err := s.PutRun(got); err != nil {
		t.Fatal(err)
	}
	if err := e.Approve(run.ID, "accept", "批准"); err == nil || !strings.Contains(err.Error(), "确认") {
		t.Fatalf("approve after open but before confirm err = %v", err)
	}

	got, _ = s.RunState(run.ID)
	got.Nodes["accept"].BrowserVerification.ConfirmedAt = now
	got.Nodes["accept"].BrowserVerification.ConfirmedBy = 7
	if err := s.PutRun(got); err != nil {
		t.Fatal(err)
	}
	if err := e.Approve(run.ID, "accept", "批准"); err != nil {
		t.Fatalf("approve after browser confirmation failed: %v", err)
	}
	done, _ := s.RunState(run.ID)
	if done.Nodes["accept"].Status != "succeeded" || done.Status != "running" {
		t.Fatalf("approved run = status %s accept %s", done.Status, done.Nodes["accept"].Status)
	}
}

func TestBrowserAcceptanceOldConfirmationExpiresWithAttemptAndReset(t *testing.T) {
	e, s := newRecoveryEngine(t)
	e.executeRuns = false
	if err := s.PutWorkflow(gateRaceWorkflow()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	stale := gateRaceRun("run-browser-stale", "waiting", false)
	stale.Nodes["accept"] = &domain.NodeRun{
		NodeID: "accept", Status: "waiting_approval", Attempt: 3, ReworkCount: 1,
		BrowserVerification: &domain.BrowserVerification{
			Frontend: true, Required: true, Attempt: 2, ReworkCount: 1,
			OpenedAt: now, ConfirmedAt: now, ConfirmedBy: 7,
		},
	}
	if err := s.PutRun(stale); err != nil {
		t.Fatal(err)
	}
	frontendFacts(stale.ID, e)
	if err := e.Approve(stale.ID, "accept", "批准"); err == nil {
		t.Fatal("an old attempt's browser confirmation must not approve a new attempt")
	}

	rejected := gateRaceRun("run-browser-reject", "waiting", false)
	rejected.Nodes["accept"] = &domain.NodeRun{
		NodeID: "accept", Status: "waiting_approval", Attempt: 1,
		BrowserVerification: &domain.BrowserVerification{
			Frontend: true, Required: true, Attempt: 1, OpenedAt: now, ConfirmedAt: now,
		},
	}
	if err := s.PutRun(rejected); err != nil {
		t.Fatal(err)
	}
	if err := e.Reject(rejected.ID, domain.RejectRequest{NodeID: "accept", TargetID: "work", Reason: "修复"}, NodeExpectation{NodeID: "accept", Status: "waiting_approval", Attempt: 1}); err != nil {
		t.Fatalf("reject failed: %v", err)
	}
	got, _ := s.RunState(rejected.ID)
	if got.Nodes["accept"].BrowserVerification != nil || got.Nodes["work"].ReworkCount != 1 {
		t.Fatalf("reject must clear browser verification: accept=%+v work=%+v", got.Nodes["accept"], got.Nodes["work"])
	}

	retried := gateRaceRun("run-browser-retry", "waiting", false)
	retried.Nodes["accept"] = &domain.NodeRun{
		NodeID: "accept", Status: "waiting_approval", Attempt: 1,
		BrowserVerification: &domain.BrowserVerification{
			Frontend: true, Required: true, Attempt: 1, OpenedAt: now, ConfirmedAt: now,
		},
	}
	if err := s.PutRun(retried); err != nil {
		t.Fatal(err)
	}
	if err := e.RetryContext(context.Background(), retried.ID, "accept", "重跑", ""); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	got, _ = s.RunState(retried.ID)
	if got.Nodes["accept"].BrowserVerification != nil {
		t.Fatalf("retry must clear browser verification: %+v", got.Nodes["accept"].BrowserVerification)
	}
}

func TestOpenAndConfirmBrowserAcceptanceUsesReadyPreviewSession(t *testing.T) {
	e, s := newRecoveryEngine(t)
	e.executeRuns = false
	enablePreview(t, e, s)
	workflow := gateRaceWorkflow()
	workflow.Preview = &domain.PreviewContract{Enabled: true, Kind: domain.PreviewKindStatic, SourcePath: "dist"}
	if err := s.PutWorkflow(workflow); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	run := gateRaceRun("run-browser-open", "waiting", false)
	run.WorkflowSnapshot = workflow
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

	if _, err := e.ConfirmBrowserAcceptance(run.ID, "accept", 7, "验收人"); err == nil || !strings.Contains(err.Error(), "先打开") {
		t.Fatalf("confirm before open err = %v", err)
	}
	req := httptest.NewRequest("POST", "http://platform.test/api/runs/"+run.ID+"/browser-acceptance/open", nil)
	result, err := e.OpenBrowserAcceptance(run.ID, "accept", req, 7, "验收人", "")
	if err != nil {
		t.Fatalf("open browser acceptance failed: %v", err)
	}
	if !result.Required || result.URL == "" || result.Session.ID == "" || !result.Verification.OpenedAt.Equal(now) && result.Verification.OpenedAt.IsZero() {
		t.Fatalf("open result = %+v", result)
	}
	if result.Verification.OpenedBy != 7 || result.Verification.OpenedByName != "验收人" || result.Verification.SessionID != result.Session.ID {
		t.Fatalf("opened verification = %+v", result.Verification)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		got, _ := s.RunState(run.ID)
		if got.Nodes["accept"].BrowserVerification != nil && got.Nodes["accept"].BrowserVerification.QAStatus == domain.BrowserQAPassed {
			bv := got.Nodes["accept"].BrowserVerification
			report, found := s.BrowserQAReport(bv.QAReportID)
			if !found || report.Status != domain.BrowserQAPassed || report.RunID != run.ID || report.NodeID != "accept" {
				t.Fatalf("automatic QA report = %+v found=%v", report, found)
			}
			if list := s.BrowserQAReportsForRunNode(run.ID, "accept"); len(list) != 1 {
				t.Fatalf("automatic QA history = %d", len(list))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("automatic QA did not pass: %+v", got.Nodes["accept"].BrowserVerification)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := e.Approve(run.ID, "accept", "批准"); err == nil || !strings.Contains(err.Error(), "确认") {
		t.Fatalf("approve after open before confirm err = %v", err)
	}
	confirmed, err := e.ConfirmBrowserAcceptance(run.ID, "accept", 7, "验收人")
	if err != nil {
		t.Fatalf("confirm failed: %v", err)
	}
	if confirmed.ConfirmedAt.IsZero() || confirmed.ConfirmedBy != 7 || confirmed.ConfirmedByName != "验收人" {
		t.Fatalf("confirmed verification = %+v", confirmed)
	}
	if err := e.Approve(run.ID, "accept", "批准"); err != nil {
		t.Fatalf("approve after confirm failed: %v", err)
	}

	nonFrontend := gateRaceRun("run-browser-nonfrontend", "waiting", false)
	if err := s.PutRun(nonFrontend); err != nil {
		t.Fatal(err)
	}
	e.recordWorkspaceFacts(nonFrontend.ID, &domain.RunnerTaskOutputs{
		Facts: &domain.RunnerWorkspaceFacts{Frontend: false, FrontendEvidence: "go.mod"},
	})
	nf, err := e.OpenBrowserAcceptance(nonFrontend.ID, "accept", httptest.NewRequest("POST", "/", nil), 7, "验收人", "")
	if err != nil || nf.Required || nf.URL != "" {
		t.Fatalf("non-frontend open = %+v err=%v", nf, err)
	}
}
