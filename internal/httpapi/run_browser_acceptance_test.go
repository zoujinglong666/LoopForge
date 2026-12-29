package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func TestBrowserAcceptanceEndpointsEnforceApproverAndGate(t *testing.T) {
	f := newApproverFixture(t)
	run := f.waitingRun(t, "browser-acceptance-run")
	path := "/api/runs/browser-acceptance-run"

	// Only a designated approver may open or confirm the browser acceptance.
	for _, endpoint := range []string{path + "/browser-acceptance/open", path + "/browser-acceptance/confirm"} {
		requestJSONAuthed[map[string]any](t, f.api, f.bystander, http.MethodPost, endpoint, map[string]any{"nodeId": "gate"}, http.StatusForbidden)
		requestJSONAuthed[map[string]any](t, f.api, f.owner, http.MethodPost, endpoint, map[string]any{"nodeId": "gate"}, http.StatusForbidden)
	}

	stored, err := f.store.RunWithNodes(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	stored.Nodes["gate"].BrowserVerification = &domain.BrowserVerification{
		Frontend: true, Evidence: "src/index.html", Required: true, Attempt: 1, ReworkCount: 0,
	}
	if err := f.store.PutRun(stored); err != nil {
		t.Fatal(err)
	}

	// Confirm before opening, and approve before confirming, are both refused.
	resp := requestJSONAuthed[map[string]any](t, f.api, f.designated, http.MethodPost, path+"/browser-acceptance/confirm", map[string]any{"nodeId": "gate"}, http.StatusConflict)
	if msg, _ := resp["error"].(string); !strings.Contains(msg, "先打开") {
		t.Fatalf("confirm before open = %v", resp)
	}
	resp = requestJSONAuthed[map[string]any](t, f.api, f.designated, http.MethodPost, path+"/approve", map[string]any{"nodeId": "gate"}, http.StatusConflict)
	if msg, _ := resp["error"].(string); !strings.Contains(msg, "浏览器") {
		t.Fatalf("approve before browser acceptance = %v", resp)
	}

	// The open endpoint reports a missing preview instead of silently allowing approval.
	resp = requestJSONAuthed[map[string]any](t, f.api, f.designated, http.MethodPost, path+"/browser-acceptance/open", map[string]any{"nodeId": "gate"}, http.StatusConflict)
	if msg, _ := resp["error"].(string); !strings.Contains(msg, "前端预览") {
		t.Fatalf("open without preview = %v", resp)
	}

	stored, _ = f.store.RunWithNodes(run.ID)
	stored.Nodes["gate"].BrowserVerification.OpenedAt = now
	stored.Nodes["gate"].BrowserVerification.OpenedBy = f.designated.ID
	stored.Nodes["gate"].BrowserVerification.OpenedByName = f.designated.LoginName
	if err := f.store.PutRun(stored); err != nil {
		t.Fatal(err)
	}
	requestJSONAuthed[map[string]any](t, f.api, f.designated, http.MethodPost, path+"/browser-acceptance/confirm", map[string]any{"nodeId": "gate"}, http.StatusOK)
	requestJSONAuthed[map[string]any](t, f.api, f.designated, http.MethodPost, path+"/approve", map[string]any{"nodeId": "gate"}, http.StatusOK)
	done, _ := f.store.RunWithNodes(run.ID)
	if done.Nodes["gate"].Status != "succeeded" || done.Nodes["gate"].BrowserVerification == nil || done.Nodes["gate"].BrowserVerification.ConfirmedBy != f.designated.ID {
		t.Fatalf("approved browser gate = %+v", done.Nodes["gate"])
	}

	// Run summary projection must carry browser verification to approval lists.
	var listed bool
	for _, item := range requestJSONAuthed[[]domain.Run](t, f.api, f.bystander, http.MethodGet, "/api/runs", nil, http.StatusOK) {
		if item.ID != run.ID {
			continue
		}
		listed = true
		if item.Nodes["gate"] == nil || item.Nodes["gate"].BrowserVerification == nil || !item.Nodes["gate"].BrowserVerification.Required {
			t.Fatalf("summary browser verification = %+v", item.Nodes["gate"])
		}
	}
	if !listed {
		t.Fatal("run missing from summaries")
	}
}
