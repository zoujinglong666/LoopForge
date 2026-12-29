package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

func TestDiscoverMagpieModelsReadsDisplayNameContextAndEfforts(t *testing.T) {
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Errorf("unexpected discovery request: %s", r.URL)
		}
		_, _ = io.WriteString(w, `{"data":[
			{"id":"group/cheap-first","display_name":"便宜优先","name":"便宜优先","context_window":1048576,"max_input_tokens":1048576,"context_length":1048576,
			 "reasoning_levels":["low","high","max"],"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},{"effort":"max"}]},
			{"id":"token-sensenova/sensenova-6.8-flash","display_name":"SenseNova","name":"SenseNova","max_input_tokens":262144,
			 "reasoning_levels":[],"supported_reasoning_levels":[]},
			{"id":"codearts/glm-5.3","name":"GLM-5.3","context_length":524288,
			 "supported_reasoning_efforts":[{"effort":"none"},{"effort":"high"}]},
			{"id":"supported-strings","display_name":"Strings","context_window":131072,
			 "supported_reasoning_efforts":["xhigh","low","xhigh"]}
		]}`)
	}))
	t.Cleanup(service.Close)

	models, err := discoverAssistantEngineModelsWithClient(context.Background(), service.Client(), false, "", "fixture-key", service.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 4 {
		t.Fatalf("models=%d: %+v", len(models), models)
	}
	if models[0].ID != "group/cheap-first" || models[0].Name != "便宜优先" || models[0].ContextWindow != 1048576 ||
		models[0].DiscoveredReasoningEfforts == nil || !slices.Equal(*models[0].DiscoveredReasoningEfforts, []string{"low", "high", "max"}) {
		t.Fatalf("magpie group model lost metadata: %+v", models[0])
	}
	if models[1].ContextWindow != 262144 || models[1].DiscoveredReasoningEfforts == nil || len(*models[1].DiscoveredReasoningEfforts) != 0 {
		t.Fatalf("empty reasoning list must stay explicit: %+v", models[1])
	}
	if models[2].ContextWindow != 524288 || models[2].DiscoveredReasoningEfforts == nil ||
		!slices.Equal(*models[2].DiscoveredReasoningEfforts, []string{"none", "high"}) {
		t.Fatalf("object effort list was not parsed: %+v", models[2])
	}
	if models[3].ContextWindow != 131072 || models[3].DiscoveredReasoningEfforts == nil ||
		!slices.Equal(*models[3].DiscoveredReasoningEfforts, []string{"xhigh", "low"}) {
		t.Fatalf("string effort list was not parsed: %+v", models[3])
	}
}

func TestProbeAndCatalogKeepMagpieContextWindowAndEfforts(t *testing.T) {
	h, owner := workbenchFixture(t)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Errorf("unexpected discovery request: %s", r.URL)
		}
		_, _ = io.WriteString(w, `{"data":[
			{"id":"group/cheap-first","display_name":"便宜优先","name":"便宜优先","context_window":1048576,
			 "reasoning_levels":["low","high","max"],"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},{"effort":"max"}]},
			{"id":"deveco/DeepSeek-V4.1-Flash-1214","display_name":"DeepSeek V4.1 Flash 1214","context_window":1000000,
			 "reasoning_levels":["low","high","max"],"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},{"effort":"max"}]}
		]}`)
	}))
	t.Cleanup(service.Close)

	body, _ := json.Marshal(map[string]string{"engine": "codex", "apiKey": "fixture-key", "baseUrl": service.URL})
	c, response := workbenchContext(owner, http.MethodPost, "/", bytes.NewBuffer(body))
	c.Params = gin.Params{{Key: "id", Value: strconv.FormatInt(owner.ID, 10)}}
	(&usersHandlers{deps: h.deps}).probeCLIModels(c)
	var result cliModelProbeResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusOK || result.Error != "" || len(result.Models) != 2 {
		t.Fatalf("probe=%s err=%v", response.Body, err)
	}
	if result.Models[0].ContextWindow != 1048576 || result.Models[0].DiscoveredReasoningEfforts == nil ||
		!slices.Equal(*result.Models[0].DiscoveredReasoningEfforts, []string{"low", "high", "max"}) {
		t.Fatalf("probe lost Magpie metadata: %+v", result.Models[0])
	}
	if _, err := h.repo.UpdateUserCredentials(owner.ID, repo.UserCredentialUpdate{
		CodexAPIKey: "fixture-key", CodexBaseURL: &service.URL, CodexModels: &result.Models,
	}); err != nil {
		t.Fatal(err)
	}
	owner, _ = h.repo.User(owner.ID)
	models, _ := assistantEngineModels(context.Background(), owner, nil)
	for _, want := range []struct {
		id     string
		window int64
	}{
		{"codex:group/cheap-first", 1048576},
		{"codex:deveco/DeepSeek-V4.1-Flash-1214", 1000000},
	} {
		item := models[slices.IndexFunc(models, func(model assistantModel) bool { return model.ID == want.id })]
		if item.ContextWindow != want.window || !slices.Equal(item.Efforts, []string{"low", "high", "max"}) {
			t.Fatalf("catalog lost metadata for %s: %+v", want.id, item)
		}
	}
	c, response = workbenchContext(owner, http.MethodGet, "/api/executor-models", bytes.NewBuffer(nil))
	(&catalogHandlers{deps: h.deps}).executorModels(c)
	var catalogs map[string]executorModelCatalog
	if err := json.Unmarshal(response.Body.Bytes(), &catalogs); err != nil {
		t.Fatal(err)
	}
	if got := catalogs["codex"].Models; len(got) != 2 || got[0].ContextWindow != 1048576 || got[1].ContextWindow != 1000000 {
		t.Fatalf("role catalog lost context windows: %+v", got)
	}
}

func TestMagpieReasoningLevelsIntersectWithEachCLI(t *testing.T) {
	levels := []string{"none", "low", "medium", "high", "xhigh", "max"}
	catalog := []domain.CLIModel{{ID: "group/cheap-first", DiscoveredReasoningEfforts: &levels}}
	for model, want := range map[string][]string{
		"codex:group/cheap-first":       {"low", "medium", "high", "xhigh", "max"},
		"claude-code:group/cheap-first": {"low", "medium", "high", "xhigh", "max"},
		"opencode:group/cheap-first":    {"low", "medium", "high"},
	} {
		if got := assistantModelEffortsIn(model, catalog); !slices.Equal(got, want) {
			t.Errorf("%s efforts=%v want=%v", model, got, want)
		}
	}
}
