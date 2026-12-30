package engine

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"agentflow/internal/apperr"
	"agentflow/internal/domain"
	"agentflow/internal/locale"
	"agentflow/internal/repo"
)

// BrowserAcceptanceResult is returned when a frontend human gate opens its
// preview. Required is false for non-frontend projects, which are not gated.
type BrowserAcceptanceResult struct {
	Required     bool                       `json:"required"`
	Verification domain.BrowserVerification `json:"browserVerification"`
	Session      domain.PreviewSession      `json:"session,omitempty"`
	URL          string                     `json:"url,omitempty"`
}

// detectRunFrontend decides whether a run's workspace is a frontend project.
// Runner-reported facts are authoritative; a stored preview tells whether the
// build saw a frontend or skipped a non-frontend workspace; local workspaces
// are inspected directly when neither is available.
func (e *Engine) detectRunFrontend(runID string, run domain.Run) (bool, string) {
	if facts, ok := e.RunWorkspaceFacts(runID); ok {
		return facts.Frontend, facts.FrontendEvidence
	}
	if e.repo != nil {
		if p, ok := e.repo.PreviewByRun(runID); ok {
			if p.Status == domain.PreviewSkipped {
				return false, p.ErrorText
			}
			return true, "preview " + p.Status
		}
	}
	if e.sandboxes != nil {
		if workspace := strings.TrimSpace(e.RunWorkspace(runID)); workspace != "" {
			return domain.DetectFrontendProject(workspace)
		}
	}
	return false, "工作区不可读"
}

func (e *Engine) newBrowserVerification(runID string, run domain.Run, nr *domain.NodeRun) *domain.BrowserVerification {
	frontend, evidence := e.detectRunFrontend(runID, run)
	bv := &domain.BrowserVerification{
		Frontend:    frontend,
		Evidence:    evidence,
		Required:    frontend,
		Attempt:     nr.Attempt,
		ReworkCount: nr.ReworkCount,
	}
	if frontend {
		bv.QAStatus = domain.BrowserQAPending
	}
	return bv
}

func (e *Engine) ensureBrowserVerification(runID string, run domain.Run, nr *domain.NodeRun) (bool, *domain.BrowserVerification) {
	if nr.BrowserVerification != nil && nr.BrowserVerification.Matches(nr) {
		frontend, evidence := e.detectRunFrontend(runID, run)
		// Missing workspace/preview facts must not downgrade an existing
		// frontend gate into a non-frontend one.
		if !frontend && nr.BrowserVerification.Required && evidence == "工作区不可读" {
			return false, nr.BrowserVerification
		}
		if nr.BrowserVerification.Frontend != frontend || nr.BrowserVerification.Evidence != evidence {
			nr.BrowserVerification.Frontend = frontend
			nr.BrowserVerification.Evidence = evidence
			nr.BrowserVerification.Required = frontend
			if frontend && nr.BrowserVerification.QAStatus == "" {
				nr.BrowserVerification.QAStatus = domain.BrowserQAPending
			}
			return true, nr.BrowserVerification
		}
		return false, nr.BrowserVerification
	}
	nr.BrowserVerification = e.newBrowserVerification(runID, run, nr)
	return true, nr.BrowserVerification
}

func browserAcceptanceGateReady(run domain.Run, nodeID string, nr *domain.NodeRun, lang locale.Language) error {
	if nr == nil || nr.Status != "waiting_approval" || (!run.AcceptsApproval() && !stalePauseAtGate(run, nr)) {
		return apperr.New(apperr.Conflict, lang.Text("当前节点不在等待人工验收状态", "This step is not waiting for human acceptance."))
	}
	if nr.RecoveryKind() != "" || nr.AwaitingRetryDecision() {
		return apperr.New(apperr.Conflict, lang.Text("节点执行异常，请先恢复执行", "This step needs recovery before browser acceptance."))
	}
	return nil
}

// OpenBrowserAcceptance creates a preview session for the waiting approval
// gate and records that the human opened the frontend preview. Non-frontend
// projects are reported as not requiring browser acceptance.
func (e *Engine) OpenBrowserAcceptance(runID, nodeID string, req *http.Request, userID int64, userName, backendURL string) (BrowserAcceptanceResult, error) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	for range 3 {
		r, ok := e.repo.RunState(runID)
		if !ok {
			return BrowserAcceptanceResult{}, apperr.New(apperr.NotFound, "run not found")
		}
		lang := locale.Language(r.ExecutionContext.Language)
		if nodeID == "" {
			return BrowserAcceptanceResult{}, apperr.New(apperr.Conflict, lang.Text("缺少人工验收节点", "Approval node is required."))
		}
		n := r.Nodes[nodeID]
		if n == nil {
			return BrowserAcceptanceResult{}, apperr.New(apperr.NotFound, "approval node not found")
		}
		if err := browserAcceptanceGateReady(r, nodeID, n, lang); err != nil {
			return BrowserAcceptanceResult{}, err
		}
		changed, bv := e.ensureBrowserVerification(runID, r, n)
		if !bv.Required {
			if changed {
				if err := e.repo.PutRunAtRevision(r, r.Revision); err != nil {
					if errors.Is(err, repo.ErrRunDecisionStale) {
						continue
					}
					return BrowserAcceptanceResult{}, err
				}
				e.publish(runID)
			}
			return BrowserAcceptanceResult{Required: false, Verification: *bv}, nil
		}
		svc := e.preview
		if svc == nil || !svc.Enabled() {
			return BrowserAcceptanceResult{}, apperr.New(apperr.Conflict, lang.Text("平台未启用前端预览，无法完成浏览器验收，请先联系管理员开启前端预览", "Frontend preview is disabled, so browser acceptance cannot be completed. Ask an administrator to enable frontend preview first."))
		}
		p, ok := e.repo.PreviewByRun(runID)
		if !ok {
			if !r.WorkflowSnapshot.Preview.Static() {
				return BrowserAcceptanceResult{}, apperr.New(apperr.Conflict, lang.Text("当前 LOOP 未启用前端预览契约，请更新模板或为 LOOP 开启前端预览后再验收", "This LOOP has no frontend preview contract. Update the LOOP template or enable frontend preview before acceptance."))
			}
			return BrowserAcceptanceResult{}, apperr.New(apperr.Conflict, lang.Text("前端预览尚未生成，请等待构建步骤完成", "The frontend preview has not been generated yet. Wait for the build step to finish."))
		}
		if !p.Serveable() {
			if p.Status == domain.PreviewFailed && r.WorkspaceCleanedAt.IsZero() {
				if build := r.Nodes[domain.PreviewBuildNodeID]; build != nil && build.Status == "succeeded" {
					if svc.ArchiveBuiltPreview(r) {
						return BrowserAcceptanceResult{}, apperr.New(apperr.Conflict, lang.Text("前端预览归档失败，已重新开始归档，请稍等几秒后再打开浏览器验收。", "The frontend preview archive failed and has been restarted. Wait a few seconds and open browser acceptance again."))
					}
				}
			}
			detail := strings.TrimSpace(p.ErrorText)
			if detail != "" {
				detail = "：" + detail
			}
			return BrowserAcceptanceResult{}, apperr.New(apperr.Conflict, lang.Text("前端预览尚未就绪（"+p.Status+"）"+detail, "The frontend preview is not ready ("+p.Status+")"+detail))
		}
		session, url, err := svc.CreateSession(p, req, backendURL)
		if err != nil {
			if errors.Is(err, domain.ErrInvalidPreviewBackendURL) {
				return BrowserAcceptanceResult{}, err
			}
			return BrowserAcceptanceResult{}, apperr.New(apperr.Conflict, err.Error())
		}
		now := time.Now().UTC()
		bv.OpenedAt = now
		bv.OpenedBy = userID
		bv.OpenedByName = userName
		bv.SessionID = session.ID
		qaPending := strings.TrimSpace(bv.QAStatus) == "" || bv.QAStatus == domain.BrowserQAPending
		qaRunning := bv.QAStatus == domain.BrowserQARunning
		if qaPending || qaRunning {
			if qaPending {
				bv.QAStatus = domain.BrowserQARunning
				bv.QAStartedAt = now
				bv.QAFinishedAt = time.Time{}
				bv.QAReportID = ""
			}
		}
		e.event(&r, nodeID, "gate.browser_acceptance_opened", lang.Text("已打开前端预览进行浏览器验收", "Frontend preview opened for browser acceptance"))
		if err := e.repo.PutRunAtRevision(r, r.Revision); err != nil {
			_ = svc.RevokeSession(session.ID)
			if errors.Is(err, repo.ErrRunDecisionStale) {
				continue
			}
			return BrowserAcceptanceResult{}, err
		}
		e.publish(runID)
		if qaPending || qaRunning {
			e.launchBrowserAcceptanceQA(runID, nodeID, req, backendURL)
		}
		return BrowserAcceptanceResult{
			Required: true, Verification: *bv, Session: session, URL: url,
		}, nil
	}
	return BrowserAcceptanceResult{}, apperr.New(apperr.Conflict, "run state changed concurrently; retry")
}

// ConfirmBrowserAcceptance records a human's confirmation that they opened
// and verified the frontend preview in a browser. The approval gate then
// accepts the acceptance.
func (e *Engine) ConfirmBrowserAcceptance(runID, nodeID string, userID int64, userName string) (domain.BrowserVerification, error) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	for range 3 {
		r, ok := e.repo.RunState(runID)
		if !ok {
			return domain.BrowserVerification{}, apperr.New(apperr.NotFound, "run not found")
		}
		lang := locale.Language(r.ExecutionContext.Language)
		n := r.Nodes[nodeID]
		if n == nil {
			return domain.BrowserVerification{}, apperr.New(apperr.NotFound, "approval node not found")
		}
		if err := browserAcceptanceGateReady(r, nodeID, n, lang); err != nil {
			return domain.BrowserVerification{}, err
		}
		changed, bv := e.ensureBrowserVerification(runID, r, n)
		if !bv.Required {
			if changed {
				if err := e.repo.PutRunAtRevision(r, r.Revision); err != nil {
					if errors.Is(err, repo.ErrRunDecisionStale) {
						continue
					}
					return domain.BrowserVerification{}, err
				}
				e.publish(runID)
			}
			return domain.BrowserVerification{}, apperr.New(apperr.Conflict, lang.Text("非前端项目无需浏览器验收", "Non-frontend projects do not need browser acceptance."))
		}
		if bv.OpenedAt.IsZero() {
			return domain.BrowserVerification{}, apperr.New(apperr.Conflict, lang.Text("请先打开前端预览进行浏览器验收，再确认通过", "Open the frontend preview for browser acceptance before confirming."))
		}
		if err := browserAcceptanceQAError(lang, bv); err != nil {
			return domain.BrowserVerification{}, err
		}
		now := time.Now().UTC()
		bv.ConfirmedAt = now
		bv.ConfirmedBy = userID
		bv.ConfirmedByName = userName
		if changed {
			n.BrowserVerification = bv
		}
		e.event(&r, nodeID, "gate.browser_acceptance_confirmed", lang.Text("已确认浏览器验收通过", "Browser acceptance confirmed"))
		if err := e.repo.PutRunAtRevision(r, r.Revision); err != nil {
			if errors.Is(err, repo.ErrRunDecisionStale) {
				continue
			}
			return domain.BrowserVerification{}, err
		}
		e.publish(runID)
		return *bv, nil
	}
	return domain.BrowserVerification{}, apperr.New(apperr.Conflict, "run state changed concurrently; retry")
}

func browserAcceptanceRequiredMessage(lang locale.Language, opened bool) error {
	if !opened {
		return apperr.New(apperr.Conflict, lang.Text("当前是前端项目，请先打开浏览器预览完成人工验收，再确认通过", "This is a frontend project. Open the browser preview and complete manual acceptance before approving."))
	}
	return apperr.New(apperr.Conflict, lang.Text("当前是前端项目，请在浏览器验收后点击「我已确认浏览器验收通过」，再确认通过", "This is a frontend project. Confirm “I verified the browser acceptance” after checking the browser preview, then approve."))
}
