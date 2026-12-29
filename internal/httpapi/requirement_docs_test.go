package httpapi

import (
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/locale"
	"agentflow/internal/repo"
)

func TestRequirementIterationFreezesPublishedVersionContext(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	now := time.Now().UTC()
	doc := requirementDoc{
		ID: "reqdoc-test", ProjectID: "proj", CategoryPath: "财务/组装拆卸单", Title: "导出需求",
		Status: "published", Version: 1, Content: "发布版本内容：导出只允许勾选子件",
		ChangeNote: "v1", CreatedAt: now, UpdatedAt: now,
	}
	if err := saveRequirementDoc(s, doc); err != nil {
		t.Fatal(err)
	}
	version := requirementDocVersion{
		ID: "reqver-test-1", DocID: doc.ID, Version: 1, Content: doc.Content,
		ChangeNote: "v1", ContentHash: requirementContentHash(doc.Content), CreatedAt: now,
	}
	if err := saveRequirementVersion(s, version); err != nil {
		t.Fatal(err)
	}
	// Editing the working draft must not change what the pinned iteration sees.
	doc.Content = "未发布草稿：这段内容不能被已冻结版本引用"
	doc.Status = "draft"
	doc.UpdatedAt = now.Add(time.Minute)
	if err := saveRequirementDoc(s, doc); err != nil {
		t.Fatal(err)
	}
	iteration := requirementIteration{
		ID: "reqiter-test", ProjectID: "proj", Name: "财务十四期-导出", Period: "2026-12",
		Status: "active", Acceptance: "导出结果只包含勾选子件",
		Items:     []requirementIterationItem{{DocID: doc.ID, Version: 1}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := saveRequirementIteration(s, iteration); err != nil {
		t.Fatal(err)
	}
	issue := domain.Issue{ProjectID: "proj", RequirementIterationID: iteration.ID}
	ctx, err := requirementContextForIssue(s, issue, locale.Chinese)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"财务十四期-导出", "本期验收标准", "财务/组装拆卸单", "导出需求", "发布版本内容：导出只允许勾选子件", "导出结果只包含勾选子件"} {
		if !strings.Contains(ctx, want) {
			t.Fatalf("requirement context missing %q:\n%s", want, ctx)
		}
	}
	if strings.Contains(ctx, "未发布草稿") {
		t.Fatalf("requirement context leaked unpublished draft content:\n%s", ctx)
	}
}

func TestRequirementContextRejectsMissingVersion(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	doc := requirementDoc{ID: "reqdoc-draft", ProjectID: "proj", Title: "草稿", CategoryPath: "仓储", Status: "draft"}
	if err := saveRequirementDoc(s, doc); err != nil {
		t.Fatal(err)
	}
	issue := domain.Issue{ProjectID: "proj", RequirementDocID: doc.ID}
	if _, err := requirementContextForIssue(s, issue, locale.Chinese); err == nil || !strings.Contains(err.Error(), "尚未发布版本") {
		t.Fatalf("unpublished requirement doc error = %v", err)
	}
}
