package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"agentflow/internal/auth"
	"agentflow/internal/domain"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

func isolationUserRequest(t *testing.T, method, path, body string, user domain.User) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), requestUserContextKey{}, &auth.User{ID: user.ID, LoginName: user.LoginName}))
	return req
}

func TestZentaoConfigurationAndAutomationAreIsolatedPerUser(t *testing.T) {
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "true")
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	owner, err := s.CreateLocalAccount("owner-z", "password1", false)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateLocalAccount("other-z", "password1", false)
	if err != nil {
		t.Fatal(err)
	}
	h := &zentaoHandlers{deps: &deps{repo: s}}
	if err := h.table(); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Exec(`INSERT INTO zentao_settings (id, base_url, account, password, product_id, updated_at)
		VALUES (1, 'http://owner-zentao.local', 'owner-account', 'owner-secret', '7', CURRENT_TIMESTAMP)`).Error; err != nil {
		t.Fatal(err)
	}
	rawCfg, _ := json.Marshal(zentaoAutomationConfig{OwnerUserID: owner.ID, ProductID: "7", ProjectID: "proj"})
	if err := s.DB.Exec(`INSERT INTO zentao_automation (id, payload, updated_at) VALUES (1, ?, CURRENT_TIMESTAMP)`, string(rawCfg)).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.table(); err != nil {
		t.Fatal(err)
	}

	// The legacy connection migrates only to its owner; another account gets
	// an unconfigured personal connection and a default personal automation.
	ownerSettings := h.loadSettingsForUser(owner.ID)
	if ownerSettings.BaseURL != "http://owner-zentao.local" || ownerSettings.Account != "owner-account" || ownerSettings.OwnerUserID != owner.ID {
		t.Fatalf("owner settings = %+v", ownerSettings)
	}
	otherSettings := h.loadSettingsForUser(other.ID)
	if otherSettings.BaseURL != "" || otherSettings.Account != "" || otherSettings.ProductID != "" || otherSettings.OwnerUserID != other.ID {
		t.Fatalf("other user must not see owner ZenTao settings: %+v", otherSettings)
	}
	ownerAutomation := h.loadAutomationForUser(owner.ID)
	if ownerAutomation.ProductID != "7" || ownerAutomation.ProjectID != "proj" || ownerAutomation.OwnerUserID != owner.ID {
		t.Fatalf("owner automation = %+v", ownerAutomation)
	}
	otherAutomation := h.loadAutomationForUser(other.ID)
	if otherAutomation.ProductID != "" || otherAutomation.ProjectID != "" || otherAutomation.OwnerUserID != other.ID {
		t.Fatalf("other user must not see owner automation: %+v", otherAutomation)
	}

	// HTTP settings view must not leak base URL/account to the other user.
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/settings", func(c *gin.Context) {
		c.Request = isolationUserRequest(t, http.MethodGet, "/settings", "", other)
		h.settings(c)
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("other settings view status = %d body=%s", rec.Code, rec.Body.String())
	}
	var view zentaoSettingsView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Configured || view.BaseURL != "" || view.Account != "" || view.ProductID != "" {
		t.Fatalf("other user settings view leaked owner data: %+v", view)
	}

	// AI notes are separated per owner even for the same ZenTao base URL and bug.
	otherSettings.BaseURL = ownerSettings.BaseURL
	otherSettings.OwnerUserID = other.ID
	if err := h.saveBugAIDescription(ownerSettings, "8011", "owner note", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := h.saveBugAIDescription(otherSettings, "8011", "other note", "other"); err != nil {
		t.Fatal(err)
	}
	if got := h.loadBugAIDescription(ownerSettings, "8011"); got != "owner note" {
		t.Fatalf("owner note = %q", got)
	}
	if got := h.loadBugAIDescription(otherSettings, "8011"); got != "other note" {
		t.Fatalf("other note = %q", got)
	}
}

func TestRequirementDocsAndProjectsAreIsolatedFromNonMembers(t *testing.T) {
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "true")
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	owner, err := s.CreateLocalAccount("owner-doc", "password1", false)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateLocalAccount("other-doc", "password1", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutProject(domain.Project{ID: "private-proj", Name: "Private", OwnerID: owner.ID}); err != nil {
		t.Fatal(err)
	}
	projectDoc := requirementDoc{ID: "doc-project", ProjectID: "private-proj", Title: "Owner project doc", Content: "# secret", CreatedBy: owner.ID}
	personalDoc := requirementDoc{ID: "doc-personal", ProjectID: "", Title: "Owner personal doc", Content: "# private", CreatedBy: owner.ID}
	if err := saveRequirementDoc(s, projectDoc); err != nil {
		t.Fatal(err)
	}
	if err := saveRequirementDoc(s, personalDoc); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	rh := &requirementHandlers{deps: &deps{repo: s}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		user := other
		if c.GetHeader("X-Test-Owner") == "1" {
			user = owner
		}
		c.Request = isolationUserRequest(t, c.Request.Method, c.Request.URL.Path, "", user)
		c.Next()
	})
	router.GET("/api/requirement-docs", rh.docs)
	router.GET("/api/requirement-docs/:id", rh.doc)

	for _, id := range []string{"doc-project", "doc-personal"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/requirement-docs/"+id, nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("other user reading %s status = %d body=%s", id, rec.Code, rec.Body.String())
		}
		req := httptest.NewRequest(http.MethodGet, "/api/requirement-docs/"+id, nil)
		req.Header.Set("X-Test-Owner", "1")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("owner reading %s status = %d body=%s", id, rec.Code, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/requirement-docs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("other docs list status = %d body=%s", rec.Code, rec.Body.String())
	}
	var list struct{ Documents []requirementDoc }
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Documents) != 0 {
		t.Fatalf("other user received owner documents: %+v", list.Documents)
	}

	// Ownerless projects are no longer shared with every signed-in account.
	d := deps{repo: s}
	req := isolationUserRequest(t, http.MethodGet, "/", "", other)
	privateProject, _ := s.Project("private-proj")
	if d.projectReadAllowed(req, privateProject) {
		t.Fatal("non-member must not read owner project")
	}
	if err := s.PutProject(domain.Project{ID: "unowned-proj", Name: "Unowned"}); err != nil {
		t.Fatal(err)
	}
	unownedProject, _ := s.Project("unowned-proj")
	if d.projectReadAllowed(req, unownedProject) {
		t.Fatal("unowned project must not be shared with every account")
	}
	if ownerReq := isolationUserRequest(t, http.MethodGet, "/", "", owner); !d.projectReadAllowed(ownerReq, privateProject) {
		t.Fatal("project owner must read their project")
	}
}
