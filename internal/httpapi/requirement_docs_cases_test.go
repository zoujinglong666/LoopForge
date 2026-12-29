package httpapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/engine"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
	"agentflow/internal/tracker"
)

func TestRequirementCategoryMoveReorderAndDocSort(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	h := New(st, engine.New(st, runtime.NewManager(filepath.Join(t.TempDir(), "workspaces"))), tracker.NewService(), "", "")

	doc := requestJSON[requirementDoc](t, h, http.MethodPost, "/api/requirement-docs", map[string]any{
		"projectId": "req-project", "title": "移动测试", "categoryPath": "财务/子分类", "content": "# 内容",
	}, http.StatusOK)
	requestJSON[requirementCategory](t, h, http.MethodPost, "/api/requirement-doc-categories", map[string]any{
		"projectId": "req-project", "parentPath": "", "name": "仓储",
	}, http.StatusOK)

	movedCategory := requestJSON[map[string]any](t, h, http.MethodPut, "/api/requirement-doc-categories/meta", map[string]any{
		"projectId": "req-project", "path": "财务/子分类", "parentPath": "仓储", "sortOrder": 2,
	}, http.StatusOK)
	if movedCategory["path"] != "仓储/子分类" {
		t.Fatalf("moved category response = %v", movedCategory)
	}
	detail := requestJSON[map[string]any](t, h, http.MethodGet, "/api/requirement-docs/"+doc.ID, nil, http.StatusOK)
	document, _ := detail["document"].(map[string]any)
	if document["categoryPath"] != "仓储/子分类" {
		t.Fatalf("doc category after category move = %v", document)
	}
	order := requestJSON[map[string]any](t, h, http.MethodPut, "/api/requirement-doc-categories/meta", map[string]any{
		"projectId": "req-project", "path": "仓储/子分类", "sortOrder": 1,
	}, http.StatusOK)
	orderedCategory, _ := order["category"].(map[string]any)
	if orderedCategory["sortOrder"] != float64(1) {
		t.Fatalf("category response = %v, want sortOrder 1", order)
	}

	sorted := requestJSON[requirementDoc](t, h, http.MethodPut, "/api/requirement-docs/"+doc.ID+"/meta", map[string]any{
		"sortOrder": 3,
	}, http.StatusOK)
	if sorted.SortOrder != 3 {
		t.Fatalf("doc sortOrder = %d, want 3", sorted.SortOrder)
	}
	saved := requestJSON[requirementDoc](t, h, http.MethodPut, "/api/requirement-docs", map[string]any{
		"id": doc.ID, "projectId": "req-project", "title": doc.Title, "categoryPath": sorted.CategoryPath, "content": "# 更新内容", "status": "draft",
	}, http.StatusOK)
	if saved.SortOrder != 3 {
		t.Fatalf("draft save dropped sortOrder: %+v", saved)
	}

	// Moving a category into itself or its descendant must be rejected.
	rec := performZentaoRequest(t, h, http.MethodPut, "/api/requirement-doc-categories/meta", `{"projectId":"req-project","path":"仓储","parentPath":"仓储/子分类"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("move into descendant status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRequirementCategoriesTreeRenameMetaAndImages(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	h := New(st, engine.New(st, runtime.NewManager(filepath.Join(t.TempDir(), "workspaces"))), tracker.NewService(), "", "")

	doc := requestJSON[requirementDoc](t, h, http.MethodPost, "/api/requirement-docs", map[string]any{
		"projectId": "req-project", "title": "财务十四期", "categoryPath": "财务/旧分类", "content": "# 需求\n\n正文",
	}, http.StatusOK)
	if doc.CategoryPath != "财务/旧分类" {
		t.Fatalf("created doc category = %q", doc.CategoryPath)
	}
	category := requestJSON[requirementCategory](t, h, http.MethodPost, "/api/requirement-doc-categories", map[string]any{
		"projectId": "req-project", "parentPath": "财务/旧分类", "name": "子分类",
	}, http.StatusOK)
	if category.Path != "财务/旧分类/子分类" {
		t.Fatalf("created category = %+v", category)
	}

	renamed := requestJSON[map[string]any](t, h, http.MethodPut, "/api/requirement-doc-categories", map[string]any{
		"projectId": "req-project", "path": "财务/旧分类", "name": "新分类",
	}, http.StatusOK)
	if renamed["path"] != "财务/新分类" {
		t.Fatalf("rename response = %v", renamed)
	}
	detail := requestJSON[map[string]any](t, h, http.MethodGet, "/api/requirement-docs/"+doc.ID, nil, http.StatusOK)
	document, _ := detail["document"].(map[string]any)
	if document["categoryPath"] != "财务/新分类" {
		t.Fatalf("doc after category rename = %v", document)
	}
	categories := requestJSON[map[string]any](t, h, http.MethodGet, "/api/requirement-doc-categories?projectId=req-project", nil, http.StatusOK)
	list, _ := categories["categories"].([]any)
	foundNested := false
	for _, raw := range list {
		item, _ := raw.(map[string]any)
		if item["path"] == "财务/新分类/子分类" {
			foundNested = true
		}
	}
	if !foundNested {
		t.Fatalf("nested category path was not renamed: %v", list)
	}

	moved := requestJSON[requirementDoc](t, h, http.MethodPut, "/api/requirement-docs/"+doc.ID+"/meta", map[string]any{
		"title": "财务十四期（已修订）", "categoryPath": "财务/新分类/子分类",
	}, http.StatusOK)
	if moved.Title != "财务十四期（已修订）" || moved.CategoryPath != "财务/新分类/子分类" || moved.Content != "# 需求\n\n正文" {
		t.Fatalf("doc meta update = %+v", moved)
	}
	requestJSON[map[string]any](t, h, http.MethodDelete, "/api/requirement-doc-categories?projectId=req-project&path="+strings.ReplaceAll("财务/新分类/子分类", "/", "%2F"), nil, http.StatusOK)
	detail = requestJSON[map[string]any](t, h, http.MethodGet, "/api/requirement-docs/"+doc.ID, nil, http.StatusOK)
	document, _ = detail["document"].(map[string]any)
	if document["categoryPath"] != "财务/新分类" {
		t.Fatalf("doc after category delete = %v", document)
	}

	// A tiny valid PNG header + payload is enough for upload and served bytes.
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52, 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89, 0, 0, 0, 0, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("projectId", "req-project")
	_ = writer.WriteField("docId", doc.ID)
	part, _ := writer.CreateFormFile("file", "shot.png")
	_, _ = part.Write(png)
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/requirement-doc-images", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload image status=%d body=%s", rec.Code, rec.Body.String())
	}
	var image requirementDocImage
	if err := json.Unmarshal(rec.Body.Bytes(), &image); err != nil {
		t.Fatal(err)
	}
	if image.URL == "" || image.Markdown == "" || image.MediaType != "image/png" {
		t.Fatalf("uploaded image = %+v", image)
	}
	get := httptest.NewRecorder()
	h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, image.URL, nil))
	if get.Code != http.StatusOK || get.Body.Len() != len(png) || get.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("get image status=%d type=%q len=%d", get.Code, get.Header().Get("Content-Type"), get.Body.Len())
	}
}
