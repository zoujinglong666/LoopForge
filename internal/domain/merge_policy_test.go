package domain

import "testing"

func TestNormalizeMergePolicy(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", MergePolicyMROnly},
		{"unknown", MergePolicyMROnly},
		{" mr_only ", MergePolicyMROnly},
		{"AUTO_MERGE_TARGET", MergePolicyAutoMergeTarget},
		{"auto_merge_target", MergePolicyAutoMergeTarget},
	} {
		if got := NormalizeMergePolicy(tc.raw); got != tc.want {
			t.Fatalf("NormalizeMergePolicy(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestRequiresMergeApprovalBranch(t *testing.T) {
	for _, tc := range []struct {
		branch string
		def    string
		want   bool
	}{
		{"master", "", true},
		{"test", "", true},
		{"Test", "main", true},
		{"refs/heads/test", "", true},
		{"dev", "", true},
		{"origin/develop", "", true},
		{"qa", "", true},
		{"staging", "", true},
		{"unlisted-default", "unlisted-default", true},
		{"feature/fix", "main", false},
		{"bugfix/zentao-1", "test", false},
		{"personal-dev", "", false},
	} {
		if got := RequiresMergeApprovalBranch(tc.branch, tc.def); got != tc.want {
			t.Fatalf("RequiresMergeApprovalBranch(%q, %q) = %v, want %v", tc.branch, tc.def, got, tc.want)
		}
	}
}

func TestIsProtectedProductionBranch(t *testing.T) {
	for _, tc := range []struct {
		branch    string
		def       string
		protected bool
	}{
		{"", "", true},
		{"master", "", true},
		{"main", "", true},
		{"prod", "", true},
		{"production", "", true},
		{"refs/heads/MASTER", "", true},
		{"origin/main", "", true},
		{"develop", "develop", true},
		{"Develop", "develop", true},
		{"develop", "master", false},
		{"feature/fix", "main", false},
		{"release/1.0", "", false},
	} {
		if got := IsProtectedProductionBranch(tc.branch, tc.def); got != tc.protected {
			t.Fatalf("IsProtectedProductionBranch(%q, %q) = %v, want %v", tc.branch, tc.def, got, tc.protected)
		}
	}
}
