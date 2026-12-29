package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func newAutomationTestHandlers(t *testing.T) (*zentaoHandlers, *repo.Store) {
	t.Helper()
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.PutProject(domain.Project{ID: "proj", Key: "PROJ", Name: "Project"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRepository(domain.Repository{
		ID: "repo", ProjectID: "proj", Provider: domain.RepositoryProviderHTTPS,
		Name: "Repo", DefaultBranch: "develop",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutWorkflow(domain.WorkflowDefinition{
		ID: "wf", Name: "Bug fix", ProjectID: "proj", Shared: true,
	}); err != nil {
		t.Fatal(err)
	}
	h := &zentaoHandlers{deps: &deps{repo: s}}
	return h, s
}

func TestValidateAutomationNormalizesMergePolicy(t *testing.T) {
	h, _ := newAutomationTestHandlers(t)
	base := zentaoAutomationConfig{
		IntervalMinutes: 5, ProductID: "7", ProjectID: "proj", RepositoryID: "repo",
		WorkflowID: "wf", Strategy: "shared_branch", TargetBranch: "feature/fix",
		StatusFilter: "active", MaxPerRun: 3,
	}

	shared := base
	shared.MergePolicy = domain.MergePolicyAutoMergeTarget
	if err := h.validateAutomation(&shared); err != nil {
		t.Fatalf("shared_branch validation failed: %v", err)
	}
	if shared.MergePolicy != domain.MergePolicyMROnly {
		t.Fatalf("shared_branch mergePolicy = %q, want %q", shared.MergePolicy, domain.MergePolicyMROnly)
	}

	perBug := base
	perBug.Strategy = "per_bug_branch"
	perBug.MergePolicy = domain.MergePolicyAutoMergeTarget
	if err := h.validateAutomation(&perBug); err != nil {
		t.Fatalf("per_bug_branch validation failed: %v", err)
	}
	if perBug.MergePolicy != domain.MergePolicyAutoMergeTarget {
		t.Fatalf("per_bug_branch mergePolicy = %q, want %q", perBug.MergePolicy, domain.MergePolicyAutoMergeTarget)
	}

	for _, target := range []string{"test", "dev", "qa", "staging"} {
		approval := base
		approval.Strategy = "per_bug_branch"
		approval.TargetBranch = target
		approval.MergePolicy = domain.MergePolicyAutoMergeTarget
		if err := h.validateAutomation(&approval); err != nil {
			t.Fatalf("per_bug_branch target %q should normalize instead of failing: %v", target, err)
		}
		if approval.MergePolicy != domain.MergePolicyMROnly {
			t.Fatalf("per_bug_branch target %q mergePolicy = %q, want %q", target, approval.MergePolicy, domain.MergePolicyMROnly)
		}
	}

	unknown := base
	unknown.Strategy = "per_bug_branch"
	unknown.MergePolicy = "something-else"
	if err := h.validateAutomation(&unknown); err != nil {
		t.Fatalf("unknown merge policy should normalize: %v", err)
	}
	if unknown.MergePolicy != domain.MergePolicyMROnly {
		t.Fatalf("unknown mergePolicy = %q, want %q", unknown.MergePolicy, domain.MergePolicyMROnly)
	}
}

func TestValidateAutomationNormalizesEditScope(t *testing.T) {
	h, _ := newAutomationTestHandlers(t)
	cfg := zentaoAutomationConfig{
		IntervalMinutes: 5, ProductID: "7", ProjectID: "proj", RepositoryID: "repo",
		WorkflowID: "wf", Strategy: "shared_branch", TargetBranch: "feature/fix",
		EditScope: []string{" src/views/a.vue \n./src/components/b/", "../escape", "/etc/passwd", "src/views/a.vue"},
		StatusFilter: "active", MaxPerRun: 3, MergePolicy: domain.MergePolicyMROnly,
	}
	if err := h.validateAutomation(&cfg); err != nil {
		t.Fatalf("validate automation failed: %v", err)
	}
	if got := strings.Join(cfg.EditScope, ","); got != "src/views/a.vue,src/components/b" {
		t.Fatalf("normalized editScope = %q", got)
	}
}

func TestValidateAutomationRejectsProductionBranches(t *testing.T) {
	h, _ := newAutomationTestHandlers(t)
	for _, branch := range []string{"master", "main", "prod", "production", "develop", "origin/develop"} {
		cfg := zentaoAutomationConfig{
			IntervalMinutes: 5, ProductID: "7", ProjectID: "proj", RepositoryID: "repo",
			WorkflowID: "wf", Strategy: "per_bug_branch", TargetBranch: branch,
			StatusFilter: "active", MaxPerRun: 3, MergePolicy: domain.MergePolicyMROnly,
		}
		if err := h.validateAutomation(&cfg); err == nil {
			t.Fatalf("branch %q was accepted as automation target", branch)
		}
	}
	cfg := zentaoAutomationConfig{
		IntervalMinutes: 5, ProductID: "7", ProjectID: "proj", RepositoryID: "repo",
		WorkflowID: "wf", Strategy: "per_bug_branch", TargetBranch: "feature/fix",
		StatusFilter: "active", MaxPerRun: 3, MergePolicy: domain.MergePolicyMROnly,
	}
	if err := h.validateAutomation(&cfg); err != nil {
		t.Fatalf("non-production branch rejected: %v", err)
	}
}

func TestLoadAutomationNormalizesLegacyStoredPolicy(t *testing.T) {
	h, _ := newAutomationTestHandlers(t)
	seed := func(cfg zentaoAutomationConfig) zentaoAutomationConfig {
		t.Helper()
		if err := h.table(); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.repo.DB.Exec("DELETE FROM zentao_automation WHERE id = 1").Error; err != nil {
			t.Fatal(err)
		}
		if err := h.repo.DB.Exec("INSERT INTO zentao_automation (id, payload, updated_at) VALUES (1, ?, CURRENT_TIMESTAMP)", string(raw)).Error; err != nil {
			t.Fatal(err)
		}
		return h.loadAutomation()
	}

	loaded := seed(zentaoAutomationConfig{
		Enabled: false, IntervalMinutes: 5, ProductID: "7", ProjectID: "proj",
		RepositoryID: "repo", WorkflowID: "wf", Strategy: "shared_branch",
		TargetBranch: "feature/fix", MergePolicy: domain.MergePolicyAutoMergeTarget,
		StatusFilter: "active", MaxPerRun: 3,
	})
	if loaded.MergePolicy != domain.MergePolicyMROnly {
		t.Fatalf("legacy shared_branch mergePolicy = %q, want %q", loaded.MergePolicy, domain.MergePolicyMROnly)
	}

	loaded = seed(zentaoAutomationConfig{
		Enabled: false, IntervalMinutes: 5, ProductID: "7", ProjectID: "proj",
		RepositoryID: "repo", WorkflowID: "wf", Strategy: "per_bug_branch",
		TargetBranch: "feature/fix", MergePolicy: domain.MergePolicyAutoMergeTarget,
		StatusFilter: "active", MaxPerRun: 3,
	})
	if loaded.MergePolicy != domain.MergePolicyAutoMergeTarget {
		t.Fatalf("per_bug_branch mergePolicy = %q, want %q", loaded.MergePolicy, domain.MergePolicyAutoMergeTarget)
	}

	loaded = seed(zentaoAutomationConfig{
		Enabled: false, IntervalMinutes: 5, ProductID: "7", ProjectID: "proj",
		RepositoryID: "repo", WorkflowID: "wf", Strategy: "per_bug_branch",
		TargetBranch: "dev", MergePolicy: domain.MergePolicyAutoMergeTarget,
		StatusFilter: "active", MaxPerRun: 3,
	})
	if loaded.MergePolicy != domain.MergePolicyMROnly {
		t.Fatalf("legacy dev auto-merge mergePolicy = %q, want %q", loaded.MergePolicy, domain.MergePolicyMROnly)
	}
}

func TestResolveAutoMergeTargetUsesRepositoryDefaultBranch(t *testing.T) {
	_, s := newAutomationTestHandlers(t)
	issue := domain.Issue{
		ID: "issue-1", ProjectID: "proj", Title: "bug",
		RepositoryID: "repo", RepositoryIDs: []string{"repo"},
		TargetBranch: "develop",
	}
	if err := s.PutIssue(issue); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		mr   domain.DeliveryMR
	}{
		{"issue target falls back to repository default branch", domain.DeliveryMR{URL: "https://example/mr/1"}},
		{"MR target is repository default branch", domain.DeliveryMR{URL: "https://example/mr/2", TargetBranch: "origin/develop"}},
		{"MR target is fixed production name", domain.DeliveryMR{URL: "https://example/mr/3", TargetBranch: "master"}},
		{"MR repository resolves default branch", domain.DeliveryMR{URL: "https://example/mr/4", RepositoryID: "repo", TargetBranch: "develop"}},
		{"shared test branch requires approval", domain.DeliveryMR{URL: "https://example/mr/5", RepositoryID: "repo", TargetBranch: "test"}},
		{"shared dev branch requires approval", domain.DeliveryMR{URL: "https://example/mr/6", RepositoryID: "repo", TargetBranch: "dev"}},
	} {
		if target, err := resolveAutoMergeTarget(s, issue.ID, tc.mr); err == nil {
			t.Fatalf("%s: expected rejection, got target %q", tc.name, target)
		} else if !strings.Contains(err.Error(), "禁止自动合并到需要人工审批的分支") {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
	}

	if target, err := resolveAutoMergeTarget(s, issue.ID, domain.DeliveryMR{
		URL: "https://example/mr/7", RepositoryID: "repo", TargetBranch: "feature/fix",
	}); err != nil || target != "feature/fix" {
		t.Fatalf("non-production MR target = %q, err=%v", target, err)
	}

	noTarget := domain.Issue{
		ID: "issue-2", ProjectID: "proj", Title: "bug",
		RepositoryID: "repo", RepositoryIDs: []string{"repo"},
	}
	if err := s.PutIssue(noTarget); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveAutoMergeTarget(s, noTarget.ID, domain.DeliveryMR{URL: "https://example/mr/8"}); err == nil {
		t.Fatal("empty merge target should be rejected")
	}
}
