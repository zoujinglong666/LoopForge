package domain

import "strings"

const (
	MergePolicyMROnly          = "mr_only"
	MergePolicyAutoMergeTarget = "auto_merge_target"
)

// NormalizeMergePolicy returns a supported delivery merge policy. Unknown
// values fall back to the safe default: keep the MR open for a person.
func NormalizeMergePolicy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case MergePolicyAutoMergeTarget:
		return MergePolicyAutoMergeTarget
	default:
		return MergePolicyMROnly
	}
}

// IsProtectedProductionBranch reports whether a branch must never be the
// target of automated modification or merge. Master/main and the repository's
// configured default branch are treated as production.
func IsProtectedProductionBranch(branch, defaultBranch string) bool {
	name := strings.ToLower(strings.TrimSpace(NormalizeBranchName(branch)))
	if name == "" {
		return true
	}
	switch name {
	case "master", "main", "prod", "production":
		return true
	}
	def := strings.ToLower(strings.TrimSpace(NormalizeBranchName(defaultBranch)))
	return def != "" && name == def
}

// SameProtectedProductionBranch checks a target branch against a repository
// context default branch.
func SameProtectedProductionBranch(branch string, repo RepositoryContext) bool {
	return IsProtectedProductionBranch(branch, repo.DefaultBranch)
}

// approvalRequiredBranches are shared integration branches that must never be
// auto-merged into: even though they are not production branches, sending code
// to test/dev/develop/qa branches requires a person to confirm the merge.
var approvalRequiredBranches = map[string]bool{
	"test": true, "dev": true, "develop": true, "development": true,
	"qa": true, "uat": true, "staging": true, "pre": true,
}

// RequiresMergeApprovalBranch reports whether a branch may only be merged into
// after explicit human confirmation. Production branches, the repository
// default branch and common test/dev integration branches are protected from
// automatic merging.
func RequiresMergeApprovalBranch(branch, defaultBranch string) bool {
	if IsProtectedProductionBranch(branch, defaultBranch) {
		return true
	}
	name := strings.ToLower(strings.TrimSpace(NormalizeBranchName(branch)))
	return approvalRequiredBranches[name]
}

// SameRequiresMergeApprovalBranch checks a target branch against a repository
// context default branch.
func SameRequiresMergeApprovalBranch(branch string, repo RepositoryContext) bool {
	return RequiresMergeApprovalBranch(branch, repo.DefaultBranch)
}
