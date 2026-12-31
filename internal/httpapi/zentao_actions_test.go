package httpapi

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"agentflow/internal/auth"
	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

type zentaoMockCall struct {
	Method string
	Path   string
	Header http.Header
	Form   url.Values
	Body   map[string]any
}

type zentaoMockServer struct {
	mu       sync.Mutex
	server   *httptest.Server
	calls    []zentaoMockCall
	tokenSeq int
	handlers map[string]func(w http.ResponseWriter, r *http.Request, body []byte)
}

func newZentaoMockServer(t *testing.T) *zentaoMockServer {
	t.Helper()
	m := &zentaoMockServer{handlers: map[string]func(http.ResponseWriter, *http.Request, []byte){}}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		call := zentaoMockCall{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone()}
		contentType := r.Header.Get("Content-Type")
		if strings.HasPrefix(contentType, "application/json") && len(body) > 0 {
			_ = json.Unmarshal(body, &call.Body)
		}
		if strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
			call.Form, _ = url.ParseQuery(string(body))
		}
		m.mu.Lock()
		m.calls = append(m.calls, call)
		m.mu.Unlock()
		key := r.Method + " " + r.URL.Path
		if handler, ok := m.handlers[key]; ok {
			handler(w, r, body)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(m.server.Close)
	return m
}

func (m *zentaoMockServer) set(method, path string, handler func(http.ResponseWriter, *http.Request, []byte)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers[method+" "+path] = handler
}

func (m *zentaoMockServer) callsFor(method, path string) []zentaoMockCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []zentaoMockCall
	for _, call := range m.calls {
		if call.Method == method && call.Path == path {
			out = append(out, call)
		}
	}
	return out
}

func zentaoTestJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func zentaoTestBugDetail() map[string]any {
	return map[string]any{
		"id": 8011, "title": "导出单位显示为编号", "severity": 3, "pri": 2, "status": "active",
		"steps": "<div>第一行<br/>第二行</div>", "product": 7, "productName": "创通ERP",
		"module": 241, "moduleTitle": "财务管理系统/关联交易",
		"assignedTo": map[string]any{"account": "alex", "realname": "林厚镇"},
		"openedBy":   map[string]any{"account": "Siwei", "realname": "李仕维"},
		"openedDate": "2026-12-29T02:30:28Z", "confirmed": 0,
		"openedBuild": []any{map[string]any{"id": "trunk", "title": "主干"}},
		"files": map[string]any{
			"17642": map[string]any{"id": 17642, "title": "附件B.xlsx", "extension": "xlsx", "size": 7301, "addedBy": "Siwei", "addedDate": "2026-12-29 00:00:00"},
			"17640": map[string]any{"id": 17640, "title": "附件A.png", "extension": "png", "size": 1200, "addedBy": "Siwei", "addedDate": "2026-12-29 00:00:00"},
		},
		"actions": []any{
			map[string]any{"id": 58842, "actor": "李仕维", "action": "opened", "date": "2026-12-29 10:30:28", "comment": ""},
			map[string]any{"id": 58849, "actor": "林厚镇", "action": "commented", "date": "2026-12-29 10:40:00", "comment": "<p>已定位<br/>准备修复</p>"},
		},
	}
}

func TestZentaoClientPostJSONRetriesUnauthorizedAndSurfacesErrors(t *testing.T) {
	mock := newZentaoMockServer(t)
	var tokenCalls, assignCalls int
	mock.set(http.MethodPost, "/api.php/v1/tokens", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		tokenCalls++
		zentaoTestJSON(w, http.StatusCreated, map[string]string{"token": "t" + string(rune('0'+tokenCalls))})
	})
	mock.set(http.MethodPost, "/api.php/v1/bugs/8011/assign", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		assignCalls++
		if r.Header.Get("Token") == "t1" {
			zentaoTestJSON(w, http.StatusUnauthorized, map[string]string{"error": "token expired"})
			return
		}
		if r.Header.Get("Token") != "t2" {
			t.Fatalf("retry token = %q, want t2", r.Header.Get("Token"))
		}
		zentaoTestJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mock.set(http.MethodPost, "/api.php/v1/bugs/8011/resolve", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusBadRequest, map[string]string{"error": "resolution is required"})
	})

	client := newZentaoClient(zentaoSettings{BaseURL: mock.server.URL, Account: "Carter", Password: "secret"}, mock.server.Client())
	if _, err := client.postJSON("/api.php/v1/bugs/8011/assign", map[string]any{"assignedTo": "alex"}); err != nil {
		t.Fatalf("postJSON retry failed: %v", err)
	}
	if tokenCalls != 2 || assignCalls != 2 {
		t.Fatalf("calls token=%d assign=%d, want 2 and 2", tokenCalls, assignCalls)
	}
	if _, err := client.postJSON("/api.php/v1/bugs/8011/resolve", map[string]any{"resolution": "fixed"}); err == nil || !strings.Contains(err.Error(), "resolution is required") {
		t.Fatalf("error not surfaced: %v", err)
	}
}

func TestZentaoLegacyCommentLoginAndEscaping(t *testing.T) {
	mock := newZentaoMockServer(t)
	const password = "secret"
	mock.set(http.MethodGet, "/user-login.html", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		http.SetCookie(w, &http.Cookie{Name: "zentaosid", Value: "wisdom", Path: "/"})
		w.WriteHeader(http.StatusOK)
	})
	mock.set(http.MethodGet, "/user-refreshRandom.html", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
			t.Fatalf("refreshRandom missing X-Requested-With")
		}
		if !strings.HasSuffix(r.Header.Get("Referer"), "/user-login.html") {
			t.Fatalf("refreshRandom referer = %q", r.Header.Get("Referer"))
		}
		_, _ = io.WriteString(w, "987654")
	})
	mock.set(http.MethodPost, "/user-login.html", func(w http.ResponseWriter, r *http.Request, body []byte) {
		form, _ := url.ParseQuery(string(body))
		first := md5.Sum([]byte(password))
		second := md5.Sum([]byte(hex.EncodeToString(first[:]) + "987654"))
		if got := form.Get("account"); got != "Carter" {
			t.Fatalf("login account = %q", got)
		}
		if got := form.Get("verifyRand"); got != "987654" {
			t.Fatalf("verifyRand = %q", got)
		}
		if got := form.Get("password"); got != hex.EncodeToString(second[:]) {
			t.Fatalf("login password hash mismatch: %q", got)
		}
		zentaoTestJSON(w, http.StatusOK, map[string]string{"result": "success", "locate": "/"})
	})
	mock.set(http.MethodPost, "/action-comment-bug-8011.html", func(w http.ResponseWriter, r *http.Request, body []byte) {
		if cookie, err := r.Cookie("zentaosid"); err != nil || cookie.Value != "wisdom" {
			t.Fatalf("comment request missing session cookie: %v %v", cookie, err)
		}
		if got := r.Header.Get("Referer"); got != mock.server.URL+"/bug-view-8011.html" {
			t.Fatalf("comment referer = %q", got)
		}
		form, _ := url.ParseQuery(string(body))
		if got := form.Get("comment"); got != "第一行<br/>第二行 &lt;b&gt;" {
			t.Fatalf("escaped comment = %q", got)
		}
		_, _ = io.WriteString(w, "<script>parent.location.reload();</script>")
	})
	mock.set(http.MethodPost, "/action-comment-bug-8012.html", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, "<script>alert('评论内容不能为空');</script>")
	})

	client := newZentaoClient(zentaoSettings{BaseURL: mock.server.URL, Account: "Carter", Password: password}, mock.server.Client())
	if err := client.legacyComment("8011", "第一行\n第二行 <b>"); err != nil {
		t.Fatalf("legacyComment failed: %v", err)
	}
	if err := client.legacyComment("8012", "x"); err == nil {
		t.Fatal("legacyComment should surface failed script response")
	}
	commentCalls := mock.callsFor(http.MethodPost, "/action-comment-bug-8011.html")
	if len(commentCalls) != 1 {
		t.Fatalf("comment calls = %d, want 1", len(commentCalls))
	}
}

func zentaoTestRouter(h *zentaoHandlers) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/zentao/users", h.users)
	r.GET("/api/zentao/bugs/:id", h.bug)
	r.POST("/api/zentao/bugs/:id/close", h.closeBug)
	r.POST("/api/zentao/bugs/:id/resolve", h.resolveBug)
	r.POST("/api/zentao/bugs/:id/assign", h.assignBug)
	r.POST("/api/zentao/bugs/:id/confirm", h.confirmBug)
	r.POST("/api/zentao/bugs/:id/active", h.activateBug)
	r.POST("/api/zentao/bugs/:id/comment", h.commentBug)
	return r
}

func performZentaoRequest(t *testing.T, r http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), requestUserContextKey{}, &auth.User{ID: 1, LoginName: "tester"}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestZentaoBugWriteHandlers(t *testing.T) {
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "false")
	t.Setenv("ZENTAO_BASE_URL", "http://placeholder")
	t.Setenv("ZENTAO_ACCOUNT", "Carter")
	t.Setenv("ZENTAO_PASSWORD", "secret")

	mock := newZentaoMockServer(t)
	t.Setenv("ZENTAO_BASE_URL", mock.server.URL)
	mock.set(http.MethodPost, "/api.php/v1/tokens", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusCreated, map[string]string{"token": "tok"})
	})
	mock.set(http.MethodGet, "/api.php/v1/bugs/8011", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.Header.Get("Token") != "tok" {
			t.Fatalf("bug detail token = %q", r.Header.Get("Token"))
		}
		zentaoTestJSON(w, http.StatusOK, zentaoTestBugDetail())
	})
	for _, path := range []string{"/api.php/v1/bugs/8011/close", "/api.php/v1/bugs/8011/resolve", "/api.php/v1/bugs/8011/assign", "/api.php/v1/bugs/8011/confirm", "/api.php/v1/bugs/8011/active"} {
		path := path
		mock.set(http.MethodPost, path, func(w http.ResponseWriter, r *http.Request, _ []byte) {
			zentaoTestJSON(w, http.StatusOK, zentaoTestBugDetail())
		})
	}
	mock.set(http.MethodGet, "/user-login.html", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		http.SetCookie(w, &http.Cookie{Name: "zentaosid", Value: "sid", Path: "/"})
	})
	mock.set(http.MethodGet, "/user-refreshRandom.html", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, "123456")
	})
	mock.set(http.MethodPost, "/user-login.html", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusOK, map[string]string{"result": "success"})
	})
	mock.set(http.MethodPost, "/action-comment-bug-8011.html", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		_, _ = io.WriteString(w, "<script>parent.location.reload();</script>")
	})

	h, _ := newAutomationTestHandlers(t)
	router := zentaoTestRouter(h)

	assertWrite := func(path, body, wantMessage string, check func(t *testing.T, payload map[string]any)) {
		t.Helper()
		rec := performZentaoRequest(t, router, http.MethodPost, path, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d body=%s", path, rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp["ok"] != true || resp["message"] != wantMessage {
			t.Fatalf("%s response = %v", path, resp)
		}
		if bug, _ := resp["bug"].(map[string]any); bug == nil || bug["id"] != "8011" {
			t.Fatalf("%s refreshed bug missing: %v", path, resp)
		}
		if check != nil {
			upstream := strings.Replace(path, "/api/zentao/bugs/", "/api.php/v1/bugs/", 1)
			calls := mock.callsFor(http.MethodPost, upstream)
			if len(calls) == 0 {
				t.Fatalf("%s was not forwarded to ZenTao (%s)", path, upstream)
			}
			check(t, calls[len(calls)-1].Body)
		}
	}

	assertWrite("/api/zentao/bugs/8011/close", `{"comment":"重复问题，已合并"}`, "Bug 已关闭", func(t *testing.T, p map[string]any) {
		if p["comment"] != "重复问题，已合并" {
			t.Fatalf("close payload = %v", p)
		}
	})
	assertWrite("/api/zentao/bugs/8011/resolve", `{"resolution":"fixed","resolvedBuild":"trunk","assignedTo":"alex","comment":"已修复"}`, "Bug 已解决", func(t *testing.T, p map[string]any) {
		if p["resolution"] != "fixed" || p["resolvedBuild"] != "trunk" || p["assignedTo"] != "alex" || p["comment"] != "已修复" {
			t.Fatalf("resolve payload = %v", p)
		}
		if _, exists := p["duplicateBug"]; exists {
			t.Fatalf("non-duplicate resolve should not send duplicateBug: %v", p)
		}
	})
	assertWrite("/api/zentao/bugs/8011/assign", `{"assignedTo":"alex","mailto":["Carter"],"comment":"请处理"}`, "Bug 已指派", func(t *testing.T, p map[string]any) {
		if p["assignedTo"] != "alex" || p["comment"] != "请处理" {
			t.Fatalf("assign payload = %v", p)
		}
		mailto, _ := p["mailto"].([]any)
		if len(mailto) != 1 || mailto[0] != "Carter" {
			t.Fatalf("assign mailto = %v", p["mailto"])
		}
	})
	assertWrite("/api/zentao/bugs/8011/confirm", `{"assignedTo":"alex","pri":"1","type":"codeerror","mailto":["Carter"],"comment":"确认"}`, "Bug 已确认", func(t *testing.T, p map[string]any) {
		if p["assignedTo"] != "alex" || p["pri"] != "1" || p["type"] != "codeerror" || p["comment"] != "确认" {
			t.Fatalf("confirm payload = %v", p)
		}
	})
	assertWrite("/api/zentao/bugs/8011/active", `{"assignedTo":"alex","openedBuild":["trunk","v2"],"comment":"再次出现"}`, "Bug 已激活", func(t *testing.T, p map[string]any) {
		if p["assignedTo"] != "alex" || p["comment"] != "再次出现" {
			t.Fatalf("active payload = %v", p)
		}
		builds, _ := p["openedBuild"].([]any)
		if len(builds) != 2 || builds[0] != "trunk" || builds[1] != "v2" {
			t.Fatalf("active openedBuild = %v", p["openedBuild"])
		}
	})
	assertWrite("/api/zentao/bugs/8011/comment", `{"comment":"平台测试评论"}`, "评论已添加", nil)
	commentCalls := mock.callsFor(http.MethodPost, "/action-comment-bug-8011.html")
	if len(commentCalls) != 1 || commentCalls[0].Form.Get("comment") != "平台测试评论" {
		t.Fatalf("comment forwarded form = %+v", commentCalls)
	}

	// Validation failures must not hit the upstream API.
	before := len(mock.callsFor(http.MethodPost, "/api.php/v1/bugs/8011/resolve"))
	for _, tc := range []struct {
		path string
		body string
		want string
	}{
		{"/api/zentao/bugs/8011/resolve", `{"resolution":"unknown"}`, "请选择有效的解决方案"},
		{"/api/zentao/bugs/8011/resolve", `{"resolution":"duplicate"}`, "必须填写重复的 Bug 编号"},
		{"/api/zentao/bugs/8011/resolve", `{"resolution":"duplicate","duplicateBug":"8011"}`, "不能把 Bug 关联为重复自身"},
		{"/api/zentao/bugs/8011/assign", `{"assignedTo":""}`, "请选择指派给谁"},
		{"/api/zentao/bugs/8011/assign", `{"assignedTo":"bad account"}`, "禅道账号格式不正确"},
		{"/api/zentao/bugs/8011/confirm", `{"assignedTo":"alex","pri":"9"}`, "请选择有效的优先级"},
		{"/api/zentao/bugs/8011/confirm", `{"assignedTo":"alex","type":"bad"}`, "请选择有效的 Bug 类型"},
		{"/api/zentao/bugs/8011/comment", `{"comment":"   "}`, "评论内容不能为空"},
		{"/api/zentao/bugs/abc/close", `{}`, "Bug 编号格式不正确"},
	} {
		rec := performZentaoRequest(t, router, http.MethodPost, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("%s %s => %d %s, want %q", tc.path, tc.body, rec.Code, rec.Body.String(), tc.want)
		}
	}
	if after := len(mock.callsFor(http.MethodPost, "/api.php/v1/bugs/8011/resolve")); after != before {
		t.Fatalf("invalid resolve requests reached ZenTao: before=%d after=%d", before, after)
	}
}

func TestZentaoBugDetailNormalizationAndUsers(t *testing.T) {
	mock := newZentaoMockServer(t)
	mock.set(http.MethodPost, "/api.php/v1/tokens", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusCreated, map[string]string{"token": "tok"})
	})
	mock.set(http.MethodGet, "/api.php/v1/bugs/8011", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusOK, zentaoTestBugDetail())
	})
	mock.set(http.MethodGet, "/api.php/v1/users", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusOK, map[string]any{
			"page": 1, "total": 2, "limit": 200,
			"users": []any{
				map[string]any{"id": 27, "account": "alex", "realname": "林厚镇", "role": "dev"},
				map[string]any{"id": 32, "account": "Carter", "realname": "邹京龙", "role": "dev"},
			},
		})
	})
	client := newZentaoClient(zentaoSettings{BaseURL: mock.server.URL, Account: "Carter", Password: "secret"}, mock.server.Client())
	bug, err := client.getBug("8011")
	if err != nil {
		t.Fatal(err)
	}
	if bug.ModuleTitle != "财务管理系统/关联交易" || bug.ProductName != "创通ERP" || bug.AssignedTo != "alex" || bug.AssignedToName != "林厚镇" {
		t.Fatalf("normalized bug = %+v", bug)
	}
	if bug.OpenedBuild != "主干" || bug.Description != "第一行\n第二行" {
		t.Fatalf("openedBuild=%q description=%q", bug.OpenedBuild, bug.Description)
	}
	if len(bug.Files) != 2 || bug.Files[0].ID != "17640" || bug.Files[1].ID != "17642" {
		t.Fatalf("files = %+v", bug.Files)
	}
	if len(bug.Actions) != 2 || bug.Actions[1].Comment != "已定位\n准备修复" {
		t.Fatalf("actions = %+v", bug.Actions)
	}
	users, err := client.listUsers()
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 || users[0].Account != "alex" || users[0].Realname != "林厚镇" || users[1].Role != "dev" {
		t.Fatalf("users = %+v", users)
	}
}

func TestZentaoDefaultProductSelectionAndPersistence(t *testing.T) {
	h, s := newAutomationTestHandlers(t)
	if err := h.table(); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Exec(`INSERT INTO zentao_settings (id, base_url, account, password, product_id, updated_at)
		VALUES (1, 'http://zentao.local', 'Carter', 'secret', '', CURRENT_TIMESTAMP)`).Error; err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(zentaoAutomationConfig{ProductID: "7", ProjectID: "proj"})
	if err := s.DB.Exec(`INSERT INTO zentao_automation (id, payload, updated_at) VALUES (1, ?, CURRENT_TIMESTAMP)`, string(cfg)).Error; err != nil {
		t.Fatal(err)
	}
	products := []zentaoProduct{{ID: "3", Name: "产品3"}, {ID: "7", Name: "创通ERP"}}
	settings := h.loadSettings()
	if settings.ProductID != "" {
		t.Fatalf("seed product_id = %q, want empty", settings.ProductID)
	}
	if chosen := h.chooseDefaultProduct(settings, products); chosen != "7" {
		t.Fatalf("chooseDefaultProduct preferred = %q, want 7", chosen)
	}
	h.saveDefaultProductID("7")
	if got := h.loadSettings().ProductID; got != "7" {
		t.Fatalf("persisted product_id = %q, want 7", got)
	}
	if chosen := h.chooseDefaultProduct(h.loadSettings(), products); chosen != "7" {
		t.Fatalf("chooseDefaultProduct persisted = %q, want 7", chosen)
	}
	if chosen := h.chooseDefaultProduct(zentaoSettings{}, []zentaoProduct{{ID: "3", Name: "产品3"}}); chosen != "3" {
		t.Fatalf("chooseDefaultProduct fallback = %q, want 3", chosen)
	}
}

func TestZentaoListBugsMapsStatusFiltersToBrowseTypes(t *testing.T) {
	mock := newZentaoMockServer(t)
	mock.set(http.MethodPost, "/api.php/v1/tokens", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusCreated, map[string]string{"token": "tok"})
	})
	var gotStatus []string
	mock.set(http.MethodGet, "/api.php/v1/products/7/bugs", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		status := r.URL.Query().Get("status")
		gotStatus = append(gotStatus, status)
		bugs := []any{
			map[string]any{"id": 1, "title": "active bug", "status": "active"},
			map[string]any{"id": 2, "title": "confirmed bug", "status": "confirmed"},
			map[string]any{"id": 3, "title": "resolved bug", "status": "resolved"},
			map[string]any{"id": 4, "title": "closed bug", "status": "closed"},
		}
		zentaoTestJSON(w, http.StatusOK, map[string]any{"total": len(bugs), "bugs": bugs})
	})
	client := newZentaoClient(zentaoSettings{BaseURL: mock.server.URL, Account: "Carter", Password: "secret"}, mock.server.Client())
	cases := []struct {
		filter     string
		wantUp     string
		wantStatus []string
	}{
		{"active", "unresolved", []string{"active", "confirmed"}},
		{"resolved", "unclosed", []string{"resolved"}},
		{"closed", "all", []string{"closed"}},
		{"", "all", []string{"active", "confirmed", "resolved", "closed"}},
	}
	for _, tc := range cases {
		got, err := client.listBugs("7", tc.filter, 1, 200)
		if err != nil {
			t.Fatalf("filter %q: %v", tc.filter, err)
		}
		if len(got) != len(tc.wantStatus) {
			t.Fatalf("filter %q got %d bugs, want %v", tc.filter, len(got), tc.wantStatus)
		}
		for i, status := range tc.wantStatus {
			if got[i].Status != status {
				t.Fatalf("filter %q bug[%d] status = %q, want %q", tc.filter, i, got[i].Status, status)
			}
		}
	}
	wantUpstream := []string{"unresolved", "unclosed", "all", "all"}
	if strings.Join(gotStatus, ",") != strings.Join(wantUpstream, ",") {
		t.Fatalf("upstream statuses = %v, want %v", gotStatus, wantUpstream)
	}
}

func TestZentaoBugOperatorRequiresAdminOrProjectOwner(t *testing.T) {
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "true")
	h, _ := newAutomationTestHandlers(t)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req = req.WithContext(context.WithValue(req.Context(), requestUserContextKey{}, &auth.User{ID: 99, LoginName: "ordinary"}))
	ctx.Request = req
	if h.requireZentaoBugOperator(ctx) {
		t.Fatal("ordinary user must not execute ZenTao bug writes")
	}
	if ctx.Writer.Status() != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", ctx.Writer.Status())
	}
	if err := h.repo.PutProject(domain.Project{ID: "proj", Key: "PROJ", Name: "Project", OwnerID: 99}); err != nil {
		t.Fatal(err)
	}
	if err := h.table(); err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(zentaoAutomationConfig{ProductID: "7", ProjectID: "proj", OwnerUserID: 99})
	if err := h.repo.DB.Exec(`REPLACE INTO zentao_user_automation (user_id, payload, updated_at) VALUES (99, ?, CURRENT_TIMESTAMP)`, string(cfg)).Error; err != nil {
		t.Fatal(err)
	}
	ctx, _ = gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req
	if !h.requireZentaoBugOperator(ctx) {
		t.Fatalf("project owner should be allowed, status=%d", ctx.Writer.Status())
	}
}

func zentaoTestBugWithStatus(id int, status string) map[string]any {
	bug := zentaoTestBugDetail()
	bug["id"] = id
	bug["status"] = status
	return bug
}

func TestResolveLinkedZentaoBugsOnlyResolvesActiveAndNeverCloses(t *testing.T) {
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "false")
	mock := newZentaoMockServer(t)
	t.Setenv("ZENTAO_BASE_URL", mock.server.URL)
	t.Setenv("ZENTAO_ACCOUNT", "Carter")
	t.Setenv("ZENTAO_PASSWORD", "secret")

	mock.set(http.MethodPost, "/api.php/v1/tokens", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusCreated, map[string]string{"token": "tok"})
	})
	statuses := map[string]string{"8011": "active", "8012": "resolved", "8013": "closed"}
	for id, status := range statuses {
		id, status := id, status
		mock.set(http.MethodGet, "/api.php/v1/bugs/"+id, func(w http.ResponseWriter, r *http.Request, _ []byte) {
			n, _ := strconv.Atoi(id)
			zentaoTestJSON(w, http.StatusOK, zentaoTestBugWithStatus(n, status))
		})
		mock.set(http.MethodPost, "/api.php/v1/bugs/"+id+"/resolve", func(w http.ResponseWriter, r *http.Request, _ []byte) {
			zentaoTestJSON(w, http.StatusOK, zentaoTestBugWithStatus(8011, "resolved"))
		})
		mock.set(http.MethodPost, "/api.php/v1/bugs/"+id+"/close", func(w http.ResponseWriter, r *http.Request, _ []byte) {
			t.Errorf("close endpoint must never be called for bug %s", id)
			zentaoTestJSON(w, http.StatusOK, map[string]any{"ok": true})
		})
	}

	h, s := newAutomationTestHandlers(t)
	issue := domain.Issue{
		ID: "issue-zt-auto", ProjectID: "proj",
		Title:  "[禅道 Bug #8011] [禅道 Bug #8012] [禅道 Bug #8013] [禅道 Bug #8011] 修复导出",
		Status: "todo",
	}
	if err := s.PutIssue(issue); err != nil {
		t.Fatal(err)
	}
	result, err := h.resolveLinkedZentaoBugs(context.Background(), issue.ID, "LoopForge", 0, "自动标记说明")
	if err != nil {
		t.Fatalf("resolveLinkedZentaoBugs: %v", err)
	}
	if !result.OK {
		t.Fatalf("result should be ok: %+v", result)
	}
	if strings.Join(result.BugIDs, ",") != "8011,8012,8013" {
		t.Fatalf("bugIds = %v", result.BugIDs)
	}
	if strings.Join(result.Resolved, ",") != "8011" {
		t.Fatalf("resolved = %v", result.Resolved)
	}
	if strings.Join(result.Skipped, ",") != "8012,8013" {
		t.Fatalf("skipped = %v", result.Skipped)
	}
	if len(result.Failed) != 0 {
		t.Fatalf("failed = %v", result.Failed)
	}
	if calls := mock.callsFor(http.MethodPost, "/api.php/v1/bugs/8011/resolve"); len(calls) != 1 {
		t.Fatalf("8011 resolve calls = %d, want 1", len(calls))
	} else if calls[0].Body["resolution"] != "fixed" || !strings.Contains(calls[0].Body["comment"].(string), "自动标记说明") {
		t.Fatalf("resolve body = %v", calls[0].Body)
	}
	for _, id := range []string{"8012", "8013"} {
		if calls := mock.callsFor(http.MethodPost, "/api.php/v1/bugs/"+id+"/resolve"); len(calls) != 0 {
			t.Fatalf("bug %s should be skipped, resolve calls = %d", id, len(calls))
		}
	}
	for _, id := range []string{"8011", "8012", "8013"} {
		if calls := mock.callsFor(http.MethodPost, "/api.php/v1/bugs/"+id+"/close"); len(calls) != 0 {
			t.Fatalf("bug %s close calls = %d, want 0", id, len(calls))
		}
	}
	stored, _ := s.Issue(issue.ID)
	var actions []string
	for _, op := range stored.Operations {
		actions = append(actions, op.Action)
	}
	wantActions := []string{"zentao_resolve", "zentao_resolve_skipped", "zentao_resolve_skipped"}
	if strings.Join(actions, ",") != strings.Join(wantActions, ",") {
		t.Fatalf("operations = %v, want %v", actions, wantActions)
	}
	for _, op := range stored.Operations {
		if op.Actor != "LoopForge" {
			t.Fatalf("auto operation actor = %q, want LoopForge", op.Actor)
		}
	}
}

func TestResolveLinkedZentaoBugsSurfacesFailuresAndNoLinkedTitle(t *testing.T) {
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "false")
	mock := newZentaoMockServer(t)
	t.Setenv("ZENTAO_BASE_URL", mock.server.URL)
	t.Setenv("ZENTAO_ACCOUNT", "Carter")
	t.Setenv("ZENTAO_PASSWORD", "secret")
	mock.set(http.MethodPost, "/api.php/v1/tokens", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusCreated, map[string]string{"token": "tok"})
	})
	mock.set(http.MethodGet, "/api.php/v1/bugs/8021", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusOK, zentaoTestBugWithStatus(8021, "active"))
	})
	mock.set(http.MethodPost, "/api.php/v1/bugs/8021/resolve", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusBadRequest, map[string]string{"error": "bug state changed"})
	})

	h, s := newAutomationTestHandlers(t)
	failedIssue := domain.Issue{ID: "issue-zt-fail", ProjectID: "proj", Title: "[禅道 Bug #8021] 失败场景", Status: "todo"}
	if err := s.PutIssue(failedIssue); err != nil {
		t.Fatal(err)
	}
	result, err := h.resolveLinkedZentaoBugs(context.Background(), failedIssue.ID, "LoopForge", 0, "")
	if err != nil {
		t.Fatalf("resolveLinkedZentaoBugs error = %v", err)
	}
	if result.OK || strings.Join(result.Failed, ",") != "8021" {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Message, "bug state changed") {
		t.Fatalf("message should surface upstream error: %q", result.Message)
	}
	stored, _ := s.Issue(failedIssue.ID)
	if len(stored.Operations) != 1 || stored.Operations[0].Action != "zentao_resolve_failed" || !strings.Contains(stored.Operations[0].Detail, "bug state changed") {
		t.Fatalf("failure operations = %+v", stored.Operations)
	}

	plainIssue := domain.Issue{ID: "issue-zt-plain", ProjectID: "proj", Title: "没有关联禅道 Bug", Status: "todo"}
	if err := s.PutIssue(plainIssue); err != nil {
		t.Fatal(err)
	}
	plainResult, err := h.resolveLinkedZentaoBugs(context.Background(), plainIssue.ID, "LoopForge", 0, "")
	if err != nil || !plainResult.OK || len(plainResult.BugIDs) != 0 || len(plainResult.Results) != 0 {
		t.Fatalf("plain result = %+v err=%v", plainResult, err)
	}

	t.Setenv("ZENTAO_BASE_URL", "")
	t.Setenv("ZENTAO_ACCOUNT", "")
	t.Setenv("ZENTAO_PASSWORD", "")
	if _, err := h.resolveLinkedZentaoBugs(context.Background(), failedIssue.ID, "LoopForge", 0, ""); !errors.Is(err, errZentaoNotConfigured) {
		t.Fatalf("unconfigured error = %v, want errZentaoNotConfigured", err)
	}
}

func TestManualZentaoResolveIssueEndpoint(t *testing.T) {
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "false")
	mock := newZentaoMockServer(t)
	t.Setenv("ZENTAO_BASE_URL", mock.server.URL)
	t.Setenv("ZENTAO_ACCOUNT", "Carter")
	t.Setenv("ZENTAO_PASSWORD", "secret")
	mock.set(http.MethodPost, "/api.php/v1/tokens", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusCreated, map[string]string{"token": "tok"})
	})
	mock.set(http.MethodGet, "/api.php/v1/bugs/8031", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusOK, zentaoTestBugWithStatus(8031, "active"))
	})
	mock.set(http.MethodPost, "/api.php/v1/bugs/8031/resolve", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		zentaoTestJSON(w, http.StatusOK, zentaoTestBugWithStatus(8031, "resolved"))
	})
	mock.set(http.MethodPost, "/api.php/v1/bugs/8031/close", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		t.Error("manual resolve must not close the bug")
		zentaoTestJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	h, s := newAutomationTestHandlers(t)
	issue := domain.Issue{ID: "issue-zt-manual", ProjectID: "proj", Title: "[禅道 Bug #8031] 人工标记", Status: "todo"}
	if err := s.PutIssue(issue); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	issues := &issuesHandlers{deps: h.deps}
	router := gin.New()
	router.Any("/api/issues/:id/zentao-resolve", issues.issue)

	rec := performZentaoRequest(t, router, http.MethodPost, "/api/issues/"+issue.ID+"/zentao-resolve", `{"comment":"人工确认修改完成"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("manual resolve status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["ok"] != true || resp["message"] == "" {
		t.Fatalf("manual resolve response = %v", resp)
	}
	if resolved, _ := resp["resolved"].([]any); len(resolved) != 1 || resolved[0] != "8031" {
		t.Fatalf("resolved = %v", resp["resolved"])
	}
	if calls := mock.callsFor(http.MethodPost, "/api.php/v1/bugs/8031/resolve"); len(calls) != 1 || !strings.Contains(calls[0].Body["comment"].(string), "人工确认修改完成") {
		t.Fatalf("resolve calls = %+v", calls)
	}
	stored, _ := s.Issue(issue.ID)
	if len(stored.Operations) != 1 || stored.Operations[0].Action != "zentao_resolve" || stored.Operations[0].Actor != "tester" {
		t.Fatalf("manual operations = %+v", stored.Operations)
	}

	plain := domain.Issue{ID: "issue-zt-manual-plain", ProjectID: "proj", Title: "无关联", Status: "todo"}
	if err := s.PutIssue(plain); err != nil {
		t.Fatal(err)
	}
	rec = performZentaoRequest(t, router, http.MethodPost, "/api/issues/"+plain.ID+"/zentao-resolve", `{}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "未关联禅道 Bug") {
		t.Fatalf("plain manual resolve = %d %s", rec.Code, rec.Body.String())
	}

	// Auth-enabled requests require platform admin or the automation project's owner.
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "true")
	router2 := gin.New()
	router2.Any("/api/issues/:id/zentao-resolve", issues.issue)
	req := httptest.NewRequest(http.MethodPost, "/api/issues/"+issue.ID+"/zentao-resolve", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), requestUserContextKey{}, &auth.User{ID: 99, LoginName: "ordinary"}))
	rec = httptest.NewRecorder()
	router2.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "平台管理员") {
		t.Fatalf("ordinary manual resolve = %d %s", rec.Code, rec.Body.String())
	}
}
