package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agentflow/internal/domain"
)

func TestMaterializeRequirementSnapshot(t *testing.T) {
	workspace := t.TempDir()
	snapshot := &domain.RunRequirementSnapshot{Title: "财务十四期", Markdown: "## 本期需求：财务十四期\n\n- 验收标准：只改指定文件\n"}
	ctx := WithRequirementSnapshot(context.Background(), snapshot)
	if got := requirementSnapshotFromContext(ctx); got != snapshot {
		t.Fatalf("requirement snapshot context = %+v", got)
	}
	if err := materializeRequirementSnapshot(workspace, snapshot); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(domain.RequirementInputRelPath)))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != snapshot.Markdown {
		t.Fatalf("snapshot file = %q, want %q", data, snapshot.Markdown)
	}
	// Second call must be idempotent across nodes in the same run.
	if err := materializeRequirementSnapshot(workspace, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := materializeRequirementSnapshot(workspace, nil); err != nil {
		t.Fatal(err)
	}
}
