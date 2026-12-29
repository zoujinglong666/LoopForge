package engine

import (
	"testing"

	"agentflow/internal/domain"
)

func TestDeliveryMRDefaultBranchesPerRepository(t *testing.T) {
	run := domain.Run{
		Repositories: []domain.RepositoryContext{
			{RepositoryID: "repo-a", DefaultBranch: "develop-a", WorkBranch: "bugfix/a"},
			{RepositoryID: "repo-b", DefaultBranch: "develop-b", WorkBranch: "bugfix/b"},
		},
		Repository: domain.RepositoryContext{RepositoryID: "repo-a", DefaultBranch: "develop-a"},
	}

	got := deliveryMRDefaultBranches(run, domain.DeliveryMR{RepositoryID: "repo-b"})
	if len(got) != 1 || got[0] != "develop-b" {
		t.Fatalf("matched repository defaults = %#v, want [develop-b]", got)
	}

	got = deliveryMRDefaultBranches(run, domain.DeliveryMR{})
	if len(got) != 2 || got[0] != "develop-a" || got[1] != "develop-b" {
		t.Fatalf("unmatched repository defaults = %#v, want [develop-a develop-b]", got)
	}

	source := deliveryMRSourceBranch(run, domain.DeliveryMR{RepositoryID: "repo-b"})
	if source != "bugfix/b" {
		t.Fatalf("source branch = %q, want bugfix/b", source)
	}
}
