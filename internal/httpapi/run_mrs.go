package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

func loadRunForMRResolution(st *repo.Store, runID string) (domain.Run, bool) {
	run, ok := st.RunState(runID)
	if !ok {
		return domain.Run{}, false
	}
	for i, artifact := range run.Artifacts {
		if artifact.Content != "" || domain.MRArtifactPriority(artifact.Name, artifact.Path, artifact.NodeID) <= 0 {
			continue
		}
		if stored, found := st.Artifact(run.ID, artifact.ID); found {
			run.Artifacts[i] = stored
		}
	}
	return run, true
}

func resolveRunMRs(st *repo.Store, run domain.Run) []domain.DeliveryMR {
	mrs := domain.ResolveRunDeliveryMRs(run, nil)
	if len(mrs) == 0 {
		var text strings.Builder
		for id, nr := range run.Nodes {
			if nr == nil || !strings.EqualFold(strings.TrimSpace(id), "mr") {
				continue
			}
			text.WriteString(nr.Output)
			text.WriteString("\n")
			text.WriteString(nr.Error)
			if nr.GateResult != nil {
				text.WriteString("\n")
				text.WriteString(nr.GateResult.Reason)
				text.WriteString("\n")
				text.WriteString(nr.GateResult.Summary)
			}
		}
		if text.Len() > 0 {
			copyRun := run
			copyRun.Artifacts = append(append([]domain.Artifact{}, run.Artifacts...), domain.Artifact{
				Name: "mr-body", NodeID: "mr", Content: text.String(),
			})
			mrs = domain.ResolveRunDeliveryMRs(copyRun, nil)
		}
	}
	keys := make([]domain.MRDeliveryKey, 0, len(mrs))
	for _, mr := range mrs {
		keys = append(keys, domain.MRDeliveryKey{Project: mr.Project, IID: mr.IID})
	}
	states := st.MRDeliveryStatesMap(keys)
	for i := range mrs {
		mr := &mrs[i]
		if mr.SourceBranch == "" || mr.TargetBranch == "" || mr.RepositoryID == "" {
			rc := findRunRepositoryForMR(run, *mr)
			if rc != nil {
				if mr.RepositoryID == "" {
					mr.RepositoryID = rc.RepositoryID
				}
				if mr.Repository == "" {
					mr.Repository = rc.Name
				}
				if mr.TargetBranch == "" {
					mr.TargetBranch = rc.BaseBranch
				}
				if mr.SourceBranch == "" {
					mr.SourceBranch = rc.WorkBranch
				}
			}
		}
		if mr.State == "" {
			mr.State = "opened"
		}
		if row, ok := states[domain.MRDeliveryKey{Project: mr.Project, IID: mr.IID}]; ok {
			state := strings.ToLower(strings.TrimSpace(row.State))
			if state == "reopened" {
				state = "opened"
			}
			if state != "" && state != "unknown" {
				mr.State = state
			}
			if mr.TargetBranch == "" {
				mr.TargetBranch = row.TargetBranch
			}
		}
	}
	return mrs
}

func findRunRepositoryForMR(run domain.Run, mr domain.DeliveryMR) *domain.RepositoryContext {
	contexts := run.RepositoryContexts()
	if len(contexts) == 0 {
		return nil
	}
	for i := range contexts {
		rc := contexts[i]
		if mr.RepositoryID != "" && rc.RepositoryID == mr.RepositoryID {
			return &rc
		}
		if mr.Repository != "" && strings.EqualFold(rc.Name, mr.Repository) {
			return &rc
		}
	}
	for i := range contexts {
		rc := contexts[i]
		_, _, _, external := domain.ExternalMRProject(mr.Project)
		if !external && !strings.HasPrefix(mr.Project, "github:") && strings.EqualFold(rc.GongfengProjectID, mr.Project) {
			return &rc
		}
	}
	if len(contexts) == 1 {
		return &contexts[0]
	}
	return nil
}

func (h *runsHandlers) runMRs(c *gin.Context) {
	run, ok := loadRunForMRResolution(h.repo, c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
		return
	}
	mrs := resolveRunMRs(h.repo, run)
	if mrs == nil {
		mrs = []domain.DeliveryMR{}
	}
	c.JSON(http.StatusOK, gin.H{"mrs": mrs})
}

func (h *runsHandlers) mergeRunMRs(c *gin.Context) {
	runID := c.Param("id")
	run, ok := loadRunForMRResolution(h.repo, runID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if !decode(c, &req) {
		return
	}
	requestedURL := strings.TrimSpace(req.URL)
	if requestedURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "mr url is required"})
		return
	}
	mrs := resolveRunMRs(h.repo, run)
	var target *domain.DeliveryMR
	for i := range mrs {
		if strings.EqualFold(strings.TrimSpace(mrs[i].URL), requestedURL) {
			target = &mrs[i]
			break
		}
	}
	if target == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "merge request not found for this run"})
		return
	}
	if strings.EqualFold(target.State, "merged") {
		c.JSON(http.StatusOK, gin.H{"mrs": mrs, "merged": true})
		return
	}
	if strings.EqualFold(target.State, "closed") {
		c.JSON(http.StatusConflict, gin.H{"error": "该 MR 已关闭，不能合入目标分支"})
		return
	}
	user, _ := h.requestUser(c.Request, true)
	userID := user.ID
	issueID := strings.TrimSpace(run.ExecutionContext.IssueID)
	targetBranch := strings.TrimSpace(target.TargetBranch)
	if targetBranch == "" && issueID != "" {
		if issue, found := h.repo.Issue(issueID); found {
			targetBranch = strings.TrimSpace(issue.TargetBranch)
		}
	}
	if targetBranch == "" {
		if rc := findRunRepositoryForMR(run, *target); rc != nil {
			targetBranch = strings.TrimSpace(rc.BaseBranch)
		}
	}
	if targetBranch == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无法确定 MR 即将合入的目标分支"})
		return
	}
	sourceBranch := strings.TrimSpace(target.SourceBranch)
	if sourceBranch == "" {
		if rc := findRunRepositoryForMR(run, *target); rc != nil {
			sourceBranch = strings.TrimSpace(rc.WorkBranch)
		}
	}
	project := strings.TrimSpace(target.Project)
	if project == "" || target.IID <= 0 {
		if parsedProject, parsedIID, _, parsed := domain.ParseDeliveryMRURL(target.URL); parsed {
			project, target.IID = parsedProject, parsedIID
			target.Project = project
		}
	}
	if project == "" || target.IID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无法识别 MR 链接"})
		return
	}
	_ = h.repo.EnsureMRDeliveryState(project, target.IID, target.URL, "")

	ctx := c.Request.Context()
	_, _, _, external := domain.ExternalMRProject(project)
	if external || strings.HasPrefix(project, "github:") || strings.HasPrefix(strings.ToLower(target.URL), "https://github.com/") {
		if err := mergeExternalDeliveryMRWithTarget(ctx, h.repo, userID, "", *target, targetBranch, "人工确认合并"); err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}
	} else {
		if err := mergeGongfengDeliveryMRWithTarget(ctx, h.repo, h.sync, userID, "", sourceBranch, *target, targetBranch, "人工确认合并"); err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}
	}
	now := time.Now().UTC()
	if issueID != "" {
		if issue, found := h.repo.Issue(issueID); found {
			_, actorName := browserAcceptanceActor(h, c)
			issue.Operations = append(issue.Operations, domain.IssueOperation{
				At:          now,
				Actor:       actorName,
				ActorUserID: userID,
				Action:      "merge",
				Detail:      fmt.Sprintf("人工确认合并 MR !%d 到 %s 成功", target.IID, targetBranch),
			})
			_ = h.repo.PutIssue(issue)
		}
	}
	mrs = resolveRunMRs(h.repo, run)
	for i := range mrs {
		if strings.EqualFold(strings.TrimSpace(mrs[i].URL), requestedURL) {
			mrs[i].State = "merged"
		}
	}
	c.JSON(http.StatusOK, gin.H{"mrs": mrs, "merged": true})
}
