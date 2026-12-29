package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentflow/internal/auth"

	"github.com/gin-gonic/gin"
)

func seedZentaoSettingsForTest(t *testing.T, h *zentaoHandlers, baseURL string) {
	t.Helper()
	if err := h.table(); err != nil {
		t.Fatal(err)
	}
	if err := h.repo.DB.Exec(`DELETE FROM zentao_settings WHERE id = 1`).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.repo.DB.Exec(`INSERT INTO zentao_settings (id, base_url, account, password, product_id, updated_at)
		VALUES (1, ?, 'tester', 'secret', '7', CURRENT_TIMESTAMP)`, baseURL).Error; err != nil {
		t.Fatal(err)
	}
}

func TestZentaoBugAIDescriptionStoredAndIncludedInPrompt(t *testing.T) {
	h, _ := newAutomationTestHandlers(t)
	seedZentaoSettingsForTest(t, h, "http://zentao.local/")
	settings := h.loadSettings()

	note := "只改 src/views/order/list.vue 和 src/api/order.js；不要改打印相关页面。"
	if err := h.saveBugAIDescription(settings, "8011", note, "tester"); err != nil {
		t.Fatalf("save AI description: %v", err)
	}
	if got := h.loadBugAIDescription(settings, "8011"); got != note {
		t.Fatalf("loaded AI description = %q, want %q", got, note)
	}

	bugs := h.loadBugAIDescriptions(settings, []zentaoBug{{ID: "8011", Title: "列表筛选"}, {ID: "8012", Title: "其他"}})
	if len(bugs) != 2 || bugs[0].AIDescription != note || bugs[1].AIDescription != "" {
		t.Fatalf("attached bug AI descriptions = %+v", bugs)
	}

	bug := bugs[0]
	bug.Description = "禅道原始描述：很长的复现步骤"
	cfg := zentaoAutomationConfig{RepositoryID: "repo", TargetBranch: "feature/fix", Strategy: "shared_branch", MergePolicy: "mr_only"}
	text := zentaoAutomationDescription(bug, cfg)
	if !strings.Contains(text, "AI 修复描述（给 AI 改代码用，优先级最高") || !strings.Contains(text, note) {
		t.Fatalf("description is missing AI instructions:\n%s", text)
	}
	if !strings.Contains(text, "Bug 原始描述 / 重现步骤（仅作背景参考") {
		t.Fatalf("description does not mark the original ZenTao text as background:\n%s", text)
	}
	if strings.Index(text, note) > strings.Index(text, "禅道原始描述：") {
		t.Fatalf("AI description must come before the verbose ZenTao description:\n%s", text)
	}

	// Clearing the note removes it and restores the original-description prompt.
	if err := h.saveBugAIDescription(settings, "8011", "   ", "tester"); err != nil {
		t.Fatalf("clear AI description: %v", err)
	}
	if got := h.loadBugAIDescription(settings, "8011"); got != "" {
		t.Fatalf("cleared AI description still loaded: %q", got)
	}
}

func TestZentaoBugAIDescriptionHTTPHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, _ := newAutomationTestHandlers(t)
	seedZentaoSettingsForTest(t, h, "http://zentao.local")
	router := gin.New()
	router.PUT("/api/zentao/bugs/:id/ai-description", h.saveBugAIDescriptionHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/zentao/bugs/8011/ai-description",
		strings.NewReader(`{"aiDescription":"只改 src/app.js，修复筛选按钮点击无响应"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), requestUserContextKey{}, &auth.User{ID: 1, LoginName: "tester"}))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save AI description status = %d body=%s", rec.Code, rec.Body.String())
	}
	settings := h.loadSettings()
	if got := h.loadBugAIDescription(settings, "8011"); got != "只改 src/app.js，修复筛选按钮点击无响应" {
		t.Fatalf("stored AI description = %q", got)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/zentao/bugs/8011/ai-description",
		strings.NewReader(`{"aiDescription":""}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), requestUserContextKey{}, &auth.User{ID: 1, LoginName: "tester"}))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear AI description status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := h.loadBugAIDescription(settings, "8011"); got != "" {
		t.Fatalf("AI description was not cleared: %q", got)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/zentao/bugs/8011/ai-description",
		strings.NewReader(`{"aiDescription":"`+strings.Repeat("长", 20001)+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), requestUserContextKey{}, &auth.User{ID: 1, LoginName: "tester"}))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized AI description status = %d, want 400", rec.Code)
	}
}
