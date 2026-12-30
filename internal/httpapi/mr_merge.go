package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
	"agentflow/internal/tracker"
)

func autoMergeDefaultBranches(st *repo.Store, issueID string, mr domain.DeliveryMR) []string {
	if st == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(branch string) {
		branch = strings.TrimSpace(branch)
		if branch == "" || seen[branch] {
			return
		}
		seen[branch] = true
		out = append(out, branch)
	}
	addRepo := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if repository, ok := st.Repository(id); ok {
			add(repository.DefaultBranch)
		}
	}
	addRepo(mr.RepositoryID)
	if issue, ok := st.Issue(issueID); ok {
		addRepo(issue.RepositoryID)
		for _, id := range issue.RepositoryIDs {
			addRepo(id)
		}
	}
	return out
}

func resolveAutoMergeTarget(st *repo.Store, issueID string, mr domain.DeliveryMR) (string, error) {
	targetBranch := strings.TrimSpace(mr.TargetBranch)
	if targetBranch == "" && st != nil {
		if issue, ok := st.Issue(issueID); ok {
			targetBranch = strings.TrimSpace(issue.TargetBranch)
		}
	}
	if targetBranch == "" {
		return "", fmt.Errorf("无法确定自动合并的目标分支")
	}
	// Check the fixed production names first, then the configured default
	// branch of every repository the MR or its issue touches.
	defaults := append([]string{""}, autoMergeDefaultBranches(st, issueID, mr)...)
	for _, defaultBranch := range defaults {
		if domain.RequiresMergeApprovalBranch(targetBranch, defaultBranch) {
			return "", fmt.Errorf("禁止自动合并到需要人工审批的分支 %q；请仅创建 MR 并由人工确认合并", targetBranch)
		}
	}
	return targetBranch, nil
}

// autoMergeGongfengDeliveryMR merges a managed Gongfeng MR through the
// tracker's configured MCP binding and records the merged delivery state.
func autoMergeGongfengDeliveryMR(ctx context.Context, st *repo.Store, syncSvc *tracker.Service, userID int64, issueID, sourceBranch string, mr domain.DeliveryMR) error {
	targetBranch, err := resolveAutoMergeTarget(st, issueID, mr)
	if err != nil {
		return err
	}
	return mergeGongfengDeliveryMRWithTarget(ctx, st, syncSvc, userID, issueID, sourceBranch, mr, targetBranch, "自动合并")
}

func mergeGongfengDeliveryMRWithTarget(ctx context.Context, st *repo.Store, syncSvc *tracker.Service, userID int64, issueID, sourceBranch string, mr domain.DeliveryMR, targetBranch, operationLabel string) error {
	_ = userID
	if st == nil {
		return fmt.Errorf("存储未初始化")
	}
	targetBranch = strings.TrimSpace(targetBranch)
	if targetBranch == "" {
		return fmt.Errorf("无法确定合并的目标分支")
	}
	if syncSvc == nil {
		return fmt.Errorf("未配置工蜂 MCP 服务")
	}
	project := strings.TrimSpace(mr.Project)
	if project == "" {
		if parsedProject, _, _, ok := domain.ParseDeliveryMRURL(mr.URL); ok {
			project = parsedProject
		}
	}
	if project == "" {
		return fmt.Errorf("无法识别工蜂仓库：%s", mr.URL)
	}
	sourceBranch = strings.TrimSpace(sourceBranch)
	if sourceBranch == "" {
		return fmt.Errorf("无法确定自动合并的源分支")
	}
	ref, err := syncSvc.EnsureAndMergeBranchMR(project, sourceBranch, targetBranch, fmt.Sprintf("LoopForge: %s %s → %s", operationLabel, sourceBranch, targetBranch), "")
	if err != nil {
		return fmt.Errorf("工蜂合并 MR 失败：%w", err)
	}
	if strings.TrimSpace(ref) == "" {
		return fmt.Errorf("工蜂未返回合并结果")
	}
	iid := mr.IID
	if iid <= 0 {
		if _, parsedIID, _, ok := domain.ParseDeliveryMRURL(mr.URL); ok {
			iid = parsedIID
		}
	}
	now := time.Now().UTC()
	if iid > 0 {
		_ = st.EnsureMRDeliveryState(project, iid, mr.URL, issueID)
		_ = st.UpdateMRDeliveryState(project, iid, "merged", targetBranch, now, now)
	}
	if issue, ok := st.Issue(issueID); ok {
		issue.Operations = append(issue.Operations, domain.IssueOperation{
			At:     now,
			Actor:  "LoopForge",
			Action: "merge",
			Detail: fmt.Sprintf("%s %s 到 %s 成功（%s）", operationLabel, sourceBranch, targetBranch, ref),
		})
		_ = st.PutIssue(issue)
	}
	return nil
}

// autoMergeDeliveryMR merges one GitLab/GitHub delivery MR with the responsible
// user's stored HTTP credential. Production branches must already have been
// filtered by the caller; this function re-checks them as a last safety net.
func autoMergeDeliveryMR(ctx context.Context, st *repo.Store, userID int64, issueID string, mr domain.DeliveryMR) error {
	targetBranch, err := resolveAutoMergeTarget(st, issueID, mr)
	if err != nil {
		return err
	}
	return mergeExternalDeliveryMRWithTarget(ctx, st, userID, issueID, mr, targetBranch, "自动合并")
}

func mergeExternalDeliveryMRWithTarget(ctx context.Context, st *repo.Store, userID int64, issueID string, mr domain.DeliveryMR, targetBranch, operationLabel string) error {
	project, iid, canonicalURL, ok := domain.ParseDeliveryMRURL(mr.URL)
	if !ok {
		project = strings.TrimSpace(mr.Project)
		iid = mr.IID
		canonicalURL = strings.TrimSpace(mr.URL)
	}
	if project == "" || iid <= 0 {
		return fmt.Errorf("无法识别 MR 链接：%s", mr.URL)
	}
	platform, host, path, valid := domain.ExternalMRProject(project)
	if strings.HasPrefix(project, "github:") {
		platform, host, path = domain.GitPlatformGitHub, "github.com", strings.TrimPrefix(project, "github:")
		valid = path != ""
	}
	if !valid {
		// GitHub.com may still come back without the synthetic project prefix.
		if strings.EqualFold(mr.Project, "github.com") || strings.HasPrefix(strings.ToLower(canonicalURL), "https://github.com/") {
			platform, host, path = domain.GitPlatformGitHub, "github.com", strings.TrimPrefix(strings.ToLower(strings.TrimPrefix(canonicalURL, "https://github.com/")), "/")
			if idx := strings.Index(path, "/pull/"); idx > 0 {
				path = path[:idx]
			}
			valid = host != "" && path != ""
		}
	}
	if !valid {
		return fmt.Errorf("暂不支持自动合并该托管平台：%s", mr.URL)
	}
	if st == nil {
		return fmt.Errorf("存储未初始化")
	}
	targetBranch = strings.TrimSpace(targetBranch)
	if targetBranch == "" {
		return fmt.Errorf("无法确定合并的目标分支")
	}
	cred, found := st.GitHTTPCredentialForHost(ctx, userID, host)
	if !found || strings.TrimSpace(cred.Token) == "" {
		return fmt.Errorf("当前用户未配置 %s 的 Git 访问令牌", host)
	}
	base := gitHostAPIBase(cred.GitHTTPCredential)
	if base == "" {
		return fmt.Errorf("%s 不支持从平台调用合并接口", host)
	}
	var endpoint string
	var body any
	switch platform {
	case domain.GitPlatformGitLab:
		endpoint = base + "/projects/" + url.PathEscape(path) + "/merge_requests/" + strconv.Itoa(iid) + "/merge"
		body = map[string]any{"should_remove_source_branch": false}
	case domain.GitPlatformGitHub:
		endpoint = base + "/repos/" + path + "/pulls/" + strconv.Itoa(iid) + "/merge"
		body = map[string]any{"merge_method": "merge"}
	default:
		return fmt.Errorf("不支持的合并平台 %s", platform)
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(cred.APIAuthHeader())
	if platform == domain.GitPlatformGitHub {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	client := gitHostClient(st.PlatformGitHTTPSAddresses)
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s 合并请求失败：%w", host, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		var parsed map[string]any
		if json.Unmarshal(raw, &parsed) == nil {
			for _, key := range []string{"message", "error", "errors"} {
				if value, ok := parsed[key]; ok {
					if text := strings.TrimSpace(fmt.Sprint(value)); text != "" {
						msg = text
						break
					}
				}
			}
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("%s 合并 MR !%d 失败（HTTP %d）：%s", host, iid, res.StatusCode, msg)
	}
	now := time.Now().UTC()
	if st != nil {
		_ = st.EnsureMRDeliveryState(project, iid, canonicalURL, issueID)
		_ = st.UpdateMRDeliveryState(project, iid, "merged", targetBranch, now, now)
	}
	if pdf, ok := st.Issue(issueID); ok {
		pdf.Operations = append(pdf.Operations, domain.IssueOperation{
			At:     now,
			Actor:  "LoopForge",
			Action: "merge",
			Detail: fmt.Sprintf("%s MR !%d 到 %s 成功", operationLabel, iid, targetBranch),
		})
		_ = st.PutIssue(pdf)
	}
	return nil
}
