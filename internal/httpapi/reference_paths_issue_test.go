package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
	"agentflow/internal/tracker"
)

func TestIssueReferencePathsValidationAndPersistence(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	h := New(st, engine.New(st, runtime.NewManager(filepath.Join(t.TempDir(), "workspaces"))), tracker.NewService(), "", "")
	if err := st.PutProject(domain.Project{ID: "ref-project", Name: "Reference"}); err != nil {
		t.Fatal(err)
	}
	backend, err := os.MkdirTemp("/tmp", "loopforge-ref-backend-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(backend) })
	bad := requestJSON[map[string]string](t, h, http.MethodPost, "/api/issues", map[string]any{
		"projectId": "ref-project", "title": "Relative ref", "referencePaths": []string{"relative/backend"},
	}, http.StatusBadRequest)
	if !strings.Contains(bad["error"], "绝对路径") {
		t.Fatalf("relative reference error = %v", bad)
	}
	created := requestJSON[domain.Issue](t, h, http.MethodPost, "/api/issues", map[string]any{
		"projectId": "ref-project", "title": "Readonly ref", "referencePaths": []string{backend},
	}, http.StatusOK)
	if len(created.ReferencePaths) != 1 || created.ReferencePaths[0] != backend {
		t.Fatalf("stored reference paths = %v", created.ReferencePaths)
	}
	detail := requestJSON[map[string]any](t, h, http.MethodGet, "/api/issues/"+created.ID, nil, http.StatusOK)
	issue, _ := detail["issue"].(map[string]any)
	paths, _ := issue["referencePaths"].([]any)
	if len(paths) != 1 || paths[0] != backend {
		t.Fatalf("issue detail reference paths = %v", issue["referencePaths"])
	}
}
