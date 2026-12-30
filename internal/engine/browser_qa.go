package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"agentflow/internal/apperr"
	"agentflow/internal/config"
	"agentflow/internal/domain"
	"agentflow/internal/locale"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
)

func browserAcceptanceQAError(lang locale.Language, bv *domain.BrowserVerification) error {
	if bv == nil || strings.TrimSpace(bv.QAStatus) == "" {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(bv.QAStatus)) {
	case domain.BrowserQAPassed:
		return nil
	case domain.BrowserQAPending, domain.BrowserQARunning:
		return apperr.New(apperr.Conflict, lang.Text(
			"自动冒烟、接口/控制台检查和多视口截图回归正在运行，请等待完成后再确认",
			"Automatic smoke, console/API and multi-viewport visual checks are still running. Wait for them to finish before confirming.",
		))
	case domain.BrowserQAFailed:
		return apperr.New(apperr.Conflict, lang.Text(
			"自动验收门禁未通过，请先查看验收报告并修复问题，再重跑自动验收",
			"The automatic acceptance gate failed. Review the report, fix the problems, then rerun the automatic checks.",
		))
	case domain.BrowserQAUnavailable:
		return apperr.New(apperr.Conflict, lang.Text(
			"未检测到可用的自动验收浏览器，无法完成自动验收门禁，请配置 Chromium 后重试",
			"No headless browser is available for automatic acceptance. Configure Chromium and retry.",
		))
	default:
		return apperr.New(apperr.Conflict, lang.Text("自动验收尚未通过", "Automatic acceptance checks have not passed yet."))
	}
}

func previewQAAutoRequest() *http.Request {
	raw := strings.TrimSpace(config.Current().APIBase)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return nil
	}
	req.Host = u.Host
	if strings.EqualFold(u.Scheme, "https") {
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	return req
}

// maybeAutoStartBrowserAcceptanceQA starts the automatic gate as soon as the
// frontend preview is ready, so a reviewer does not have to wait for a manual
// trigger or repeat the same check after every rework.
func (e *Engine) maybeAutoStartBrowserAcceptanceQA(runID, nodeID string) {
	if e == nil || e.preview == nil || !e.preview.Enabled() {
		return
	}
	run, ok := e.repo.RunState(runID)
	if !ok {
		return
	}
	nr := run.Nodes[nodeID]
	if nr == nil || nr.BrowserVerification == nil || !nr.BrowserVerification.Required {
		return
	}
	var definition *domain.WorkflowNode
	for i := range run.WorkflowSnapshot.Nodes {
		if run.WorkflowSnapshot.Nodes[i].ID == nodeID {
			definition = &run.WorkflowSnapshot.Nodes[i]
			break
		}
	}
	if definition == nil || definition.Type != "approval" {
		return
	}
	if run.WorkflowSnapshot.Preview == nil || !run.WorkflowSnapshot.Preview.Static() {
		return
	}
	go func() {
		deadline := time.Now().Add(5 * time.Minute)
		for time.Now().Before(deadline) {
			current, ok := e.repo.RunState(runID)
			if !ok {
				return
			}
			curNode := current.Nodes[nodeID]
			if curNode == nil || curNode.Status != "waiting_approval" || curNode.BrowserVerification == nil ||
				!curNode.BrowserVerification.Matches(curNode) || !curNode.BrowserVerification.Required {
				return
			}
			status := strings.ToLower(strings.TrimSpace(curNode.BrowserVerification.QAStatus))
			if status == domain.BrowserQAPassed || status == domain.BrowserQAFailed || status == domain.BrowserQAUnavailable || status == domain.BrowserQARunning {
				return
			}
			p, ok := e.repo.PreviewByRun(runID)
			if ok {
				if p.Serveable() {
					req := previewQAAutoRequest()
					if req == nil {
						return
					}
					_, _ = e.TriggerBrowserAcceptanceQA(runID, nodeID, req, "")
					return
				}
				if p.Status == domain.PreviewFailed || p.Status == domain.PreviewSkipped || p.Status == domain.PreviewDeleted || p.Status == domain.PreviewExpired {
					return
				}
			}
			time.Sleep(time.Second)
		}
	}()
}

func (e *Engine) launchBrowserAcceptanceQA(runID, nodeID string, req *http.Request, backendURL string) {
	key := runID + "|" + nodeID
	e.qaMu.Lock()
	if e.qaRunning == nil {
		e.qaRunning = map[string]bool{}
	}
	if e.qaRunning[key] {
		e.qaMu.Unlock()
		return
	}
	e.qaRunning[key] = true
	e.qaMu.Unlock()
	var cloned *http.Request
	if req != nil {
		cloned = req.Clone(context.Background())
		cloned.Body = nil
		cloned.RequestURI = ""
	}
	go func() {
		defer func() {
			e.qaMu.Lock()
			delete(e.qaRunning, key)
			e.qaMu.Unlock()
		}()
		e.runBrowserAcceptanceQA(runID, nodeID, cloned, backendURL)
	}()
}

// TriggerBrowserAcceptanceQA starts (or restarts) the automatic browser QA
// gate for a waiting frontend approval node.
func (e *Engine) TriggerBrowserAcceptanceQA(runID, nodeID string, req *http.Request, backendURL string) (domain.BrowserVerification, error) {
	e.stateMu.Lock()
	for range 3 {
		r, ok := e.repo.RunState(runID)
		if !ok {
			e.stateMu.Unlock()
			return domain.BrowserVerification{}, apperr.New(apperr.NotFound, "run not found")
		}
		lang := locale.Language(r.ExecutionContext.Language)
		n := r.Nodes[nodeID]
		if n == nil {
			e.stateMu.Unlock()
			return domain.BrowserVerification{}, apperr.New(apperr.NotFound, "approval node not found")
		}
		if err := browserAcceptanceGateReady(r, nodeID, n, lang); err != nil {
			e.stateMu.Unlock()
			return domain.BrowserVerification{}, err
		}
		changed, bv := e.ensureBrowserVerification(runID, r, n)
		if !bv.Required {
			if changed {
				if err := e.repo.PutRunAtRevision(r, r.Revision); err != nil {
					if errors.Is(err, repo.ErrRunDecisionStale) {
						continue
					}
					e.stateMu.Unlock()
					return domain.BrowserVerification{}, err
				}
				e.publish(runID)
			}
			e.stateMu.Unlock()
			return domain.BrowserVerification{}, apperr.New(apperr.Conflict, lang.Text("非前端项目无需自动验收", "Non-frontend projects do not need automatic acceptance."))
		}
		if strings.EqualFold(bv.QAStatus, domain.BrowserQARunning) {
			e.stateMu.Unlock()
			e.launchBrowserAcceptanceQA(runID, nodeID, req, backendURL)
			return *bv, nil
		}
		now := time.Now().UTC()
		bv.QAStatus = domain.BrowserQARunning
		bv.QAStartedAt = now
		bv.QAFinishedAt = time.Time{}
		bv.QAReportID = ""
		bv.ConfirmedAt = time.Time{}
		bv.ConfirmedBy, bv.ConfirmedByName = 0, ""
		e.event(&r, nodeID, "gate.browser_qa_started", lang.Text("开始自动冒烟与截图回归检查", "Automatic smoke and visual regression checks started"))
		if err := e.repo.PutRunAtRevision(r, r.Revision); err != nil {
			if errors.Is(err, repo.ErrRunDecisionStale) {
				continue
			}
			e.stateMu.Unlock()
			return domain.BrowserVerification{}, err
		}
		e.stateMu.Unlock()
		e.publish(runID)
		e.launchBrowserAcceptanceQA(runID, nodeID, req, backendURL)
		return *bv, nil
	}
	e.stateMu.Unlock()
	return domain.BrowserVerification{}, apperr.New(apperr.Conflict, "run state changed concurrently; retry")
}

func browserQARunProjectID(e *Engine, run domain.Run) string {
	if id := strings.TrimSpace(run.ExecutionContext.ProjectID); id != "" {
		return id
	}
	if id := strings.TrimSpace(run.WorkflowSnapshot.ProjectID); id != "" {
		return id
	}
	if issueID := strings.TrimSpace(run.ExecutionContext.IssueID); issueID != "" && e.repo != nil {
		if issue, ok := e.repo.Issue(issueID); ok {
			return strings.TrimSpace(issue.ProjectID)
		}
	}
	return ""
}

func (e *Engine) runBrowserAcceptanceQA(runID, nodeID string, req *http.Request, backendURL string) {
	started := time.Now().UTC()
	report := domain.BrowserQAReport{
		ID: fmt.Sprintf("bqa-%d", started.UnixNano()), RunID: runID, NodeID: nodeID,
		Status: domain.BrowserQAFailed, StartedAt: started,
		Checks: []domain.BrowserQACheck{}, Screenshots: []domain.BrowserQAScreenshot{}, Steps: []domain.BrowserQAStep{},
	}
	finishReport := func() {
		if report.FinishedAt.IsZero() {
			report.FinishedAt = time.Now().UTC()
		}
		report.DurationMs = report.FinishedAt.Sub(report.StartedAt).Milliseconds()
		if report.Status == "" || report.Status == domain.BrowserQARunning {
			report.Status = domain.BrowserQAFailed
		}
		e.commitBrowserQAReport(runID, nodeID, report)
	}
	run, ok := e.repo.RunState(runID)
	if !ok {
		finishReport()
		return
	}
	node := run.Nodes[nodeID]
	if node == nil || node.BrowserVerification == nil || !node.BrowserVerification.Matches(node) ||
		!strings.EqualFold(node.BrowserVerification.QAStatus, domain.BrowserQARunning) {
		return
	}
	report.Attempt = node.Attempt
	report.ReworkCount = node.ReworkCount
	report.ProjectID = browserQARunProjectID(e, run)
	report.IssueID = strings.TrimSpace(run.ExecutionContext.IssueID)

	svc := e.preview
	if svc == nil || !svc.Enabled() {
		report.Status = domain.BrowserQAUnavailable
		report.ErrorText = "前端预览服务未启用"
		report.Checks = append(report.Checks, domain.BrowserQACheck{ID: "preview", Group: "browser", Name: "前端预览可用", Status: domain.BrowserQACheckFailed, Detail: report.ErrorText})
		finishReport()
		return
	}
	p, ok := e.repo.PreviewByRun(runID)
	if !ok || !p.Serveable() {
		report.Status = domain.BrowserQAUnavailable
		report.ErrorText = "前端预览尚未就绪"
		report.Checks = append(report.Checks, domain.BrowserQACheck{ID: "preview", Group: "browser", Name: "前端预览可用", Status: domain.BrowserQACheckFailed, Detail: report.ErrorText})
		finishReport()
		return
	}
	session, previewURL, err := svc.CreateSession(p, req, backendURL)
	if err != nil {
		report.Status = domain.BrowserQAUnavailable
		report.ErrorText = err.Error()
		report.Checks = append(report.Checks, domain.BrowserQACheck{ID: "preview", Group: "browser", Name: "前端预览可用", Status: domain.BrowserQACheckFailed, Detail: err.Error()})
		finishReport()
		return
	}
	defer func() { _ = svc.RevokeSession(session.ID) }()

	baselines := map[string]runtime.BrowserQABaseline{}
	if prev, found := e.repo.BrowserQABaseline(report.ProjectID, report.IssueID, report.ID); found {
		for _, shot := range prev.Screenshots {
			if strings.TrimSpace(shot.ScreenshotKey) == "" {
				continue
			}
			if data, _, ok := e.repo.PreviewBlob(shot.ScreenshotKey); ok && len(data) > 0 {
				baselines[shot.Name] = runtime.BrowserQABaseline{Bytes: data, Key: shot.ScreenshotKey}
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	runner := e.browserQARun
	if runner == nil {
		runner = runtime.RunBrowserQA
	}
	result, runErr := runner(ctx, runtime.BrowserQAOptions{
		URL: previewURL, Baseline: baselines, Timeout: 90 * time.Second, VisualThreshold: 5,
	})
	if runErr != nil {
		report.Status = domain.BrowserQAFailed
		report.ErrorText = runErr.Error()
		report.Checks = append(report.Checks, domain.BrowserQACheck{ID: "browser", Group: "browser", Name: "自动浏览器检查", Status: domain.BrowserQACheckFailed, Detail: runErr.Error()})
	} else {
		if result.Report.StartedAt.IsZero() {
			result.Report.StartedAt = started
		}
		if result.Report.FinishedAt.IsZero() {
			result.Report.FinishedAt = time.Now().UTC()
		}
		result.Report.ID = report.ID
		result.Report.RunID = report.RunID
		result.Report.NodeID = report.NodeID
		result.Report.ProjectID = report.ProjectID
		result.Report.IssueID = report.IssueID
		result.Report.Attempt = report.Attempt
		result.Report.ReworkCount = report.ReworkCount
		if result.Report.Status == "" {
			result.Report.Status = domain.BrowserQAFailed
		}
		report = result.Report
		for _, data := range result.Screenshots {
			if len(data) == 0 {
				continue
			}
			sum := sha256.Sum256(data)
			_ = e.repo.PutPreviewBlob(hex.EncodeToString(sum[:]), data)
		}
	}
	finishReport()
}

func (e *Engine) commitBrowserQAReport(runID, nodeID string, report domain.BrowserQAReport) {
	_ = e.repo.PutBrowserQAReport(report)
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	for range 3 {
		r, ok := e.repo.RunState(runID)
		if !ok {
			return
		}
		n := r.Nodes[nodeID]
		if n == nil || n.BrowserVerification == nil || !n.BrowserVerification.Matches(n) ||
			n.BrowserVerification.Attempt != report.Attempt || n.BrowserVerification.ReworkCount != report.ReworkCount ||
			!strings.EqualFold(n.BrowserVerification.QAStatus, domain.BrowserQARunning) {
			return
		}
		lang := locale.Language(r.ExecutionContext.Language)
		bv := n.BrowserVerification
		bv.QAStatus = report.Status
		bv.QAReportID = report.ID
		bv.QAFinishedAt = report.FinishedAt
		message := lang.Text("自动验收通过", "Automatic acceptance passed")
		if report.Status != domain.BrowserQAPassed {
			failed := 0
			for _, check := range report.Checks {
				if check.Status == domain.BrowserQACheckFailed {
					failed++
				}
			}
			if report.Status == domain.BrowserQAUnavailable {
				message = lang.Text("自动验收不可用：", "Automatic acceptance unavailable: ") + report.ErrorText
			} else {
				message = fmt.Sprintf(lang.Text("自动验收未通过（%d 项失败）", "Automatic acceptance failed (%d checks)"), failed)
			}
		}
		e.event(&r, nodeID, "gate.browser_qa_"+report.Status, message)
		if err := e.repo.PutRunAtRevision(r, r.Revision); err != nil {
			if errors.Is(err, repo.ErrRunDecisionStale) {
				continue
			}
			return
		}
		e.publish(runID)
		return
	}
}
