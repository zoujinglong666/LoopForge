package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

type zentaoHandlers struct {
	*deps
	client       *http.Client
	automationMu sync.Mutex
}

type zentaoSettings struct {
	BaseURL     string `json:"baseUrl"`
	Account     string `json:"account"`
	Password    string `json:"-"`
	ProductID   string `json:"productId"`
	OwnerUserID int64  `json:"-"`
}

type zentaoSettingsView struct {
	BaseURL        string `json:"baseUrl"`
	Account        string `json:"account"`
	ProductID      string `json:"productId"`
	HasPassword    bool   `json:"hasPassword"`
	PasswordMasked string `json:"passwordMasked"`
	Configured     bool   `json:"configured"`
	Source         string `json:"source"`
}

type zentaoProduct struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type zentaoBug struct {
	ID             string         `json:"id"`
	Title          string         `json:"title"`
	Severity       string         `json:"severity"`
	Priority       string         `json:"priority"`
	Status         string         `json:"status"`
	Description    string         `json:"description"`
	ProductID      string         `json:"productId"`
	ProductName    string         `json:"productName,omitempty"`
	Module         string         `json:"module"`
	ModuleTitle    string         `json:"moduleTitle,omitempty"`
	AssignedTo     string         `json:"assignedTo"`
	AssignedToName string         `json:"assignedToName,omitempty"`
	OpenedBy       string         `json:"openedBy"`
	OpenedDate     string         `json:"openedDate"`
	Type           string         `json:"type,omitempty"`
	Confirmed      string         `json:"confirmed,omitempty"`
	OpenedBuild    string         `json:"openedBuild,omitempty"`
	Resolution     string         `json:"resolution,omitempty"`
	ResolvedBy     string         `json:"resolvedBy,omitempty"`
	ResolvedDate   string         `json:"resolvedDate,omitempty"`
	ResolvedBuild  string         `json:"resolvedBuild,omitempty"`
	ClosedBy       string         `json:"closedBy,omitempty"`
	ClosedDate     string         `json:"closedDate,omitempty"`
	ActivatedCount string         `json:"activatedCount,omitempty"`
	LastEditedBy   string         `json:"lastEditedBy,omitempty"`
	LastEditedDate string         `json:"lastEditedDate,omitempty"`
	AIDescription  string         `json:"aiDescription"`
	Actions        []zentaoAction `json:"actions,omitempty"`
	Files          []zentaoFile   `json:"files,omitempty"`
	URL            string         `json:"url"`
}

type zentaoAction struct {
	ID      string `json:"id"`
	Action  string `json:"action"`
	Actor   string `json:"actor"`
	Date    string `json:"date"`
	Comment string `json:"comment"`
}

type zentaoFile struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Extension string `json:"extension,omitempty"`
	Size      string `json:"size,omitempty"`
	AddedBy   string `json:"addedBy,omitempty"`
	AddedDate string `json:"addedDate,omitempty"`
}

type zentaoUser struct {
	ID       string `json:"id"`
	Account  string `json:"account"`
	Realname string `json:"realname"`
	Role     string `json:"role,omitempty"`
}

func (h *zentaoHandlers) httpClient() *http.Client {
	if h.client != nil {
		return h.client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (h *zentaoHandlers) requireLogin(c *gin.Context) bool {
	if _, ok := h.requestUser(c.Request, true); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
		return false
	}
	return true
}

func (h *zentaoHandlers) table() error {
	if err := h.repo.DB.Exec(`CREATE TABLE IF NOT EXISTS zentao_settings (
		id BIGINT PRIMARY KEY,
		base_url VARCHAR(300) NOT NULL DEFAULT '',
		account VARCHAR(120) NOT NULL DEFAULT '',
		password VARCHAR(300) NOT NULL DEFAULT '',
		product_id VARCHAR(40) NOT NULL DEFAULT '',
		updated_at DATETIME NULL
	)`).Error; err != nil {
		return err
	}
	if err := h.repo.DB.Exec(`CREATE TABLE IF NOT EXISTS zentao_automation (
		id BIGINT PRIMARY KEY,
		payload LONGTEXT NULL,
		updated_at DATETIME NULL
	)`).Error; err != nil {
		return err
	}
	if err := h.repo.DB.Exec(`CREATE TABLE IF NOT EXISTS zentao_bug_ai_notes (
		base_url VARCHAR(300) NOT NULL DEFAULT '',
		bug_id VARCHAR(64) NOT NULL DEFAULT '',
		ai_description LONGTEXT NULL,
		updated_by VARCHAR(160) NOT NULL DEFAULT '',
		updated_at DATETIME NULL,
		PRIMARY KEY (base_url, bug_id)
	)`).Error; err != nil {
		return err
	}
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS zentao_user_settings (
			user_id BIGINT PRIMARY KEY,
			base_url VARCHAR(300) NOT NULL DEFAULT '',
			account VARCHAR(120) NOT NULL DEFAULT '',
			password VARCHAR(300) NOT NULL DEFAULT '',
			product_id VARCHAR(40) NOT NULL DEFAULT '',
			updated_at DATETIME NULL
		)`,
		`CREATE TABLE IF NOT EXISTS zentao_user_automation (
			user_id BIGINT PRIMARY KEY,
			payload LONGTEXT NULL,
			updated_at DATETIME NULL
		)`,
		`CREATE TABLE IF NOT EXISTS zentao_user_bug_ai_notes (
			user_id BIGINT NOT NULL DEFAULT 0,
			base_url VARCHAR(300) NOT NULL DEFAULT '',
			bug_id VARCHAR(64) NOT NULL DEFAULT '',
			ai_description LONGTEXT NULL,
			updated_by VARCHAR(160) NOT NULL DEFAULT '',
			updated_at DATETIME NULL,
			PRIMARY KEY (user_id, base_url, bug_id)
		)`,
	} {
		if err := h.repo.DB.Exec(ddl).Error; err != nil {
			return err
		}
	}
	h.migrateLegacyZentaoData()
	return nil
}

// migrateLegacyZentaoData copies the old single-tenant ZenTao connection and
// automation row to the account that owned the automation, so existing
// installations keep working while other accounts can no longer read it.
func (h *zentaoHandlers) migrateLegacyZentaoData() {
	if h == nil || h.repo == nil || h.repo.DB == nil || !authRequired() {
		return
	}
	var legacySettings, legacyAutomation int64
	_ = h.repo.DB.Table("zentao_settings").Where("id = 1").Count(&legacySettings).Error
	_ = h.repo.DB.Table("zentao_automation").Where("id = 1").Count(&legacyAutomation).Error
	if legacySettings == 0 && legacyAutomation == 0 {
		return
	}
	var userRows, autoRows int64
	_ = h.repo.DB.Table("zentao_user_settings").Count(&userRows).Error
	_ = h.repo.DB.Table("zentao_user_automation").Count(&autoRows).Error
	if userRows > 0 && autoRows > 0 {
		return
	}
	ownerID := int64(0)
	if legacyAutomation > 0 {
		var payload string
		if err := h.repo.DB.Raw("SELECT COALESCE(payload, '') FROM zentao_automation WHERE id = 1").Row().Scan(&payload); err == nil {
			var cfg struct {
				OwnerUserID int64 `json:"ownerUserId"`
			}
			if json.Unmarshal([]byte(payload), &cfg) == nil && cfg.OwnerUserID > 0 {
				if _, ok := h.repo.User(cfg.OwnerUserID); ok {
					ownerID = cfg.OwnerUserID
				}
			}
		}
	}
	if ownerID == 0 {
		for _, u := range h.repo.Users() {
			if u.PlatformRole == domain.PlatformRoleAdmin {
				ownerID = u.ID
				break
			}
		}
	}
	if ownerID == 0 {
		return
	}
	if legacySettings > 0 && userRows == 0 {
		_ = h.repo.DB.Exec(
			`INSERT INTO zentao_user_settings (user_id, base_url, account, password, product_id, updated_at)
			 SELECT ?, base_url, account, password, product_id, updated_at FROM zentao_settings WHERE id = 1`,
			ownerID,
		).Error
	}
	if legacyAutomation > 0 && autoRows == 0 {
		_ = h.repo.DB.Exec(
			`INSERT INTO zentao_user_automation (user_id, payload, updated_at)
			 SELECT ?, payload, updated_at FROM zentao_automation WHERE id = 1`,
			ownerID,
		).Error
	}
}

func zentaoAIDescriptionScope(settings zentaoSettings) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(settings.BaseURL)), "/")
}

func (h *zentaoHandlers) loadBugAIDescriptions(settings zentaoSettings, bugs []zentaoBug) []zentaoBug {
	if len(bugs) == 0 || h.repo == nil || h.repo.DB == nil {
		return bugs
	}
	if err := h.table(); err != nil {
		return bugs
	}
	scope := zentaoAIDescriptionScope(settings)
	if scope == "" {
		return bugs
	}
	ids := make([]string, 0, len(bugs))
	for _, bug := range bugs {
		if id := strings.TrimSpace(bug.ID); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return bugs
	}
	notes := map[string]string{}
	query := h.repo.DB.Table("zentao_bug_ai_notes").
		Select("bug_id, COALESCE(ai_description, '')").
		Where("base_url = ? AND bug_id IN ?", scope, ids)
	if settings.OwnerUserID > 0 {
		query = h.repo.DB.Table("zentao_user_bug_ai_notes").
			Select("bug_id, COALESCE(ai_description, '')").
			Where("user_id = ? AND base_url = ? AND bug_id IN ?", settings.OwnerUserID, scope, ids)
	}
	rows, err := query.Rows()
	if err == nil && rows != nil {
		for rows.Next() {
			var id, note string
			if rows.Scan(&id, &note) == nil && strings.TrimSpace(id) != "" {
				notes[id] = note
			}
		}
		_ = rows.Close()
	}
	for i := range bugs {
		if note, ok := notes[strings.TrimSpace(bugs[i].ID)]; ok {
			bugs[i].AIDescription = note
		}
	}
	return bugs
}

func (h *zentaoHandlers) loadBugAIDescription(settings zentaoSettings, bugID string) string {
	bugs := h.loadBugAIDescriptions(settings, []zentaoBug{{ID: strings.TrimSpace(bugID)}})
	if len(bugs) == 0 {
		return ""
	}
	return bugs[0].AIDescription
}

func (h *zentaoHandlers) saveBugAIDescription(settings zentaoSettings, bugID, note, operator string) error {
	if h.repo == nil || h.repo.DB == nil {
		return fmt.Errorf("存储未初始化")
	}
	if err := h.table(); err != nil {
		return err
	}
	scope := zentaoAIDescriptionScope(settings)
	bugID = strings.TrimSpace(bugID)
	if scope == "" || bugID == "" {
		return fmt.Errorf("禅道配置或 Bug 编号无效")
	}
	note = strings.TrimSpace(note)
	if settings.OwnerUserID > 0 {
		if note == "" {
			return h.repo.DB.Exec(
				"DELETE FROM zentao_user_bug_ai_notes WHERE user_id = ? AND base_url = ? AND bug_id = ?",
				settings.OwnerUserID, scope, bugID,
			).Error
		}
		return h.repo.DB.Exec(
			`REPLACE INTO zentao_user_bug_ai_notes (user_id, base_url, bug_id, ai_description, updated_by, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			settings.OwnerUserID, scope, bugID, note, strings.TrimSpace(operator), time.Now().UTC(),
		).Error
	}
	if note == "" {
		return h.repo.DB.Exec(
			"DELETE FROM zentao_bug_ai_notes WHERE base_url = ? AND bug_id = ?",
			scope, bugID,
		).Error
	}
	return h.repo.DB.Exec(
		`REPLACE INTO zentao_bug_ai_notes (base_url, bug_id, ai_description, updated_by, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		scope, bugID, note, strings.TrimSpace(operator), time.Now().UTC(),
	).Error
}

func (h *zentaoHandlers) saveBugAIDescriptionHandler(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !h.requireZentaoBugOperator(c) {
		return
	}
	settings := h.loadSettingsForRequest(c)
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未配置禅道连接"})
		return
	}
	bugID := strings.TrimSpace(c.Param("id"))
	if bugID == "" || len(bugID) > 64 || strings.ContainsAny(bugID, "/\\\x00") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Bug 编号格式不正确"})
		return
	}
	var body struct {
		AIDescription string `json:"aiDescription"`
	}
	if !decodeLimit(c, &body, 64<<10) {
		return
	}
	note := strings.TrimSpace(body.AIDescription)
	if len([]rune(note)) > 20000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "AI 描述不能超过 20000 个字符"})
		return
	}
	if err := h.saveBugAIDescription(settings, bugID, note, h.zentaoOperator(c)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存 AI 描述失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":            true,
		"bugId":         bugID,
		"aiDescription": note,
	})
}

func (h *zentaoHandlers) loadSettings() zentaoSettings {
	settings := zentaoSettings{
		BaseURL:   strings.TrimSpace(os.Getenv("ZENTAO_BASE_URL")),
		Account:   strings.TrimSpace(os.Getenv("ZENTAO_ACCOUNT")),
		Password:  os.Getenv("ZENTAO_PASSWORD"),
		ProductID: strings.TrimSpace(os.Getenv("ZENTAO_PRODUCT_ID")),
	}
	if h.repo != nil && h.repo.DB != nil {
		if err := h.table(); err == nil {
			var stored zentaoSettings
			row := h.repo.DB.Raw(
				"SELECT base_url, account, password, product_id FROM zentao_settings WHERE id = 1",
			).Row()
			if err := row.Scan(&stored.BaseURL, &stored.Account, &stored.Password, &stored.ProductID); err == nil && (stored.BaseURL != "" || stored.Account != "" || stored.Password != "") {
				return stored
			}
		}
	}
	return settings
}

// loadSettingsForUser returns the authenticated user's own ZenTao connection.
// Legacy/environment settings are only used when authentication is disabled
// (single-operator mode), never shared with other signed-in accounts.
func (h *zentaoHandlers) loadSettingsForUser(userID int64) zentaoSettings {
	if !authRequired() {
		return h.loadSettings()
	}
	settings := zentaoSettings{OwnerUserID: userID}
	if userID <= 0 || h.repo == nil || h.repo.DB == nil {
		return settings
	}
	if err := h.table(); err != nil {
		return settings
	}
	var stored zentaoSettings
	row := h.repo.DB.Raw(
		"SELECT base_url, account, password, product_id FROM zentao_user_settings WHERE user_id = ?", userID,
	).Row()
	if err := row.Scan(&stored.BaseURL, &stored.Account, &stored.Password, &stored.ProductID); err == nil {
		stored.OwnerUserID = userID
		return stored
	}
	return settings
}

func (h *zentaoHandlers) loadSettingsForRequest(c *gin.Context) zentaoSettings {
	if !authRequired() {
		return h.loadSettings()
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok || user == nil || user.ID <= 0 {
		return zentaoSettings{}
	}
	return h.loadSettingsForUser(user.ID)
}

func (h *zentaoHandlers) saveUserSettings(userID int64, settings zentaoSettings) error {
	if err := h.table(); err != nil {
		return err
	}
	return h.repo.DB.Exec(
		`REPLACE INTO zentao_user_settings (user_id, base_url, account, password, product_id, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		userID, settings.BaseURL, settings.Account, settings.Password, settings.ProductID, time.Now().UTC(),
	).Error
}

func maskZTSecret(value string) string {
	if value == "" {
		return ""
	}
	if len(value) <= 4 {
		return strings.Repeat("*", len(value))
	}
	return "********" + value[len(value)-4:]
}

func (h *zentaoHandlers) settingsView(settings zentaoSettings, source string) zentaoSettingsView {
	return zentaoSettingsView{
		BaseURL:        settings.BaseURL,
		Account:        settings.Account,
		ProductID:      settings.ProductID,
		HasPassword:    settings.Password != "",
		PasswordMasked: maskZTSecret(settings.Password),
		Configured:     settings.BaseURL != "" && settings.Account != "" && settings.Password != "",
		Source:         source,
	}
}

func (h *zentaoHandlers) settings(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	settings := h.loadSettingsForRequest(c)
	source := "personal"
	if !authRequired() {
		source = "workspace"
		if envOnly := os.Getenv("ZENTAO_BASE_URL") != "" && h.repo.DB == nil; envOnly {
			source = "env"
		}
	}
	c.JSON(http.StatusOK, h.settingsView(settings, source))
}

func (h *zentaoHandlers) requireZentaoAdmin(c *gin.Context) bool {
	if !authRequired() || h.isPlatformAdmin(c.Request) {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "只有平台管理员可以修改禅道连接配置"})
	return false
}

func (h *zentaoHandlers) saveSettings(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !authRequired() && !h.requireZentaoAdmin(c) {
		return
	}
	var body struct {
		BaseURL       string `json:"baseUrl"`
		Account       string `json:"account"`
		Password      string `json:"password"`
		ClearPassword bool   `json:"clearPassword"`
		ProductID     string `json:"productId"`
	}
	if !decode(c, &body) {
		return
	}
	baseURL := strings.TrimRight(strings.TrimSpace(body.BaseURL), "/")
	if baseURL != "" && !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "禅道地址必须以 http:// 或 https:// 开头"})
		return
	}
	existing := h.loadSettingsForRequest(c)
	password := existing.Password
	if body.ClearPassword {
		password = ""
	} else if strings.TrimSpace(body.Password) != "" {
		password = strings.TrimSpace(body.Password)
	}
	saved := zentaoSettings{BaseURL: baseURL, Account: strings.TrimSpace(body.Account), Password: password, ProductID: strings.TrimSpace(body.ProductID)}
	source := "workspace"
	if authRequired() {
		user, ok := h.requestUser(c.Request, true)
		if !ok || user == nil || user.ID <= 0 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
			return
		}
		saved.OwnerUserID = user.ID
		source = "personal"
		if err := h.saveUserSettings(user.ID, saved); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "保存禅道配置失败：" + err.Error()})
			return
		}
	} else {
		if err := h.table(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "保存禅道配置失败：" + err.Error()})
			return
		}
		if err := h.repo.DB.Exec(
			`INSERT INTO zentao_settings (id, base_url, account, password, product_id, updated_at)
			 VALUES (1, ?, ?, ?, ?, UTC_TIMESTAMP())
			 ON DUPLICATE KEY UPDATE base_url = VALUES(base_url), account = VALUES(account),
			 password = VALUES(password), product_id = VALUES(product_id), updated_at = UTC_TIMESTAMP()`,
			baseURL, strings.TrimSpace(body.Account), password, strings.TrimSpace(body.ProductID),
		).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "保存禅道配置失败：" + err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, h.settingsView(saved, source))
}

type zentaoClient struct {
	baseURL  string
	account  string
	password string
	token    string
	http     *http.Client
}

func newZentaoClient(settings zentaoSettings, client *http.Client) *zentaoClient {
	return &zentaoClient{
		baseURL:  strings.TrimRight(settings.BaseURL, "/"),
		account:  settings.Account,
		password: settings.Password,
		http:     client,
	}
}

func zentaoErrorText(body []byte) string {
	var payload map[string]any
	if json.Unmarshal(body, &payload) == nil {
		for _, key := range []string{"error", "message", "msg"} {
			if value, ok := payload[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	if len(body) > 300 {
		body = body[:300]
	}
	return strings.TrimSpace(string(body))
}

func (c *zentaoClient) login() error {
	payload, _ := json.Marshal(map[string]string{"account": c.account, "password": c.password})
	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/api.php/v1/tokens", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接禅道：%w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("禅道登录失败（%d）：%s", resp.StatusCode, zentaoErrorText(body))
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return fmt.Errorf("禅道登录返回的不是 JSON")
	}
	token, _ := decoded["token"].(string)
	if token == "" {
		if data, ok := decoded["data"].(map[string]any); ok {
			token, _ = data["token"].(string)
		}
	}
	if token == "" {
		return fmt.Errorf("禅道登录成功但响应中没有 token")
	}
	c.token = token
	return nil
}

func (c *zentaoClient) getJSON(path string, query url.Values) (any, error) {
	if c.token == "" {
		if err := c.login(); err != nil {
			return nil, err
		}
	}
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	doGet := func() (*http.Response, []byte, error) {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Token", c.token)
		req.Header.Set("Accept", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, nil, fmt.Errorf("无法连接禅道：%w", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return resp, body, nil
	}
	resp, body, err := doGet()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		if err := c.login(); err != nil {
			return nil, err
		}
		resp, body, err = doGet()
		if err != nil {
			return nil, err
		}
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("禅道接口返回错误（%d）：%s", resp.StatusCode, zentaoErrorText(body))
	}
	var decoded any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("禅道接口返回的不是 JSON")
	}
	return decoded, nil
}

func zentaoExtractList(payload any, keys ...string) []map[string]any {
	switch value := payload.(type) {
	case []any:
		out := make([]map[string]any, 0, len(value))
		for _, item := range value {
			if obj, ok := item.(map[string]any); ok {
				out = append(out, obj)
			}
		}
		return out
	case map[string]any:
		for _, key := range keys {
			if nested, ok := value[key]; ok {
				if list := zentaoExtractList(nested, keys...); list != nil {
					return list
				}
			}
		}
		if data, ok := value["data"]; ok {
			return zentaoExtractList(data, keys...)
		}
	}
	return nil
}

var (
	zentaoBreakTag = regexp.MustCompile(`(?i)<\s*(?:br\s*/?|/p|/div|/li|/tr)\s*>`)
	zentaoAnyTag   = regexp.MustCompile(`<[^>]*>`)
	zentaoSpaces   = regexp.MustCompile(`[ \t\r\f\v]+`)
	zentaoNewlines = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

func cleanZentaoText(raw string) string {
	if raw == "" {
		return ""
	}
	// ZenTao steps/descriptions are usually HTML. Convert block boundaries to
	// newlines, drop tags and decode entities so the UI and AI prompt get
	// readable plain text rather than raw markup.
	text := zentaoBreakTag.ReplaceAllString(raw, "\n")
	text = zentaoAnyTag.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	text = zentaoSpaces.ReplaceAllString(text, " ")
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	text = strings.Join(lines, "\n")
	text = zentaoNewlines.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}

func stringField(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := obj[key]; ok && value != nil {
			switch typed := value.(type) {
			case string:
				if typed != "" {
					return cleanZentaoText(typed)
				}
			case float64:
				return strconv.FormatFloat(typed, 'f', -1, 64)
			case map[string]any:
				// ZenTao returns user references as {account, realname, id}.
				// Prefer account so "assigned to me" can match settings.account.
				candidate := stringField(typed, "account", "realname", "name", "username", "id")
				if candidate != "" {
					return candidate
				}
			case []any:
				continue
			default:
				text := strings.TrimSpace(fmt.Sprint(typed))
				if text != "" && text != "<nil>" {
					return cleanZentaoText(text)
				}
			}
		}
	}
	return ""
}

func (c *zentaoClient) listProducts() ([]zentaoProduct, error) {
	payload, err := c.getJSON("/api.php/v1/products", url.Values{"limit": {"100"}})
	if err != nil {
		return nil, err
	}
	raw := zentaoExtractList(payload, "products")
	out := make([]zentaoProduct, 0, len(raw))
	for _, item := range raw {
		id := stringField(item, "id", "productID", "product_id")
		name := stringField(item, "name", "productName")
		if name == "" {
			name = "产品 " + id
		}
		out = append(out, zentaoProduct{ID: id, Name: name})
	}
	return out, nil
}

func zentaoNestedUserDisplay(item map[string]any, key string) string {
	raw, ok := item[key]
	if !ok || raw == nil {
		return ""
	}
	if nested, ok := raw.(map[string]any); ok {
		return stringField(nested, "realname", "account", "name")
	}
	return ""
}

func zentaoActionList(item map[string]any) []zentaoAction {
	raw, ok := item["actions"]
	if !ok || raw == nil {
		return nil
	}
	var entries []map[string]any
	switch typed := raw.(type) {
	case []any:
		for _, entry := range typed {
			if obj, ok := entry.(map[string]any); ok {
				entries = append(entries, obj)
			}
		}
	case map[string]any:
		for _, entry := range typed {
			if obj, ok := entry.(map[string]any); ok {
				entries = append(entries, obj)
			}
		}
	}
	if len(entries) == 0 {
		return nil
	}
	out := make([]zentaoAction, 0, len(entries))
	for _, entry := range entries {
		action := zentaoAction{
			ID:      stringField(entry, "id"),
			Action:  stringField(entry, "action"),
			Actor:   stringField(entry, "actor"),
			Date:    stringField(entry, "date"),
			Comment: stringField(entry, "comment"),
		}
		if action.ID == "" && action.Action == "" && action.Comment == "" {
			continue
		}
		out = append(out, action)
	}
	return out
}

func zentaoFileList(item map[string]any) []zentaoFile {
	raw, ok := item["files"]
	if !ok || raw == nil {
		return nil
	}
	var entries []map[string]any
	switch typed := raw.(type) {
	case []any:
		for _, entry := range typed {
			if obj, ok := entry.(map[string]any); ok {
				entries = append(entries, obj)
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if obj, ok := typed[key].(map[string]any); ok {
				entries = append(entries, obj)
			}
		}
	}
	if len(entries) == 0 {
		return nil
	}
	out := make([]zentaoFile, 0, len(entries))
	for _, entry := range entries {
		file := zentaoFile{
			ID:        stringField(entry, "id"),
			Title:     stringField(entry, "title", "name"),
			Extension: stringField(entry, "extension"),
			Size:      stringField(entry, "size"),
			AddedBy:   stringField(entry, "addedBy"),
			AddedDate: stringField(entry, "addedDate"),
		}
		if file.ID == "" && file.Title == "" {
			continue
		}
		out = append(out, file)
	}
	return out
}

func zentaoListDisplay(value any) string {
	switch typed := value.(type) {
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if obj, ok := item.(map[string]any); ok {
				if text := stringField(obj, "title", "name", "id"); text != "" {
					parts = append(parts, text)
				}
				continue
			}
			if text := strings.TrimSpace(fmt.Sprint(item)); text != "" && text != "<nil>" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "、")
	case string:
		return cleanZentaoText(typed)
	}
	return ""
}

func (c *zentaoClient) normalizeBug(item map[string]any) zentaoBug {
	id := stringField(item, "id", "bugID", "bug_id")
	// Detail responses may wrap the bug object under "bug" or "data".
	if id == "" {
		for _, key := range []string{"bug", "data"} {
			if nested, ok := item[key].(map[string]any); ok {
				return c.normalizeBug(nested)
			}
		}
	}
	description := stringField(item, "steps", "description", "comment", "title")
	if strings.TrimSpace(description) == "" {
		description = stringField(item, "title")
	}
	bug := zentaoBug{
		ID:             id,
		Title:          stringField(item, "title"),
		Severity:       stringField(item, "severity"),
		Priority:       stringField(item, "pri", "priority"),
		Status:         stringField(item, "status"),
		Description:    description,
		ProductID:      stringField(item, "product", "productID", "product_id"),
		ProductName:    stringField(item, "productName"),
		Module:         stringField(item, "module"),
		ModuleTitle:    stringField(item, "moduleTitle"),
		AssignedTo:     stringField(item, "assignedTo", "assigned_to"),
		AssignedToName: zentaoNestedUserDisplay(item, "assignedTo"),
		OpenedBy:       stringField(item, "openedBy", "opened_by"),
		OpenedDate:     stringField(item, "openedDate", "opened_date"),
		Type:           stringField(item, "type"),
		Confirmed:      stringField(item, "confirmed"),
		OpenedBuild:    zentaoListDisplay(item["openedBuild"]),
		Resolution:     stringField(item, "resolution"),
		ResolvedBy:     stringField(item, "resolvedBy"),
		ResolvedDate:   stringField(item, "resolvedDate"),
		ResolvedBuild:  stringField(item, "resolvedBuild"),
		ClosedBy:       stringField(item, "closedBy"),
		ClosedDate:     stringField(item, "closedDate"),
		ActivatedCount: stringField(item, "activatedCount"),
		LastEditedBy:   stringField(item, "lastEditedBy"),
		LastEditedDate: stringField(item, "lastEditedDate"),
		Actions:        zentaoActionList(item),
		Files:          zentaoFileList(item),
	}
	if bug.Title == "" {
		bug.Title = "Bug #" + id
	}
	if id != "" {
		bug.URL = c.baseURL + "/bug-view-" + id + ".html"
	}
	return bug
}

func zentaoBugMatchesStatus(status, filter string) bool {
	status = strings.ToLower(strings.TrimSpace(status))
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter == "" || filter == "all" {
		return true
	}
	if filter == "active" {
		return status == "active" || status == "confirmed"
	}
	return status == filter
}

// listBugs maps platform status filters onto ZenTao's browse types. ZenTao's
// v1 list endpoint passes `status` straight to bug browse(), which expects
// browse types such as all/unresolved/unclosed rather than raw status codes;
// sending "active" there returns zero rows. Filter the returned rows by their
// normalized status so callers still get exact active/resolved/closed lists.
func (c *zentaoClient) listBugs(productID, status string, page, limit int) ([]zentaoBug, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	upstreamLimit := limit
	filterStatus := ""
	upstreamStatus := "all"
	switch status {
	case "", "all":
	case "active":
		upstreamStatus = "unresolved"
		filterStatus = "active"
	case "resolved":
		upstreamStatus = "unclosed"
		filterStatus = "resolved"
		if upstreamLimit < 400 {
			upstreamLimit = 400
		}
	case "closed":
		// Closed bugs live outside unclosed; scan a wider recent window.
		filterStatus = "closed"
		if upstreamLimit < 500 {
			upstreamLimit = 500
		}
	default:
		filterStatus = status
		if upstreamLimit < 500 {
			upstreamLimit = 500
		}
	}
	query := url.Values{
		"page":   {strconv.Itoa(page)},
		"limit":  {strconv.Itoa(upstreamLimit)},
		"status": {upstreamStatus},
	}
	payload, err := c.getJSON("/api.php/v1/products/"+url.PathEscape(productID)+"/bugs", query)
	if err != nil {
		return nil, err
	}
	raw := zentaoExtractList(payload, "bugs")
	out := make([]zentaoBug, 0, len(raw))
	for _, item := range raw {
		bug := c.normalizeBug(item)
		if filterStatus != "" && !zentaoBugMatchesStatus(bug.Status, filterStatus) {
			continue
		}
		out = append(out, bug)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (c *zentaoClient) getBug(bugID string) (zentaoBug, error) {
	payload, err := c.getJSON("/api.php/v1/bugs/"+url.PathEscape(bugID), nil)
	if err != nil {
		return zentaoBug{}, err
	}
	if obj, ok := payload.(map[string]any); ok {
		return c.normalizeBug(obj), nil
	}
	return zentaoBug{}, fmt.Errorf("禅道 Bug 详情返回格式异常")
}

func (c *zentaoClient) listUsers() ([]zentaoUser, error) {
	payload, err := c.getJSON("/api.php/v1/users", url.Values{"page": {"1"}, "limit": {"200"}})
	if err != nil {
		return nil, err
	}
	raw := zentaoExtractList(payload, "users")
	out := make([]zentaoUser, 0, len(raw))
	for _, item := range raw {
		account := stringField(item, "account")
		if account == "" {
			continue
		}
		out = append(out, zentaoUser{
			ID:       stringField(item, "id"),
			Account:  account,
			Realname: stringField(item, "realname"),
			Role:     stringField(item, "role"),
		})
	}
	return out, nil
}

func zentaoProductExists(products []zentaoProduct, id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	for _, product := range products {
		if strings.TrimSpace(product.ID) == id {
			return true
		}
	}
	return false
}

func (h *zentaoHandlers) chooseDefaultProduct(settings zentaoSettings, products []zentaoProduct) string {
	if zentaoProductExists(products, settings.ProductID) {
		return strings.TrimSpace(settings.ProductID)
	}
	cfg := h.loadAutomation()
	if settings.OwnerUserID > 0 {
		cfg = h.loadAutomationForUser(settings.OwnerUserID)
	}
	if zentaoProductExists(products, cfg.ProductID) {
		return strings.TrimSpace(cfg.ProductID)
	}
	if len(products) > 0 {
		return strings.TrimSpace(products[0].ID)
	}
	return ""
}

func (h *zentaoHandlers) saveDefaultProductID(productID string) {
	productID = strings.TrimSpace(productID)
	if productID == "" || h.repo == nil || h.repo.DB == nil {
		return
	}
	if err := h.table(); err != nil {
		return
	}
	// Only update an existing stored configuration row. Environment-only
	// configuration remains read-only.
	_ = h.repo.DB.Exec(
		"UPDATE zentao_settings SET product_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = 1",
		productID,
	).Error
}

func (h *zentaoHandlers) saveDefaultProductIDForRequest(c *gin.Context, productID string) {
	productID = strings.TrimSpace(productID)
	if productID == "" {
		return
	}
	if !authRequired() {
		h.saveDefaultProductID(productID)
		return
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok || user == nil || user.ID <= 0 {
		return
	}
	if err := h.table(); err != nil {
		return
	}
	_ = h.repo.DB.Exec(
		"UPDATE zentao_user_settings SET product_id = ?, updated_at = ? WHERE user_id = ?",
		productID, time.Now().UTC(), user.ID,
	).Error
}

func (h *zentaoHandlers) saveDefaultProduct(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	if !h.requireZentaoBugOperator(c) {
		return
	}
	var body struct {
		ProductID string `json:"productId"`
	}
	if !decodeLimit(c, &body, 16<<10) {
		return
	}
	productID := strings.TrimSpace(body.ProductID)
	if productID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择有效的禅道产品"})
		return
	}
	settings := h.loadSettingsForRequest(c)
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未配置禅道连接"})
		return
	}
	client := newZentaoClient(settings, h.httpClient())
	products, err := client.listProducts()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !zentaoProductExists(products, productID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "所选禅道产品不存在或当前账号无权访问"})
		return
	}
	h.saveDefaultProductIDForRequest(c, productID)
	settings.ProductID = productID
	c.JSON(http.StatusOK, h.settingsView(settings, "workspace"))
}

func (h *zentaoHandlers) test(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	settings := h.loadSettingsForRequest(c)
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		c.JSON(http.StatusOK, gin.H{"ok": false, "message": "未配置禅道地址、账号或密码"})
		return
	}
	client := newZentaoClient(settings, h.httpClient())
	products, err := client.listProducts()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"ok": false, "message": err.Error()})
		return
	}
	if settings.ProductID != "" {
		bugs, err := client.listBugs(settings.ProductID, "", 1, 1)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"ok": false, "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "message": fmt.Sprintf("连接成功，产品 %s 可读取到 %d 条 Bug", settings.ProductID, len(bugs))})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "message": fmt.Sprintf("连接成功，可访问 %d 个产品", len(products))})
}

func (h *zentaoHandlers) products(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	settings := h.loadSettingsForRequest(c)
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未配置禅道连接"})
		return
	}
	client := newZentaoClient(settings, h.httpClient())
	products, err := client.listProducts()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if chosen := h.chooseDefaultProduct(settings, products); chosen != "" && chosen != strings.TrimSpace(settings.ProductID) {
		h.saveDefaultProductIDForRequest(c, chosen)
	}
	c.JSON(http.StatusOK, products)
}

func (h *zentaoHandlers) bugs(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	settings := h.loadSettingsForRequest(c)
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未配置禅道连接"})
		return
	}
	productID := strings.TrimSpace(c.Query("productId"))
	if productID == "" {
		productID = strings.TrimSpace(settings.ProductID)
	}
	client := newZentaoClient(settings, h.httpClient())
	if productID == "" {
		if products, perr := client.listProducts(); perr == nil {
			productID = h.chooseDefaultProduct(settings, products)
			if productID != "" && productID != strings.TrimSpace(settings.ProductID) {
				h.saveDefaultProductIDForRequest(c, productID)
			}
		}
	}
	if productID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请先选择禅道产品或在配置中填写默认产品 ID"})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if limit < 1 || limit > 200 {
		limit = 100
	}
	bugs, err := client.listBugs(productID, c.Query("status"), page, limit)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	bugs = h.loadBugAIDescriptions(settings, bugs)
	c.JSON(http.StatusOK, gin.H{"items": bugs, "page": page, "limit": limit, "hasMore": len(bugs) >= limit})
}

func (h *zentaoHandlers) bug(c *gin.Context) {
	if !h.requireLogin(c) {
		return
	}
	settings := h.loadSettingsForRequest(c)
	if settings.BaseURL == "" || settings.Account == "" || settings.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未配置禅道连接"})
		return
	}
	bugID := strings.TrimSpace(c.Param("id"))
	if bugID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 Bug 编号"})
		return
	}
	client := newZentaoClient(settings, h.httpClient())
	bug, err := client.getBug(bugID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	bug.AIDescription = h.loadBugAIDescription(settings, bug.ID)
	c.JSON(http.StatusOK, bug)
}
