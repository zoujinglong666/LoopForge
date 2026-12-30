package httpapi

import (
	"net/http"
	"strings"

	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

func browserAcceptanceActor(h *runsHandlers, c *gin.Context) (int64, string) {
	user, ok := h.requestUser(c.Request, true)
	if ok && user != nil {
		name := strings.TrimSpace(user.ChineseName)
		if name == "" {
			name = strings.TrimSpace(user.LoginName)
		}
		if name == "" {
			name = "人工验收"
		}
		return user.ID, name
	}
	return 0, "人工验收"
}

func (h *runsHandlers) browserAcceptanceNodeID(c *gin.Context, runID, requested string) (string, bool) {
	nodeID := strings.TrimSpace(requested)
	if nodeID != "" {
		return nodeID, true
	}
	run, err := h.repo.RunWithNodes(runID)
	if err != nil || run.ID == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
		return "", false
	}
	for _, definition := range run.WorkflowSnapshot.Nodes {
		if nr := run.Nodes[definition.ID]; nr != nil && nr.Status == "waiting_approval" {
			return definition.ID, true
		}
	}
	for id, nr := range run.Nodes {
		if nr != nil && nr.Status == "waiting_approval" {
			return id, true
		}
	}
	c.JSON(http.StatusConflict, gin.H{"error": "run is not waiting for approval"})
	return "", false
}

// browserAcceptanceOpen creates the run preview session for a waiting frontend
// approval gate and records that the reviewer opened it in a browser.
func (h *runsHandlers) browserAcceptanceOpen(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		NodeID     string  `json:"nodeId"`
		BackendURL *string `json:"backendUrl"`
	}
	if !decodeOptional(c, &req) {
		return
	}
	if h.rejectNonSOPControl(c, id) || rejectBlockedIssueRun(h.deps, c, id) {
		return
	}
	nodeID, ok := h.browserAcceptanceNodeID(c, id, req.NodeID)
	if !ok || !h.requireRunNodeApprover(c, id, nodeID) {
		return
	}
	userID, userName := browserAcceptanceActor(h, c)
	backendURL := ""
	if req.BackendURL != nil {
		backendURL = *req.BackendURL
	}
	result, err := h.engine.OpenBrowserAcceptance(id, nodeID, c.Request, userID, userName, backendURL)
	if err != nil {
		respond(c, err)
		return
	}
	body := gin.H{
		"required":            result.Required,
		"browserVerification": result.Verification,
	}
	if result.Required {
		body["id"] = result.Session.ID
		body["previewId"] = result.Session.PreviewID
		body["url"] = result.URL
		body["backendUrl"] = result.Session.BackendURL
		body["expiresAt"] = result.Session.ExpiresAt
	}
	c.JSON(http.StatusOK, body)
}

// browserAcceptanceConfirm records the human's confirmation that they checked
// the opened frontend preview and found it acceptable.
func (h *runsHandlers) browserAcceptanceConfirm(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		NodeID string `json:"nodeId"`
	}
	if !decodeOptional(c, &req) {
		return
	}
	if h.rejectNonSOPControl(c, id) || rejectBlockedIssueRun(h.deps, c, id) {
		return
	}
	nodeID, ok := h.browserAcceptanceNodeID(c, id, req.NodeID)
	if !ok || !h.requireRunNodeApprover(c, id, nodeID) {
		return
	}
	userID, userName := browserAcceptanceActor(h, c)
	verification, err := h.engine.ConfirmBrowserAcceptance(id, nodeID, userID, userName)
	if err != nil {
		respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":                  true,
		"browserVerification": verification,
	})
}

func browserQAReportNodeID(run domain.Run, requested string) string {
	nodeID := strings.TrimSpace(requested)
	if nodeID != "" {
		return nodeID
	}
	for _, definition := range run.WorkflowSnapshot.Nodes {
		if nr := run.Nodes[definition.ID]; nr != nil && nr.Status == "waiting_approval" && nr.BrowserVerification != nil {
			return definition.ID
		}
	}
	for id, nr := range run.Nodes {
		if nr != nil && nr.BrowserVerification != nil {
			return id
		}
	}
	return ""
}

func (h *runsHandlers) browserAcceptanceQA(c *gin.Context) {
	runID := c.Param("id")
	run, ok := h.repo.RunState(runID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
		return
	}
	nodeID := browserQAReportNodeID(run, c.Query("nodeId"))
	var verification *domain.BrowserVerification
	if nr := run.Nodes[nodeID]; nr != nil {
		verification = nr.BrowserVerification
	}
	history := h.repo.BrowserQAReportsForRunNode(runID, nodeID)
	var report *domain.BrowserQAReport
	if verification != nil && strings.TrimSpace(verification.QAReportID) != "" {
		if stored, found := h.repo.BrowserQAReport(verification.QAReportID); found {
			report = &stored
		}
	}
	if len(history) > 10 {
		history = history[:10]
	}
	c.JSON(http.StatusOK, gin.H{
		"report":              report,
		"reports":             history,
		"browserVerification": verification,
	})
}

func (h *runsHandlers) retryBrowserAcceptanceQA(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		NodeID     string  `json:"nodeId"`
		BackendURL *string `json:"backendUrl"`
	}
	if !decodeOptional(c, &req) {
		return
	}
	if h.rejectNonSOPControl(c, id) || rejectBlockedIssueRun(h.deps, c, id) {
		return
	}
	nodeID, ok := h.browserAcceptanceNodeID(c, id, req.NodeID)
	if !ok || !h.requireRunNodeApprover(c, id, nodeID) {
		return
	}
	backendURL := ""
	if req.BackendURL != nil {
		backendURL = *req.BackendURL
	}
	verification, err := h.engine.TriggerBrowserAcceptanceQA(id, nodeID, c.Request, backendURL)
	if err != nil {
		respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":                  true,
		"browserVerification": verification,
	})
}

func (h *runsHandlers) browserAcceptanceQAScreenshot(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if len(key) != 64 {
		c.JSON(http.StatusNotFound, gin.H{"error": "screenshot not found"})
		return
	}
	for _, r := range key {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			c.JSON(http.StatusNotFound, gin.H{"error": "screenshot not found"})
			return
		}
	}
	data, _, ok := h.repo.PreviewBlob(key)
	if !ok || len(data) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "screenshot not found"})
		return
	}
	ct := "image/jpeg"
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		ct = "image/png"
	}
	c.Header("Cache-Control", "private, max-age=3600")
	c.Data(http.StatusOK, ct, data)
}
