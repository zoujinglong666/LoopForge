package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/gitwork"

	"github.com/gin-gonic/gin"
)

// repositoryBranches lists branches of a repository for branch pickers.
// Remote repositories are queried with the requesting user's own Git
// credentials; a local-only repository falls back to its local branches.
func (h *catalogHandlers) repositoryBranches(c *gin.Context) {
	repository, ok := h.repo.Repository(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "repository not found"})
		return
	}
	if !h.requireProjectReader(c, repository.ProjectID) {
		return
	}
	user, signedIn := h.requestUser(c.Request, true)
	if authRequired() && !signedIn {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()

	remote := strings.TrimSpace(repository.CloneURL)
	localPath := strings.TrimSpace(repository.LocalPath)
	if remote == "" && localPath == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "仓库未配置克隆地址"})
		return
	}

	var (
		out            string
		runErr         error
		branches       []string
		credentialHost string
		hasCredential  bool
	)
	if remote == "" {
		out, runErr = gitwork.Run(ctx, localPath, "for-each-ref", "--format=%(refname:short)", "refs/heads")
		branches = parseRefNames(out)
	} else {
		if repository.Provider == domain.RepositoryProviderSSH || gitwork.IsSSHReference(remote) {
			keys := h.repo.GitSSHKeysForRemotes(user.ID, []string{remote})
			if keys[remote] == "" {
				c.JSON(http.StatusBadRequest, gin.H{
					"error": gitwork.ErrSSHKeyRequired.Error(),
					"code":  "git_credentials_required",
				})
				return
			}
			ctx = gitwork.WithSSHKnownHostsLookup(ctx, h.repo.PlatformSSHKnownHosts)
			ctx = gitwork.WithSSHKeys(ctx, keys)
		} else if endpoint, ok := gitwork.GitHTTPRemoteEndpoint(remote); ok {
			if endpoint.Scheme == "http" {
				if allowed, authErr := h.repo.PlatformGitHTTPHostAuthorized(ctx, endpoint.Authority); authErr != nil || !allowed {
					c.JSON(http.StatusBadRequest, gin.H{"error": "当前 HTTP Git 主机未授权，请联系平台管理员"})
					return
				}
			}
			credentialHost = endpoint.Scope()
			if credential, found := h.repo.GitHTTPCredentialForHost(ctx, user.ID, endpoint.Scope()); found {
				hasCredential = true
				ctx = gitwork.WithHTTPCredentials(ctx, map[string]gitwork.HTTPCredential{
					endpoint.Scope(): {Username: credential.GitUsername(), Token: credential.Token},
				})
			}
		}
		workspace, tempErr := os.MkdirTemp("", "loopforge-repo-branches-")
		if tempErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "暂时无法创建 Git 查询目录"})
			return
		}
		defer os.RemoveAll(workspace)
		out, runErr = gitwork.Run(ctx, workspace, "ls-remote", "--heads", "--", remote)
		branches = parseRemoteHeads(out)
	}
	if runErr != nil {
		detail := runErr.Error()
		if credentialHost != "" && isGitAuthError(detail) {
			message := fmt.Sprintf("无法读取 %s 的远程分支：尚未配置 Git 访问令牌。请在下方填写访问令牌后重试。", credentialHost)
			if hasCredential {
				message = fmt.Sprintf("无法读取 %s 的远程分支：已保存的 Git 访问令牌无效或权限不足，请更新访问令牌后重试。", credentialHost)
			}
			c.JSON(http.StatusBadGateway, gin.H{
				"error": message,
				"code":  "git_credentials_required",
				"host":  credentialHost,
			})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "读取远程分支失败：" + detail})
		return
	}

	sort.Strings(branches)
	c.JSON(http.StatusOK, gin.H{
		"branches":      branches,
		"defaultBranch": repository.DefaultBranch,
	})
}

func isGitAuthError(detail string) bool {
	lower := strings.ToLower(detail)
	for _, needle := range []string{
		"could not read username",
		"could not read password",
		"terminal prompts disabled",
		"authentication failed",
		"permission denied",
		"access denied",
		"http basic",
		"401",
		"403",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// parseRemoteHeads extracts branch names from `git ls-remote --heads` output.
func parseRemoteHeads(out string) []string {
	seen := map[string]bool{}
	branches := make([]string, 0)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		ref := fields[1]
		if !strings.HasPrefix(ref, "refs/heads/") {
			continue
		}
		name := strings.TrimPrefix(ref, "refs/heads/")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		branches = append(branches, name)
	}
	return branches
}

// parseRefNames extracts names from `git for-each-ref` output.
func parseRefNames(out string) []string {
	seen := map[string]bool{}
	branches := make([]string, 0)
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		branches = append(branches, name)
	}
	return branches
}
