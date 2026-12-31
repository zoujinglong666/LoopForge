package httpapi

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

var (
	zentaoDigitsPattern  = regexp.MustCompile(`^[0-9]+$`)
	zentaoAccountPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	zentaoDatePattern    = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}([ T][0-9]{2}:[0-9]{2}(:[0-9]{2})?)?$`)
	zentaoRandPattern    = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)
)

var zentaoResolutionLabels = map[string]string{
	"bydesign":   "设计如此",
	"duplicate":  "重复 Bug",
	"external":   "外部原因",
	"fixed":      "已解决",
	"notrepro":   "无法重现",
	"postponed":  "延期处理",
	"willnotfix": "不予解决",
	"tostory":    "转需求",
}

var zentaoBugTypeLabels = map[string]string{
	"codeerror":    "代码错误",
	"config":       "配置相关",
	"install":      "安装部署",
	"security":     "安全相关",
	"performance":  "性能问题",
	"standard":     "标准规范",
	"automation":   "测试脚本",
	"designdefect": "设计缺陷",
	"others":       "其他",
}

func zentaoAnyString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case float64:
		if typed == float64(int64(typed)) {
			return fmt.Sprintf("%d", int64(typed))
		}
		return strings.TrimSpace(fmt.Sprint(typed))
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func zentaoStringList(value any) []string {
	out := make([]string, 0)
	add := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	switch typed := value.(type) {
	case nil:
		return out
	case string:
		add(typed)
	case []any:
		for _, item := range typed {
			add(zentaoAnyString(item))
		}
	case []string:
		for _, item := range typed {
			add(item)
		}
	default:
		add(strings.TrimSpace(fmt.Sprint(typed)))
	}
	return out
}

func validateZentaoComment(comment string) error {
	if utf8.RuneCountInString(comment) > 5000 {
		return fmt.Errorf("备注内容不能超过 5000 字")
	}
	return nil
}

func validateZentaoAccount(account string) error {
	if account == "" {
		return nil
	}
	if !zentaoAccountPattern.MatchString(account) {
		return fmt.Errorf("禅道账号格式不正确")
	}
	return nil
}

func validateZentaoMailto(values []string) error {
	for _, account := range values {
		if err := validateZentaoAccount(account); err != nil {
			return err
		}
	}
	return nil
}

func (c *zentaoClient) postJSON(path string, payload any) (any, error) {
	if c.token == "" {
		if err := c.login(); err != nil {
			return nil, err
		}
	}
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	target := c.baseURL + path
	doPost := func() (*http.Response, []byte, error) {
		req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(rawPayload))
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Token", c.token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, nil, fmt.Errorf("无法连接禅道：%w", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return resp, body, nil
	}
	resp, body, err := doPost()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		if err := c.login(); err != nil {
			return nil, err
		}
		resp, body, err = doPost()
		if err != nil {
			return nil, err
		}
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("禅道接口返回错误（%d）：%s", resp.StatusCode, zentaoErrorText(body))
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return map[string]any{}, nil
	}
	var decoded any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("禅道接口返回的不是 JSON：%s", zentaoLegacyErrorText(string(body)))
	}
	return decoded, nil
}

func zentaoCommentHTML(comment string) string {
	text := strings.ReplaceAll(comment, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.ReplaceAll(html.EscapeString(text), "\n", "<br/>")
}

func zentaoLegacyErrorText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "空响应"
	}
	var payload map[string]any
	if json.Unmarshal([]byte(trimmed), &payload) == nil {
		if msg := zentaoErrorText([]byte(trimmed)); msg != "" {
			return msg
		}
	}
	text := cleanZentaoText(trimmed)
	if text == "" {
		text = trimmed
	}
	runes := []rune(text)
	if len(runes) > 300 {
		text = string(runes[:300]) + "…"
	}
	return text
}

func (c *zentaoClient) legacyWebClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	timeout := 30 * time.Second
	var transport http.RoundTripper
	if c.http != nil {
		if c.http.Timeout > 0 {
			timeout = c.http.Timeout
		}
		transport = c.http.Transport
	}
	return &http.Client{Timeout: timeout, Transport: transport, Jar: jar}
}

func legacyRequest(client *http.Client, method, target string, form url.Values, headers map[string]string) (int, []byte, error) {
	var reader io.Reader
	if form != nil {
		reader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		return 0, nil, err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("无法连接禅道：%w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return resp.StatusCode, body, nil
}

// legacyWebPost authenticates through ZenTao's web login and posts a legacy
// action form. ZenTao 18.3 does not expose v1 endpoints for bug comments,
// confirm and activate, while the web controllers are still available.
func (c *zentaoClient) legacyWebPost(path string, form url.Values, refererPath string) error {
	client := c.legacyWebClient()
	loginURL := c.baseURL + "/user-login.html"
	status, body, err := legacyRequest(client, http.MethodGet, loginURL, nil, nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("禅道旧版登录页返回错误（%d）：%s", status, zentaoLegacyErrorText(string(body)))
	}

	randomURL := c.baseURL + "/user-refreshRandom.html"
	status, body, err = legacyRequest(client, http.MethodGet, randomURL, nil, map[string]string{
		"X-Requested-With": "XMLHttpRequest",
		"Referer":          loginURL,
		"Accept":           "application/json, text/javascript, */*; q=0.01",
	})
	if err != nil {
		return err
	}
	rand := strings.TrimSpace(string(body))
	if status >= 400 || !zentaoRandPattern.MatchString(rand) || len(rand) > 32 {
		return fmt.Errorf("禅道旧版登录失败：未获取到登录随机数")
	}

	first := md5.Sum([]byte(c.password))
	second := md5.Sum([]byte(hex.EncodeToString(first[:]) + rand))
	loginForm := url.Values{
		"account":          {c.account},
		"password":         {hex.EncodeToString(second[:])},
		"passwordStrength": {"1"},
		"referer":          {"/"},
		"verifyRand":       {rand},
		"keepLogin":        {"0"},
		"captcha":          {""},
	}
	status, body, err = legacyRequest(client, http.MethodPost, loginURL, loginForm, map[string]string{
		"X-Requested-With": "XMLHttpRequest",
		"Referer":          loginURL,
		"Accept":           "application/json, text/javascript, */*; q=0.01",
	})
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("禅道旧版登录失败（%d）：%s", status, zentaoLegacyErrorText(string(body)))
	}
	var loginResult struct {
		Result  string `json:"result"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &loginResult); err != nil {
		return fmt.Errorf("禅道旧版登录返回格式异常：%s", zentaoLegacyErrorText(string(body)))
	}
	if loginResult.Result != "success" {
		message := strings.TrimSpace(loginResult.Message)
		if message == "" {
			message = zentaoLegacyErrorText(string(body))
		}
		return fmt.Errorf("禅道旧版登录失败：%s", message)
	}

	actionPath := strings.TrimSpace(path)
	if !strings.HasPrefix(actionPath, "/") {
		actionPath = "/" + actionPath
	}
	referer := c.baseURL + "/"
	if refererPath != "" {
		if !strings.HasPrefix(refererPath, "/") {
			refererPath = "/" + refererPath
		}
		referer = c.baseURL + refererPath
	}
	status, body, err = legacyRequest(client, http.MethodPost, c.baseURL+actionPath, form, map[string]string{
		"X-Requested-With": "XMLHttpRequest",
		"Referer":          referer,
		"Accept":           "*/*",
	})
	if err != nil {
		return err
	}
	text := string(body)
	if status >= 400 {
		return fmt.Errorf("禅道旧版操作返回错误（%d）：%s", status, zentaoLegacyErrorText(text))
	}
	lower := strings.ToLower(text)
	if strings.Contains(text, "登录已超时") || strings.Contains(text, "登录超时") ||
		strings.Contains(lower, "user-login") || strings.Contains(text, "PARAM_CODE_MISSING") ||
		strings.Contains(lower, `"result":false`) || strings.Contains(lower, "<html") && !strings.Contains(text, "location") && !strings.Contains(text, "reload") {
		return fmt.Errorf("禅道旧版操作失败：%s", zentaoLegacyErrorText(text))
	}
	if strings.Contains(text, "location") || strings.Contains(text, "reload") {
		return nil
	}
	return fmt.Errorf("禅道旧版操作失败：%s", zentaoLegacyErrorText(text))
}

func (c *zentaoClient) legacyComment(bugID, comment string) error {
	path := "/action-comment-bug-" + url.PathEscape(bugID) + ".html"
	referer := "/bug-view-" + url.PathEscape(bugID) + ".html"
	form := url.Values{"comment": {zentaoCommentHTML(comment)}}
	return c.legacyWebPost(path, form, referer)
}

func (h *zentaoHandlers) requireZentaoBugOperator(c *gin.Context) bool {
	if !authRequired() || h.isPlatformAdmin(c.Request) {
		return true
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok || user == nil || user.ID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
		return false
	}
	cfg := h.loadAutomationForUser(user.ID)
	if cfg.ProjectID != "" {
		if project, found := h.repo.Project(cfg.ProjectID); found && project.OwnerID == user.ID {
			return true
		}
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "只有平台管理员或当前派活项目 Owner 可以执行禅道写操作"})
	return false
}

func (h *zentaoHandlers) bugActionContext(c *gin.Context) (string, *zentaoClient, bool) {
	settings := h.loadSettingsForRequest(c)
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未配置禅道连接"})
		return "", nil, false
	}
	bugID := strings.TrimSpace(c.Param("id"))
	if !zentaoDigitsPattern.MatchString(bugID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Bug 编号格式不正确"})
		return "", nil, false
	}
	return bugID, newZentaoClient(settings, h.httpClient()), true
}

func (h *zentaoHandlers) zentaoOperator(c *gin.Context) string {
	if user, ok := h.requestUser(c.Request, true); ok && user != nil {
		name := strings.TrimSpace(user.LoginName)
		if chinese := strings.TrimSpace(user.ChineseName); chinese != "" {
			if name == "" {
				name = chinese
			} else {
				name += "(" + chinese + ")"
			}
		}
		if name != "" {
			return name
		}
	}
	return "unknown"
}

func (h *zentaoHandlers) respondBugWrite(c *gin.Context, client *zentaoClient, bugID, action, detail, message string, err error) {
	operator := h.zentaoOperator(c)
	if err != nil {
		log.Printf("zentao bug %s %s by %s failed: %v", bugID, action, operator, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if detail != "" {
		log.Printf("zentao bug %s %s by %s (%s)", bugID, action, operator, detail)
	} else {
		log.Printf("zentao bug %s %s by %s", bugID, action, operator)
	}
	bug, getErr := client.getBug(bugID)
	if getErr != nil {
		log.Printf("zentao bug %s refresh after %s failed: %v", bugID, action, getErr)
		c.JSON(http.StatusOK, gin.H{
			"ok":      true,
			"message": message,
			"warning": "操作已成功，但刷新 Bug 详情失败：" + getErr.Error(),
		})
		return
	}
	bug.AIDescription = h.loadBugAIDescription(h.loadSettingsForRequest(c), bug.ID)
	c.JSON(http.StatusOK, gin.H{"ok": true, "message": message, "bug": bug})
}

func (h *zentaoHandlers) users(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	settings := h.loadSettingsForRequest(c)
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未配置禅道连接"})
		return
	}
	client := newZentaoClient(settings, h.httpClient())
	users, err := client.listUsers()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, users)
}

type zentaoCloseRequest struct {
	Comment string `json:"comment"`
}

func (h *zentaoHandlers) closeBug(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !h.requireZentaoBugOperator(c) {
		return
	}
	bugID, client, ok := h.bugActionContext(c)
	if !ok {
		return
	}
	var body zentaoCloseRequest
	if !decodeLimit(c, &body, 64<<10) {
		return
	}
	comment := strings.TrimSpace(body.Comment)
	if err := validateZentaoComment(comment); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	_, err := client.postJSON("/api.php/v1/bugs/"+bugID+"/close", map[string]any{"comment": comment})
	h.respondBugWrite(c, client, bugID, "close", "", "Bug 已关闭", err)
}

type zentaoResolveRequest struct {
	Resolution    string `json:"resolution"`
	ResolvedBuild string `json:"resolvedBuild"`
	ResolvedDate  string `json:"resolvedDate"`
	DuplicateBug  any    `json:"duplicateBug"`
	AssignedTo    string `json:"assignedTo"`
	Comment       string `json:"comment"`
}

func (h *zentaoHandlers) resolveBug(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !h.requireZentaoBugOperator(c) {
		return
	}
	bugID, client, ok := h.bugActionContext(c)
	if !ok {
		return
	}
	var body zentaoResolveRequest
	if !decodeLimit(c, &body, 64<<10) {
		return
	}
	resolution := strings.TrimSpace(body.Resolution)
	if _, valid := zentaoResolutionLabels[resolution]; !valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择有效的解决方案"})
		return
	}
	duplicate := zentaoAnyString(body.DuplicateBug)
	if resolution == "duplicate" {
		if !zentaoDigitsPattern.MatchString(duplicate) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "解决为重复 Bug 时必须填写重复的 Bug 编号"})
			return
		}
		if duplicate == bugID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "不能把 Bug 关联为重复自身"})
			return
		}
	} else {
		duplicate = ""
	}
	assignedTo := strings.TrimSpace(body.AssignedTo)
	if err := validateZentaoAccount(assignedTo); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	comment := strings.TrimSpace(body.Comment)
	if err := validateZentaoComment(comment); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resolvedBuild := strings.TrimSpace(body.ResolvedBuild)
	if utf8.RuneCountInString(resolvedBuild) > 120 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "解决版本不能超过 120 字"})
		return
	}
	resolvedDate := strings.TrimSpace(body.ResolvedDate)
	if resolvedDate != "" && !zentaoDatePattern.MatchString(resolvedDate) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "解决时间格式不正确"})
		return
	}
	payload := map[string]any{
		"resolution": resolution,
		"comment":    comment,
	}
	if duplicate != "" {
		payload["duplicateBug"] = duplicate
	}
	if resolvedBuild != "" {
		payload["resolvedBuild"] = resolvedBuild
	}
	if resolvedDate != "" {
		payload["resolvedDate"] = resolvedDate
	}
	if assignedTo != "" {
		payload["assignedTo"] = assignedTo
	}
	_, err := client.postJSON("/api.php/v1/bugs/"+bugID+"/resolve", payload)
	detail := "resolution=" + resolution
	if duplicate != "" {
		detail += " duplicate=" + duplicate
	}
	h.respondBugWrite(c, client, bugID, "resolve", detail, "Bug 已解决", err)
}

type zentaoAssignRequest struct {
	AssignedTo string `json:"assignedTo"`
	Mailto     any    `json:"mailto"`
	Comment    string `json:"comment"`
}

func (h *zentaoHandlers) assignBug(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !h.requireZentaoBugOperator(c) {
		return
	}
	bugID, client, ok := h.bugActionContext(c)
	if !ok {
		return
	}
	var body zentaoAssignRequest
	if !decodeLimit(c, &body, 64<<10) {
		return
	}
	assignedTo := strings.TrimSpace(body.AssignedTo)
	if assignedTo == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择指派给谁"})
		return
	}
	if err := validateZentaoAccount(assignedTo); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	mailto := zentaoStringList(body.Mailto)
	if err := validateZentaoMailto(mailto); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	comment := strings.TrimSpace(body.Comment)
	if err := validateZentaoComment(comment); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	payload := map[string]any{
		"assignedTo": assignedTo,
		"mailto":     mailto,
		"comment":    comment,
	}
	_, err := client.postJSON("/api.php/v1/bugs/"+bugID+"/assign", payload)
	h.respondBugWrite(c, client, bugID, "assign", "assignedTo="+assignedTo, "Bug 已指派", err)
}

type zentaoConfirmRequest struct {
	AssignedTo string `json:"assignedTo"`
	Mailto     any    `json:"mailto"`
	Comment    string `json:"comment"`
	Pri        string `json:"pri"`
	Type       string `json:"type"`
}

func (h *zentaoHandlers) confirmBug(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !h.requireZentaoBugOperator(c) {
		return
	}
	bugID, client, ok := h.bugActionContext(c)
	if !ok {
		return
	}
	var body zentaoConfirmRequest
	if !decodeLimit(c, &body, 64<<10) {
		return
	}
	assignedTo := strings.TrimSpace(body.AssignedTo)
	if err := validateZentaoAccount(assignedTo); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	pri := strings.TrimSpace(body.Pri)
	if pri != "" {
		if _, valid := map[string]bool{"1": true, "2": true, "3": true, "4": true}[pri]; !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请选择有效的优先级"})
			return
		}
	}
	bugType := strings.TrimSpace(body.Type)
	if bugType != "" {
		if _, valid := zentaoBugTypeLabels[bugType]; !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请选择有效的 Bug 类型"})
			return
		}
	}
	mailto := zentaoStringList(body.Mailto)
	if err := validateZentaoMailto(mailto); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	comment := strings.TrimSpace(body.Comment)
	if err := validateZentaoComment(comment); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	payload := map[string]any{
		"mailto":  mailto,
		"comment": comment,
	}
	if assignedTo != "" {
		payload["assignedTo"] = assignedTo
	}
	if pri != "" {
		payload["pri"] = pri
	}
	if bugType != "" {
		payload["type"] = bugType
	}
	_, err := client.postJSON("/api.php/v1/bugs/"+bugID+"/confirm", payload)
	h.respondBugWrite(c, client, bugID, "confirm", "pri="+pri+" type="+bugType, "Bug 已确认", err)
}

type zentaoActivateRequest struct {
	AssignedTo  string `json:"assignedTo"`
	OpenedBuild any    `json:"openedBuild"`
	Comment     string `json:"comment"`
}

func (h *zentaoHandlers) activateBug(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !h.requireZentaoBugOperator(c) {
		return
	}
	bugID, client, ok := h.bugActionContext(c)
	if !ok {
		return
	}
	var body zentaoActivateRequest
	if !decodeLimit(c, &body, 64<<10) {
		return
	}
	assignedTo := strings.TrimSpace(body.AssignedTo)
	if err := validateZentaoAccount(assignedTo); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	comment := strings.TrimSpace(body.Comment)
	if err := validateZentaoComment(comment); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	builds := zentaoStringList(body.OpenedBuild)
	payload := map[string]any{
		"comment": comment,
	}
	if assignedTo != "" {
		payload["assignedTo"] = assignedTo
	}
	if len(builds) > 0 {
		payload["openedBuild"] = builds
	}
	_, err := client.postJSON("/api.php/v1/bugs/"+bugID+"/active", payload)
	h.respondBugWrite(c, client, bugID, "activate", "assignedTo="+assignedTo, "Bug 已激活", err)
}

type zentaoCommentRequest struct {
	Comment string `json:"comment"`
}

func (h *zentaoHandlers) commentBug(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !h.requireZentaoBugOperator(c) {
		return
	}
	bugID, client, ok := h.bugActionContext(c)
	if !ok {
		return
	}
	var body zentaoCommentRequest
	if !decodeLimit(c, &body, 64<<10) {
		return
	}
	comment := strings.TrimSpace(body.Comment)
	if comment == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "评论内容不能为空"})
		return
	}
	if err := validateZentaoComment(comment); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	err := client.legacyComment(bugID, comment)
	h.respondBugWrite(c, client, bugID, "comment", "", "评论已添加", err)
}

var errZentaoNotConfigured = errors.New("尚未配置禅道连接")

// zentaoResolveMu serializes automatic and manual linked-bug resolves so the
// getBug -> resolve check stays idempotent across handler instances.
var zentaoResolveMu sync.Mutex

type zentaoResolveBugResult struct {
	BugID   string `json:"bugId"`
	Status  string `json:"status,omitempty"`
	Outcome string `json:"outcome"` // resolved, skipped, failed
	Message string `json:"message,omitempty"`
}

type zentaoResolveLinkedResult struct {
	OK       bool                     `json:"ok"`
	BugIDs   []string                 `json:"bugIds"`
	Resolved []string                 `json:"resolved,omitempty"`
	Skipped  []string                 `json:"skipped,omitempty"`
	Failed   []string                 `json:"failed,omitempty"`
	Results  []zentaoResolveBugResult `json:"results"`
	Message  string                   `json:"message"`
}

// zentaoLinkedBugIDsFromTitle extracts numeric ZenTao bug IDs referenced by
// an issue title. Order is preserved and duplicate IDs are ignored.
func zentaoLinkedBugIDsFromTitle(title string) []string {
	matches := zentaoBugTitlePattern.FindAllStringSubmatch(title, -1)
	seen := map[string]bool{}
	ids := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		id := strings.TrimSpace(match[1])
		if !zentaoDigitsPattern.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func zentaoResolveComment(reason string, issue domain.Issue) string {
	lines := []string{strings.TrimSpace(reason)}
	if title := strings.TrimSpace(issue.Title); title != "" {
		lines = append(lines, "LoopForge 需求："+title)
	}
	if id := strings.TrimSpace(issue.ID); id != "" {
		lines = append(lines, "需求 ID："+id)
	}
	text := strings.Join(lines, "\n")
	runes := []rune(text)
	if len(runes) > 5000 {
		text = string(runes[:5000])
	}
	return text
}

func zentaoResolveLinkedMessage(result zentaoResolveLinkedResult) string {
	parts := make([]string, 0, 3)
	if len(result.Resolved) > 0 {
		parts = append(parts, fmt.Sprintf("已将 %d 个禅道 Bug 标记为已修改", len(result.Resolved)))
	}
	if len(result.Skipped) > 0 {
		ids := make([]string, 0, len(result.Skipped))
		for _, id := range result.Skipped {
			ids = append(ids, "#"+id)
		}
		parts = append(parts, fmt.Sprintf("跳过 %d 个已关闭或已解决的 Bug（%s）", len(result.Skipped), strings.Join(ids, "、")))
	}
	if len(result.Failed) > 0 {
		failures := make([]string, 0, len(result.Failed))
		for _, item := range result.Results {
			if item.Outcome == "failed" {
				failures = append(failures, "#"+item.BugID+" "+item.Message)
			}
		}
		parts = append(parts, fmt.Sprintf("%d 个 Bug 标记失败：%s", len(result.Failed), strings.Join(failures, "；")))
	}
	if len(parts) == 0 {
		return "没有需要标记的禅道 Bug"
	}
	return strings.Join(parts, "；")
}

// resolveLinkedZentaoBugs marks bugs linked from the issue title as resolved
// (resolution=fixed) in ZenTao. Closed or already-resolved bugs are skipped
// idempotently. It never calls the close endpoint: closing a bug stays a
// manual action performed by a person in ZenTao.
func (h *zentaoHandlers) resolveLinkedZentaoBugs(ctx context.Context, issueID, actor string, actorUserID int64, reason string) (zentaoResolveLinkedResult, error) {
	result := zentaoResolveLinkedResult{OK: true, BugIDs: []string{}, Results: []zentaoResolveBugResult{}}
	issue, ok := h.repo.Issue(issueID)
	if !ok {
		return result, fmt.Errorf("issue not found")
	}
	ids := zentaoLinkedBugIDsFromTitle(issue.Title)
	if len(ids) == 0 {
		result.Message = "该需求未关联禅道 Bug"
		return result, nil
	}
	result.BugIDs = ids
	settings := h.loadSettings()
	if authRequired() {
		settings = h.loadSettingsForUser(actorUserID)
	}
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		return result, errZentaoNotConfigured
	}
	client := newZentaoClient(settings, h.httpClient())
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "LoopForge 已完成代码修改，将禅道 Bug 标记为已修改"
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "LoopForge"
	}
	comment := zentaoResolveComment(reason, issue)

	zentaoResolveMu.Lock()
	defer zentaoResolveMu.Unlock()

	ops := make([]domain.IssueOperation, 0, len(ids))
	for _, id := range ids {
		item := zentaoResolveBugResult{BugID: id}
		now := time.Now().UTC()
		if err := ctx.Err(); err != nil {
			item.Outcome = "failed"
			item.Message = "操作已取消：" + err.Error()
			result.Failed = append(result.Failed, id)
			ops = append(ops, domain.IssueOperation{
				At: now, Actor: actor, ActorUserID: actorUserID, Action: "zentao_resolve_failed",
				Detail: "禅道 Bug #" + id + " 标记已修改失败：" + item.Message,
			})
			result.Results = append(result.Results, item)
			continue
		}
		bug, err := client.getBug(id)
		if err != nil {
			item.Outcome = "failed"
			item.Message = "查询禅道 Bug 失败：" + err.Error()
			result.Failed = append(result.Failed, id)
			ops = append(ops, domain.IssueOperation{
				At: now, Actor: actor, ActorUserID: actorUserID, Action: "zentao_resolve_failed",
				Detail: "禅道 Bug #" + id + " 标记已修改失败：" + item.Message,
			})
			result.Results = append(result.Results, item)
			continue
		}
		status := strings.ToLower(strings.TrimSpace(bug.Status))
		item.Status = status
		if status == "closed" || status == "resolved" {
			item.Outcome = "skipped"
			if status == "resolved" {
				item.Message = "Bug 已修改/已解决，跳过重复标记"
			} else {
				item.Message = "Bug 已关闭，跳过标记"
			}
			result.Skipped = append(result.Skipped, id)
			ops = append(ops, domain.IssueOperation{
				At: now, Actor: actor, ActorUserID: actorUserID, Action: "zentao_resolve_skipped",
				Detail: "禅道 Bug #" + id + " " + item.Message,
			})
			result.Results = append(result.Results, item)
			continue
		}
		_, resolveErr := client.postJSON("/api.php/v1/bugs/"+id+"/resolve", map[string]any{
			"resolution": "fixed",
			"comment":    comment,
		})
		if resolveErr != nil {
			item.Outcome = "failed"
			item.Message = "标记已修改失败：" + resolveErr.Error()
			result.Failed = append(result.Failed, id)
			ops = append(ops, domain.IssueOperation{
				At: now, Actor: actor, ActorUserID: actorUserID, Action: "zentao_resolve_failed",
				Detail: "禅道 Bug #" + id + " 标记已修改失败：" + resolveErr.Error(),
			})
			result.Results = append(result.Results, item)
			continue
		}
		item.Status = "resolved"
		item.Outcome = "resolved"
		item.Message = "已标记为已修改（resolution=fixed）"
		result.Resolved = append(result.Resolved, id)
		ops = append(ops, domain.IssueOperation{
			At: now, Actor: actor, ActorUserID: actorUserID, Action: "zentao_resolve",
			Detail: "禅道 Bug #" + id + " 已标记为已修改（resolution=fixed）",
		})
		result.Results = append(result.Results, item)
	}
	result.OK = len(result.Failed) == 0
	if len(ops) > 0 {
		if _, err := h.repo.PatchIssue(issue.ID, func(current *domain.Issue) error {
			for _, op := range ops {
				current.AppendOperation(op)
			}
			return nil
		}); err != nil {
			return result, fmt.Errorf("记录禅道联动审计失败：%w", err)
		}
	}
	result.Message = zentaoResolveLinkedMessage(result)
	return result, nil
}
