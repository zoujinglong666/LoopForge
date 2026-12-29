package repo

import (
	"testing"

	"agentflow/internal/domain"
)

func TestRunRequirementSnapshotPersists(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	want := &domain.RunRequirementSnapshot{
		Title: "财务十四期", Period: "2026-12", Acceptance: "只改指定文件",
		Documents: []domain.RequirementDocSnapshot{{DocID: "doc-1", Title: "导出需求", Version: 2}},
		Markdown:  "## 本期需求：财务十四期\n\n验收标准",
	}
	if err := s.PutRun(domain.Run{ID: "run-req-snapshot", Status: "running", Nodes: map[string]*domain.NodeRun{}, Requirement: want}); err != nil {
		t.Fatal(err)
	}
	got, ok := s.RunProgress("run-req-snapshot")
	if !ok || got.Requirement == nil {
		t.Fatalf("requirement snapshot not reloaded: ok=%v run=%+v", ok, got)
	}
	if got.Requirement.Title != want.Title || got.Requirement.Markdown != want.Markdown || len(got.Requirement.Documents) != 1 || got.Requirement.Documents[0].Version != 2 {
		t.Fatalf("requirement snapshot = %+v, want %+v", got.Requirement, want)
	}
}
