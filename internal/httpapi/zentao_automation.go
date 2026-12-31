package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

var zentaoBugTitlePattern = regexp.MustCompile(`\[禅道 Bug #([0-9A-Za-z_-]+)\]`)

type zentaoAutomationConfig struct {
	Enabled         bool       `json:"enabled"`
	IntervalMinutes int        `json:"intervalMinutes"`
	ProductID       string     `json:"productId"`
	ProjectID       string     `json:"projectId"`
	RepositoryID    string     `json:"repositoryId"`
	WorkflowID      string     `json:"workflowId"`
	Strategy        string     `json:"strategy"`     // shared_branch, per_bug_branch
	TargetBranch    string     `json:"targetBranch"` // branch to modify (shared) or MR target (per-bug)
	EditScope       []string   `json:"editScope,omitempty"`
	MergePolicy     string     `json:"mergePolicy"` // mr_only, auto_merge_target
	OnlyMine        bool       `json:"onlyMine"`
	StatusFilter    string     `json:"statusFilter"`
	MaxPerRun       int        `json:"maxPerRun"`
	OwnerUserID     int64      `json:"ownerUserId"`
	LastRunAt       *time.Time `json:"lastRunAt,omitempty"`
	LastRunStatus   string     `json:"lastRunStatus,omitempty"`
	LastRunMessage  string     `json:"lastRunMessage,omitempty"`
	LastTrigger     string     `json:"lastTrigger,omitempty"`
	LastCreated     int        `json:"lastCreated,omitempty"`
	LastFailed      int        `json:"lastFailed,omitempty"`
}

func defaultZentaoAutomation() zentaoAutomationConfig {
	return zentaoAutomationConfig{
		IntervalMinutes: 5,
		StatusFilter:    "active",
		MaxPerRun:       3,
		OnlyMine:        true,
		Strategy:        "shared_branch",
		MergePolicy:     domain.MergePolicyMROnly,
	}
}

func normalizeAutomationConfig(cfg zentaoAutomationConfig) zentaoAutomationConfig {
	cfg.ProductID = strings.TrimSpace(cfg.ProductID)
	cfg.ProjectID = strings.TrimSpace(cfg.ProjectID)
	cfg.RepositoryID = strings.TrimSpace(cfg.RepositoryID)
	cfg.WorkflowID = strings.TrimSpace(cfg.WorkflowID)
	cfg.Strategy = strings.TrimSpace(cfg.Strategy)
	cfg.TargetBranch = strings.TrimSpace(cfg.TargetBranch)
	cfg.EditScope = domain.NormalizeEditScope(cfg.EditScope)
	cfg.StatusFilter = strings.TrimSpace(cfg.StatusFilter)
	cfg.MergePolicy = domain.NormalizeMergePolicy(cfg.MergePolicy)
	if cfg.Strategy == "shared_branch" {
		// Shared-branch runs push directly to the configured work branch. Their
		// MR targets the repository default branch, so automatic merging stays off.
		cfg.MergePolicy = domain.MergePolicyMROnly
	}
	if domain.RequiresMergeApprovalBranch(cfg.TargetBranch, "") {
		// test/dev/develop/qa and other shared branches require a person to
		// confirm the merge; never auto-merge into them.
		cfg.MergePolicy = domain.MergePolicyMROnly
	}
	return cfg
}

func (h *zentaoHandlers) loadAutomation() zentaoAutomationConfig {
	cfg := defaultZentaoAutomation()
	if h.repo == nil || h.repo.DB == nil {
		return cfg
	}
	if err := h.table(); err != nil {
		return cfg
	}
	var payload string
	if err := h.repo.DB.Raw("SELECT COALESCE(payload, '') FROM zentao_automation WHERE id = 1").Row().Scan(&payload); err != nil || strings.TrimSpace(payload) == "" {
		return cfg
	}
	var stored zentaoAutomationConfig
	if json.Unmarshal([]byte(payload), &stored) != nil {
		return cfg
	}
	if stored.IntervalMinutes <= 0 {
		stored.IntervalMinutes = cfg.IntervalMinutes
	}
	if stored.MaxPerRun <= 0 {
		stored.MaxPerRun = cfg.MaxPerRun
	}
	if strings.TrimSpace(stored.StatusFilter) == "" {
		stored.StatusFilter = cfg.StatusFilter
	}
	if strings.TrimSpace(stored.Strategy) == "" {
		stored.Strategy = cfg.Strategy
	}
	return normalizeAutomationConfig(stored)
}

func (h *zentaoHandlers) saveAutomationConfig(cfg zentaoAutomationConfig) error {
	if h.repo == nil || h.repo.DB == nil {
		return fmt.Errorf("存储未初始化")
	}
	if err := h.table(); err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return h.repo.DB.Exec(
		`INSERT INTO zentao_automation (id, payload, updated_at) VALUES (1, ?, UTC_TIMESTAMP())
		 ON DUPLICATE KEY UPDATE payload = VALUES(payload), updated_at = UTC_TIMESTAMP()`,
		string(raw),
	).Error
}

func normalizeStoredAutomation(cfg zentaoAutomationConfig) zentaoAutomationConfig {
	def := defaultZentaoAutomation()
	if cfg.IntervalMinutes <= 0 {
		cfg.IntervalMinutes = def.IntervalMinutes
	}
	if cfg.MaxPerRun <= 0 {
		cfg.MaxPerRun = def.MaxPerRun
	}
	if strings.TrimSpace(cfg.StatusFilter) == "" {
		cfg.StatusFilter = def.StatusFilter
	}
	if strings.TrimSpace(cfg.Strategy) == "" {
		cfg.Strategy = def.Strategy
	}
	return normalizeAutomationConfig(cfg)
}

func (h *zentaoHandlers) loadAutomationForUser(userID int64) zentaoAutomationConfig {
	cfg := defaultZentaoAutomation()
	if !authRequired() {
		cfg = h.loadAutomation()
		cfg.OwnerUserID = userID
		return cfg
	}
	cfg.OwnerUserID = userID
	if h.repo == nil || h.repo.DB == nil || userID <= 0 {
		return cfg
	}
	if err := h.table(); err != nil {
		return cfg
	}
	var payload string
	if err := h.repo.DB.Raw("SELECT COALESCE(payload, '') FROM zentao_user_automation WHERE user_id = ?", userID).Row().Scan(&payload); err != nil || strings.TrimSpace(payload) == "" {
		return cfg
	}
	var stored zentaoAutomationConfig
	if json.Unmarshal([]byte(payload), &stored) != nil {
		return cfg
	}
	if stored.OwnerUserID <= 0 {
		stored.OwnerUserID = userID
	}
	return normalizeStoredAutomation(stored)
}

func (h *zentaoHandlers) loadAutomationForRequest(c *gin.Context) zentaoAutomationConfig {
	if !authRequired() {
		return h.loadAutomation()
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok || user == nil || user.ID <= 0 {
		return defaultZentaoAutomation()
	}
	return h.loadAutomationForUser(user.ID)
}

func (h *zentaoHandlers) saveAutomationForUser(userID int64, cfg zentaoAutomationConfig) error {
	if !authRequired() {
		return h.saveAutomationConfig(cfg)
	}
	if h.repo == nil || h.repo.DB == nil || userID <= 0 {
		return fmt.Errorf("存储未初始化")
	}
	if err := h.table(); err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return h.repo.DB.Exec(
		`REPLACE INTO zentao_user_automation (user_id, payload, updated_at) VALUES (?, ?, ?)`,
		userID, string(raw), time.Now().UTC(),
	).Error
}

func (h *zentaoHandlers) saveAutomationForOwner(cfg zentaoAutomationConfig) error {
	if authRequired() && cfg.OwnerUserID > 0 {
		return h.saveAutomationForUser(cfg.OwnerUserID, cfg)
	}
	return h.saveAutomationConfig(cfg)
}

func (h *zentaoHandlers) loadAllAutomations() []zentaoAutomationConfig {
	if !authRequired() {
		return []zentaoAutomationConfig{h.loadAutomation()}
	}
	if h.repo == nil || h.repo.DB == nil {
		return nil
	}
	if err := h.table(); err != nil {
		return nil
	}
	var rows []struct {
		UserID  int64  `gorm:"column:user_id"`
		Payload string `gorm:"column:payload"`
	}
	if err := h.repo.DB.Table("zentao_user_automation").
		Select("user_id, COALESCE(payload, '') AS payload").Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]zentaoAutomationConfig, 0, len(rows))
	for _, row := range rows {
		var cfg zentaoAutomationConfig
		if json.Unmarshal([]byte(row.Payload), &cfg) != nil {
			continue
		}
		if cfg.OwnerUserID <= 0 {
			cfg.OwnerUserID = row.UserID
		}
		out = append(out, normalizeStoredAutomation(cfg))
	}
	return out
}

func zentaoAutomationOwner(h *zentaoHandlers, existing int64, requested int64, loginUserID int64) int64 {
	valid := func(id int64) bool {
		if id <= 0 {
			return false
		}
		_, ok := h.repo.User(id)
		return ok
	}
	if valid(existing) {
		return existing
	}
	if valid(loginUserID) {
		return loginUserID
	}
	if valid(requested) {
		return requested
	}
	for _, user := range h.repo.Users() {
		if user.PlatformRole == domain.PlatformRoleAdmin {
			return user.ID
		}
	}
	return 0
}

// requireAutomationManager limits ZenTao scheduled dispatch changes to the
// project owner or a platform administrator. The scheduler can create issues
// and start LOOP runs under the stored execution account, so ordinary
// logged-in users must not edit it.
func (h *zentaoHandlers) requireAutomationManager(c *gin.Context, projectID string) bool {
	if !authRequired() || h.isPlatformAdmin(c.Request) {
		return true
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok || user == nil || user.ID <= 0 {
		return true
	}
	project, found := h.repo.Project(strings.TrimSpace(projectID))
	if found && project.OwnerID == user.ID {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "只有项目 Owner 或平台管理员可以管理禅道定时派活"})
	return false
}

func (h *zentaoHandlers) validateAutomation(cfg *zentaoAutomationConfig) error {
	*cfg = normalizeAutomationConfig(*cfg)
	if cfg.ProductID == "" {
		return fmt.Errorf("请选择禅道产品")
	}
	if cfg.IntervalMinutes < 1 || cfg.IntervalMinutes > 1440 {
		return fmt.Errorf("定时间隔需为 1–1440 分钟")
	}
	if cfg.MaxPerRun < 1 || cfg.MaxPerRun > 20 {
		return fmt.Errorf("单次最多派发数量需为 1–20")
	}
	switch cfg.Strategy {
	case "shared_branch", "per_bug_branch":
	default:
		return fmt.Errorf("请选择有效的分支策略")
	}
	switch cfg.StatusFilter {
	case "", "all", "active", "feedback", "resolved", "closed", "postponed":
	default:
		return fmt.Errorf("请选择有效的 Bug 状态")
	}
	if _, ok := h.repo.Project(cfg.ProjectID); !ok {
		return fmt.Errorf("请选择有效的 LoopForge 项目")
	}
	repository, ok := h.repo.Repository(cfg.RepositoryID)
	if !ok || repository.ProjectID != cfg.ProjectID {
		return fmt.Errorf("请选择当前项目下的代码仓库")
	}
	if cfg.WorkflowID == "" {
		return fmt.Errorf("请选择 Bug 修复 LOOP")
	}
	if _, ok := h.repo.Workflow(cfg.WorkflowID); !ok {
		return fmt.Errorf("Bug 修复 LOOP 不存在")
	}
	if cfg.TargetBranch == "" {
		return fmt.Errorf("请先配置修改目标分支")
	}
	if domain.IsProtectedProductionBranch(cfg.TargetBranch, repository.DefaultBranch) {
		return fmt.Errorf("分支 %s 是生产分支（master/main/仓库默认分支），不能用于自动修改或自动合并；请选择非生产分支", cfg.TargetBranch)
	}
	if cfg.MergePolicy == domain.MergePolicyAutoMergeTarget &&
		domain.RequiresMergeApprovalBranch(cfg.TargetBranch, repository.DefaultBranch) {
		cfg.MergePolicy = domain.MergePolicyMROnly
	}
	return nil
}

func (h *zentaoHandlers) automation(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	cfg := h.loadAutomationForRequest(c)
	if cfg.ProjectID != "" && !h.requireProjectReader(c, cfg.ProjectID) {
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, cfg)
}

func (h *zentaoHandlers) saveAutomation(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	var body zentaoAutomationConfig
	if !decode(c, &body) {
		return
	}
	loginUserID := int64(0)
	if current, ok := h.requestUser(c.Request, true); ok && current != nil {
		loginUserID = current.ID
	}
	existing := h.loadAutomationForRequest(c)
	body = normalizeAutomationConfig(body)
	if body.ProjectID != "" && !h.requireAutomationManager(c, body.ProjectID) {
		return
	}
	if body.StatusFilter == "" {
		body.StatusFilter = "active"
	}
	if authRequired() {
		body.OwnerUserID = loginUserID
	} else {
		body.OwnerUserID = zentaoAutomationOwner(h, existing.OwnerUserID, body.OwnerUserID, loginUserID)
	}
	body.LastRunAt, body.LastRunStatus, body.LastRunMessage, body.LastTrigger, body.LastCreated, body.LastFailed =
		existing.LastRunAt, existing.LastRunStatus, existing.LastRunMessage, existing.LastTrigger, existing.LastCreated, existing.LastFailed
	if body.OwnerUserID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无法确定定时任务的执行账号"})
		return
	}
	if err := h.validateAutomation(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if authRequired() {
		if err := h.saveAutomationForUser(loginUserID, body); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "保存定时派活配置失败：" + err.Error()})
			return
		}
	} else if err := h.saveAutomationConfig(body); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存定时派活配置失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, body)
}

func (h *zentaoHandlers) runAutomation(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	cfg := h.loadAutomationForRequest(c)
	if cfg.ProjectID != "" && !h.requireAutomationManager(c, cfg.ProjectID) {
		return
	}
	loginUserID := int64(0)
	if current, ok := h.requestUser(c.Request, true); ok && current != nil {
		loginUserID = current.ID
	}
	if authRequired() {
		cfg.OwnerUserID = loginUserID
	} else if cfg.OwnerUserID == 0 {
		cfg.OwnerUserID = zentaoAutomationOwner(h, 0, 0, loginUserID)
	}
	if err := h.validateAutomation(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.automationMu.Lock()
	defer h.automationMu.Unlock()
	updated, err := h.executeAutomation(c.Request.Context(), cfg, "manual")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "automation": updated})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "automation": updated})
}

func (h *zentaoHandlers) startAutomation(ctx context.Context) {
	if h == nil || h.repo == nil || h.repo.DB == nil || ctx == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.automationTick(ctx)
			}
		}
	}()
}

func (h *zentaoHandlers) automationTick(ctx context.Context) {
	if !h.automationMu.TryLock() {
		return
	}
	defer h.automationMu.Unlock()
	for _, cfg := range h.loadAllAutomations() {
		if !cfg.Enabled || cfg.OwnerUserID == 0 {
			continue
		}
		if cfg.LastRunAt != nil && time.Since(*cfg.LastRunAt) < time.Duration(cfg.IntervalMinutes)*time.Minute {
			continue
		}
		updated, _ := h.executeAutomation(ctx, cfg, "timer")
		_ = h.saveAutomationForOwner(updated)
	}
}

func (h *zentaoHandlers) executeAutomation(ctx context.Context, cfg zentaoAutomationConfig, trigger string) (zentaoAutomationConfig, error) {
	cfg = normalizeAutomationConfig(cfg)
	now := time.Now().UTC()
	cfg.LastRunAt = &now
	cfg.LastTrigger = trigger
	finish := func(status, message string, created, failed int, runErr error) (zentaoAutomationConfig, error) {
		cfg.LastRunStatus = status
		cfg.LastRunMessage = message
		cfg.LastCreated = created
		cfg.LastFailed = failed
		_ = h.saveAutomationForOwner(cfg)
		return cfg, runErr
	}
	settings := h.loadSettings()
	if authRequired() {
		settings = h.loadSettingsForUser(cfg.OwnerUserID)
	}
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		return finish("failed", "禅道连接尚未配置", 0, 0, fmt.Errorf("禅道连接尚未配置"))
	}
	if _, ok := h.repo.Repository(cfg.RepositoryID); !ok {
		return finish("failed", "代码仓库不存在", 0, 0, fmt.Errorf("代码仓库不存在"))
	}
	client := newZentaoClient(settings, h.httpClient())
	status := strings.TrimSpace(cfg.StatusFilter)
	if status == "all" {
		status = ""
	}
	bugs, err := client.listBugs(cfg.ProductID, status, 1, 200)
	if err != nil {
		return finish("failed", "读取禅道 Bug 失败："+err.Error(), 0, 0, err)
	}
	bugs = h.loadBugAIDescriptions(settings, bugs)
	existing := map[string]bool{}
	failedIssues := map[string]domain.Issue{}
	for _, issue := range h.repo.ProjectIssues(cfg.ProjectID) {
		bugIDs := zentaoBugIDsFromTitle(issue.Title)
		if len(bugIDs) == 0 {
			continue
		}
		// A cancelled issue created by a failed dispatch attempt is retried in
		// place on a later tick instead of creating an endless trail of new
		// cancelled issues for the same ZenTao bug.
		if strings.EqualFold(strings.TrimSpace(issue.Status), "cancelled") &&
			strings.EqualFold(strings.TrimSpace(issue.CloseSource), "automation_failed") {
			for _, id := range bugIDs {
				if _, ok := failedIssues[id]; !ok {
					failedIssues[id] = issue
				}
			}
			continue
		}
		for _, id := range bugIDs {
			existing[id] = true
		}
	}
	account := strings.ToLower(strings.TrimSpace(settings.Account))
	owner, _ := h.repo.User(cfg.OwnerUserID)
	actor := strings.TrimSpace(owner.LoginName)
	if owner.ChineseName != "" {
		if actor != "" {
			actor += "(" + owner.ChineseName + ")"
		} else {
			actor = owner.ChineseName
		}
	}
	if actor == "" {
		actor = "LoopForge 定时任务"
	}
	created, failed, skipped := 0, 0, 0
	var failures []string
	for _, bug := range bugs {
		if bug.ID == "" {
			continue
		}
		if cfg.OnlyMine && account != "" && !strings.EqualFold(strings.TrimSpace(bug.AssignedTo), account) {
			continue
		}
		if existing[bug.ID] {
			skipped++
			continue
		}
		if created+failed >= cfg.MaxPerRun {
			break
		}
		branchLabel := cfg.TargetBranch
		if cfg.Strategy == "per_bug_branch" {
			branchLabel = "bugfix/zentao-" + bug.ID + "（从 " + cfg.TargetBranch + " 创建并合入该分支）"
		}
		retryIssue, retrying := failedIssues[bug.ID]
		issueID := fmt.Sprintf("issue-%d", time.Now().UnixNano())
		if retrying {
			issueID = retryIssue.ID
			_, _ = h.repo.PatchIssue(issueID, func(current *domain.Issue) error {
				current.Status = "backlog"
				current.CloseSource = ""
				current.Title = fmt.Sprintf("[禅道 Bug #%s] %s", bug.ID, bug.Title)
				current.Description = zentaoAutomationDescription(bug, cfg)
				current.AssigneeUserID = cfg.OwnerUserID
				current.WorkflowID = cfg.WorkflowID
				current.RepositoryID = cfg.RepositoryID
				current.RepositoryIDs = []string{cfg.RepositoryID}
				current.EditScope = domain.NormalizeEditScope(cfg.EditScope)
				if cfg.Strategy == "shared_branch" {
					current.BaseBranch = cfg.TargetBranch
					current.TargetBranch = ""
					current.MergePolicy = domain.MergePolicyMROnly
				} else {
					current.BaseBranch = ""
					current.TargetBranch = cfg.TargetBranch
					current.MergePolicy = cfg.MergePolicy
				}
				current.Operations = append(current.Operations, domain.IssueOperation{
					At:     time.Now().UTC(),
					Actor:  actor,
					Action: "retry_dispatch",
					Detail: "重试定时派活（禅道 Bug #" + bug.ID + "，目标分支 " + branchLabel + "）",
				})
				return nil
			})
		} else {
			issue := domain.Issue{
				ID:             issueID,
				ProjectID:      cfg.ProjectID,
				Title:          fmt.Sprintf("[禅道 Bug #%s] %s", bug.ID, bug.Title),
				Description:    zentaoAutomationDescription(bug, cfg),
				Status:         "backlog",
				Priority:       "medium",
				Kind:           "issue",
				Source:         "local",
				AssigneeUserID: cfg.OwnerUserID,
				WorkflowID:     cfg.WorkflowID,
				RepositoryID:   cfg.RepositoryID,
				RepositoryIDs:  []string{cfg.RepositoryID},
				EditScope:      domain.NormalizeEditScope(cfg.EditScope),
				CreatedAt:      time.Now().UTC(),
				UpdatedAt:      time.Now().UTC(),
				Operations: []domain.IssueOperation{{
					At:     time.Now().UTC(),
					Actor:  actor,
					Action: "create",
					Detail: "定时任务从禅道创建需求（目标分支 " + branchLabel + "）",
				}},
			}
			if cfg.Strategy == "shared_branch" {
				issue.BaseBranch = cfg.TargetBranch
				issue.MergePolicy = domain.MergePolicyMROnly
			} else {
				issue.TargetBranch = cfg.TargetBranch
				issue.MergePolicy = cfg.MergePolicy
			}
			if err := h.repo.PutIssue(issue); err != nil {
				failed++
				failures = append(failures, fmt.Sprintf("#%s 创建需求失败：%v", bug.ID, err))
				continue
			}
		}
		rerun := retrying && h.repo.IssueHasTaskForWorkflow(issueID, cfg.WorkflowID)
		_, dispatchErr := dispatchIssue(h.deps, dispatchRequest{
			Language:      "zh",
			IssueID:       issueID,
			WorkflowID:    cfg.WorkflowID,
			TriggerOrigin: "zentao_schedule",
			TriggerUserID: cfg.OwnerUserID,
			Rerun:         rerun,
		})
		if dispatchErr != nil {
			failed++
			failures = append(failures, fmt.Sprintf("#%s 派发失败：%v", bug.ID, dispatchErr))
			_, _ = h.repo.PatchIssue(issueID, func(current *domain.Issue) error {
				current.Status = "cancelled"
				current.CloseSource = "automation_failed"
				current.Operations = append(current.Operations, domain.IssueOperation{
					At:     time.Now().UTC(),
					Actor:  actor,
					Action: "dispatch_failed",
					Detail: dispatchErr.Error(),
				})
				return nil
			})
			continue
		}
		existing[bug.ID] = true
		created++
		_, _ = h.repo.PatchIssue(issueID, func(current *domain.Issue) error {
			current.Operations = append(current.Operations, domain.IssueOperation{
				At:     time.Now().UTC(),
				Actor:  actor,
				Action: "dispatch",
				Detail: "定时派活（禅道 Bug #" + bug.ID + "，目标分支 " + branchLabel + "）",
			})
			return nil
		})
	}
	message := fmt.Sprintf("发现 %d 条匹配 Bug，新派发 %d 个，跳过已派发 %d 个", len(bugs), created, skipped)
	if failed > 0 {
		message += fmt.Sprintf("，失败 %d 个：%s", failed, strings.Join(failures, "；"))
	}
	runStatus := "success"
	if failed > 0 && created == 0 {
		runStatus = "failed"
	} else if failed > 0 {
		runStatus = "partial"
	}
	var runErr error
	if runStatus == "failed" {
		runErr = fmt.Errorf("%s", strings.Join(failures, "；"))
	}
	return finish(runStatus, message, created, failed, runErr)
}

func zentaoBugIDsFromTitle(title string) []string {
	matches := zentaoBugTitlePattern.FindAllStringSubmatch(title, -1)
	ids := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) > 1 && strings.TrimSpace(match[1]) != "" {
			ids = append(ids, match[1])
		}
	}
	return ids
}

func zentaoAutomationDescription(bug zentaoBug, cfg zentaoAutomationConfig) string {
	lines := []string{
		fmt.Sprintf("禅道 Bug #%s：%s", bug.ID, bug.Title),
		fmt.Sprintf("严重程度：%s · 优先级：%s · 状态：%s", bug.Severity, bug.Priority, bug.Status),
		"仓库：" + cfg.RepositoryID,
		"目标分支：" + cfg.TargetBranch,
	}
	if scope := domain.NormalizeEditScope(cfg.EditScope); len(scope) > 0 {
		lines = append(lines, "允许修改范围（只允许改这些文件/目录）："+strings.Join(scope, "、"))
	}
	if cfg.Strategy == "shared_branch" {
		lines = append(lines, "修改方式：人工验收通过后在目标分支提交推送；MR 仅指向仓库默认主分支，推送与合并都必须经过人工确认，test/dev/master/main 等需审批分支严禁自动合并。")
	} else if cfg.MergePolicy == domain.MergePolicyAutoMergeTarget {
		lines = append(lines, "修改方式：每个 Bug 从目标分支创建独立修复分支；修复完成后自动合并到目标分支（test/dev/master/main 等需审批分支与仓库默认分支永不自动合并）。")
	} else {
		lines = append(lines, "修改方式：每个 Bug 从目标分支创建独立修复分支；仅创建 MR，不自动合并，等待人工确认。")
	}
	if bug.URL != "" {
		lines = append(lines, "禅道链接："+bug.URL)
	}
	if note := strings.TrimSpace(bug.AIDescription); note != "" {
		lines = append(lines, "", "AI 修复描述（给 AI 改代码用，优先级最高；与下方禅道原始描述冲突时以此为准）：", note)
		lines = append(lines, "", "Bug 原始描述 / 重现步骤（仅作背景参考，不要偏离 AI 修复描述）：", bug.Description)
	} else {
		lines = append(lines, "", "Bug 描述 / 重现步骤：", bug.Description)
	}
	lines = append(lines, "", "定位要求：先检索并确认根因对应的具体文件路径、符号和行号，在 design.md 写出「受影响文件」清单后再修改；只改最小必要文件，补充必要验证并说明修改内容与结果。")
	return strings.Join(lines, "\n")
}
