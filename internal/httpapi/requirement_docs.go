package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/locale"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

type requirementDoc struct {
	ID                string    `json:"id"`
	ProjectID         string    `json:"projectId"`
	CategoryPath      string    `json:"categoryPath"`
	Title             string    `json:"title"`
	Status            string    `json:"status"` // draft, published, archived
	Version           int       `json:"version"`
	Content           string    `json:"content"`
	ChangeNote        string    `json:"changeNote,omitempty"`
	Tags              []string  `json:"tags,omitempty"`
	CreatedBy         int64     `json:"createdBy,omitempty"`
	UpdatedBy         int64     `json:"updatedBy,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
	SortOrder         int       `json:"sortOrder,omitempty"`
	Dirty             bool      `json:"dirty,omitempty"`
	PublishedVersions []int     `json:"publishedVersions,omitempty"`
}

type requirementDocVersion struct {
	ID          string    `json:"id"`
	DocID       string    `json:"docId"`
	Version     int       `json:"version"`
	Content     string    `json:"content"`
	ChangeNote  string    `json:"changeNote,omitempty"`
	ContentHash string    `json:"contentHash"`
	CreatedBy   int64     `json:"createdBy,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

type requirementIterationItem struct {
	DocID        string `json:"docId"`
	DocTitle     string `json:"docTitle,omitempty"`
	CategoryPath string `json:"categoryPath,omitempty"`
	Version      int    `json:"version"`
}

type requirementIteration struct {
	ID         string                     `json:"id"`
	ProjectID  string                     `json:"projectId"`
	Name       string                     `json:"name"`
	Period     string                     `json:"period,omitempty"`
	Status     string                     `json:"status"` // active, archived
	Items      []requirementIterationItem `json:"items"`
	ScopeNotes string                     `json:"scopeNotes,omitempty"`
	Acceptance string                     `json:"acceptance,omitempty"`
	CreatedBy  int64                      `json:"createdBy,omitempty"`
	UpdatedBy  int64                      `json:"updatedBy,omitempty"`
	CreatedAt  time.Time                  `json:"createdAt"`
	UpdatedAt  time.Time                  `json:"updatedAt"`
}

type requirementDocRow struct {
	ID        string `gorm:"column:id"`
	ProjectID string `gorm:"column:project_id"`
	Payload   string `gorm:"column:payload"`
}

type requirementVersionRow struct {
	ID      string `gorm:"column:id"`
	DocID   string `gorm:"column:doc_id"`
	Version int    `gorm:"column:version"`
	Payload string `gorm:"column:payload"`
}

type requirementIterationRow struct {
	ID        string `gorm:"column:id"`
	ProjectID string `gorm:"column:project_id"`
	Payload   string `gorm:"column:payload"`
}

// requirementCategory is an explicit folder path in the requirement document
// tree. Docs keep their categoryPath string; folders can also exist empty and
// renaming/deleting updates the path prefix across docs and subfolders.
type requirementCategory struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Path      string    `json:"path"`
	SortOrder int       `json:"sortOrder,omitempty"`
	CreatedBy int64     `json:"createdBy,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type requirementCategoryRow struct {
	ID        string `gorm:"column:id"`
	ProjectID string `gorm:"column:project_id"`
	Payload   string `gorm:"column:payload"`
}

type requirementDocImage struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	DocID     string    `json:"docId,omitempty"`
	Name      string    `json:"name"`
	MediaType string    `json:"mediaType"`
	Size      int64     `json:"size"`
	URL       string    `json:"url"`
	Markdown  string    `json:"markdown"`
	CreatedBy int64     `json:"createdBy,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type requirementDocImageRecord struct {
	ID        string    `gorm:"column:id"`
	ProjectID string    `gorm:"column:project_id"`
	DocID     string    `gorm:"column:doc_id"`
	Name      string    `gorm:"column:name"`
	MediaType string    `gorm:"column:media_type"`
	Data      []byte    `gorm:"column:data"`
	CreatedBy int64     `gorm:"column:created_by"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

const requirementDocImageLimit = 10 << 20

type requirementHandlers struct{ *deps }

func ensureRequirementTables(st *repo.Store) error {
	if st == nil || st.DB == nil {
		return fmt.Errorf("存储未初始化")
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS requirement_docs (
			id VARCHAR(64) PRIMARY KEY,
			project_id VARCHAR(64) NOT NULL DEFAULT '',
			updated_at DATETIME NULL,
			payload LONGTEXT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS requirement_doc_versions (
			id VARCHAR(64) PRIMARY KEY,
			doc_id VARCHAR(64) NOT NULL DEFAULT '',
			version INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NULL,
			payload LONGTEXT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS requirement_iterations (
			id VARCHAR(64) PRIMARY KEY,
			project_id VARCHAR(64) NOT NULL DEFAULT '',
			updated_at DATETIME NULL,
			payload LONGTEXT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS requirement_doc_categories (
			id VARCHAR(64) PRIMARY KEY,
			project_id VARCHAR(64) NOT NULL DEFAULT '',
			updated_at DATETIME NULL,
			payload LONGTEXT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS requirement_doc_images (
			id VARCHAR(64) PRIMARY KEY,
			project_id VARCHAR(64) NOT NULL DEFAULT '',
			doc_id VARCHAR(64) NOT NULL DEFAULT '',
			name VARCHAR(255) NOT NULL DEFAULT '',
			media_type VARCHAR(128) NOT NULL DEFAULT '',
			data LONGBLOB NULL,
			created_by BIGINT NOT NULL DEFAULT 0,
			created_at DATETIME NULL
		)`,
	}
	for _, statement := range statements {
		if err := st.DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func loadRequirementDocs(st *repo.Store, projectID string) ([]requirementDoc, error) {
	if err := ensureRequirementTables(st); err != nil {
		return nil, err
	}
	var rows []requirementDocRow
	query := st.DB.Table("requirement_docs").Order("updated_at DESC")
	if strings.TrimSpace(projectID) != "" {
		query = query.Where("project_id = ?", strings.TrimSpace(projectID))
	}
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]requirementDoc, 0, len(rows))
	for _, row := range rows {
		var doc requirementDoc
		if json.Unmarshal([]byte(row.Payload), &doc) != nil {
			continue
		}
		doc.Dirty = requirementDocDirty(st, doc)
		if versions, err := loadRequirementVersions(st, doc.ID); err == nil {
			for _, version := range versions {
				doc.PublishedVersions = append(doc.PublishedVersions, version.Version)
			}
		}
		out = append(out, doc)
	}
	return out, nil
}

func requirementDocDirty(st *repo.Store, doc requirementDoc) bool {
	if doc.Version <= 0 {
		return strings.TrimSpace(doc.Content) != ""
	}
	latest, err := loadRequirementVersion(st, doc.ID, doc.Version)
	if err != nil {
		return true
	}
	return strings.TrimSpace(latest.Content) != strings.TrimSpace(doc.Content)
}

func loadRequirementDoc(st *repo.Store, id string) (requirementDoc, bool, error) {
	if err := ensureRequirementTables(st); err != nil {
		return requirementDoc{}, false, err
	}
	var row requirementDocRow
	if err := st.DB.Table("requirement_docs").Where("id = ?", strings.TrimSpace(id)).Take(&row).Error; err != nil {
		return requirementDoc{}, false, nil
	}
	var doc requirementDoc
	if err := json.Unmarshal([]byte(row.Payload), &doc); err != nil {
		return requirementDoc{}, false, err
	}
	doc.Dirty = requirementDocDirty(st, doc)
	return doc, true, nil
}

func saveRequirementDoc(st *repo.Store, doc requirementDoc) error {
	if err := ensureRequirementTables(st); err != nil {
		return err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return st.DB.Exec(
		`REPLACE INTO requirement_docs (id, project_id, updated_at, payload) VALUES (?, ?, ?, ?)`,
		doc.ID, doc.ProjectID, doc.UpdatedAt.UTC(), string(raw),
	).Error
}

func normalizeRequirementCategoryPath(raw string) string {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	parts := strings.Split(raw, "/")
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || part == "." || part == ".." {
			continue
		}
		cleaned = append(cleaned, part)
	}
	if len(cleaned) == 0 {
		return "未分类"
	}
	return strings.Join(cleaned, "/")
}

func requirementCategoryParent(path string) string {
	path = strings.Trim(path, "/")
	if idx := strings.LastIndex(path, "/"); idx > 0 {
		return path[:idx]
	}
	return ""
}

func requirementCategoryLeaf(path string) string {
	path = strings.Trim(path, "/")
	if idx := strings.LastIndex(path, "/"); idx >= 0 {
		return path[idx+1:]
	}
	return path
}

func validateRequirementCategoryName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("请输入分类名称")
	}
	if strings.ContainsAny(name, "/\\") {
		return "", fmt.Errorf("分类名称不能包含 / 或 \\")
	}
	if name == "." || name == ".." {
		return "", fmt.Errorf("分类名称无效")
	}
	if len([]rune(name)) > 80 {
		return "", fmt.Errorf("分类名称不能超过 80 个字符")
	}
	return name, nil
}

func requirementCategoryPathUnder(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func loadRequirementCategories(st *repo.Store, projectID string) ([]requirementCategory, error) {
	if err := ensureRequirementTables(st); err != nil {
		return nil, err
	}
	var rows []requirementCategoryRow
	query := st.DB.Table("requirement_doc_categories").Order("updated_at DESC")
	if strings.TrimSpace(projectID) != "" {
		query = query.Where("project_id = ?", strings.TrimSpace(projectID))
	}
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]requirementCategory, 0, len(rows))
	for _, row := range rows {
		var category requirementCategory
		if json.Unmarshal([]byte(row.Payload), &category) == nil {
			normalized := normalizeRequirementCategoryPath(category.Path)
			if normalized != category.Path {
				category.Path = normalized
			}
			out = append(out, category)
		}
	}
	return out, nil
}

func saveRequirementCategory(st *repo.Store, category requirementCategory) error {
	if err := ensureRequirementTables(st); err != nil {
		return err
	}
	raw, err := json.Marshal(category)
	if err != nil {
		return err
	}
	return st.DB.Exec(
		`REPLACE INTO requirement_doc_categories (id, project_id, updated_at, payload) VALUES (?, ?, ?, ?)`,
		category.ID, category.ProjectID, category.UpdatedAt.UTC(), string(raw),
	).Error
}

func loadRequirementDocImage(st *repo.Store, id string) (requirementDocImageRecord, bool, error) {
	if err := ensureRequirementTables(st); err != nil {
		return requirementDocImageRecord{}, false, err
	}
	var row requirementDocImageRecord
	result := st.DB.Table("requirement_doc_images").
		Select("id, project_id, doc_id, name, media_type, data, created_by, created_at").
		Where("id = ?", strings.TrimSpace(id)).Limit(1).Scan(&row)
	if result.Error != nil {
		return requirementDocImageRecord{}, false, result.Error
	}
	if result.RowsAffected == 0 || row.ID == "" {
		return requirementDocImageRecord{}, false, nil
	}
	return row, true, nil
}

func saveRequirementDocImage(st *repo.Store, image requirementDocImageRecord) error {
	if err := ensureRequirementTables(st); err != nil {
		return err
	}
	return st.DB.Exec(
		`REPLACE INTO requirement_doc_images (id, project_id, doc_id, name, media_type, data, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		image.ID, image.ProjectID, image.DocID, image.Name, image.MediaType, image.Data, image.CreatedBy, image.CreatedAt.UTC(),
	).Error
}

func loadRequirementVersions(st *repo.Store, docID string) ([]requirementDocVersion, error) {
	if err := ensureRequirementTables(st); err != nil {
		return nil, err
	}
	var rows []requirementVersionRow
	if err := st.DB.Table("requirement_doc_versions").Where("doc_id = ?", strings.TrimSpace(docID)).Order("version DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]requirementDocVersion, 0, len(rows))
	for _, row := range rows {
		var version requirementDocVersion
		if json.Unmarshal([]byte(row.Payload), &version) == nil {
			out = append(out, version)
		}
	}
	return out, nil
}

func loadRequirementVersion(st *repo.Store, docID string, version int) (requirementDocVersion, error) {
	if err := ensureRequirementTables(st); err != nil {
		return requirementDocVersion{}, err
	}
	var row requirementVersionRow
	if err := st.DB.Table("requirement_doc_versions").Where("doc_id = ? AND version = ?", strings.TrimSpace(docID), version).Take(&row).Error; err != nil {
		return requirementDocVersion{}, fmt.Errorf("需求文档版本不存在")
	}
	var out requirementDocVersion
	if err := json.Unmarshal([]byte(row.Payload), &out); err != nil {
		return requirementDocVersion{}, err
	}
	return out, nil
}

func saveRequirementVersion(st *repo.Store, version requirementDocVersion) error {
	if err := ensureRequirementTables(st); err != nil {
		return err
	}
	raw, err := json.Marshal(version)
	if err != nil {
		return err
	}
	return st.DB.Exec(
		`REPLACE INTO requirement_doc_versions (id, doc_id, version, created_at, payload) VALUES (?, ?, ?, ?, ?)`,
		version.ID, version.DocID, version.Version, version.CreatedAt.UTC(), string(raw),
	).Error
}

func loadRequirementIterations(st *repo.Store, projectID string) ([]requirementIteration, error) {
	if err := ensureRequirementTables(st); err != nil {
		return nil, err
	}
	var rows []requirementIterationRow
	query := st.DB.Table("requirement_iterations").Order("updated_at DESC")
	if strings.TrimSpace(projectID) != "" {
		query = query.Where("project_id = ?", strings.TrimSpace(projectID))
	}
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]requirementIteration, 0, len(rows))
	for _, row := range rows {
		var item requirementIteration
		if json.Unmarshal([]byte(row.Payload), &item) == nil {
			out = append(out, item)
		}
	}
	return out, nil
}

func loadRequirementIteration(st *repo.Store, id string) (requirementIteration, bool, error) {
	if err := ensureRequirementTables(st); err != nil {
		return requirementIteration{}, false, err
	}
	var row requirementIterationRow
	if err := st.DB.Table("requirement_iterations").Where("id = ?", strings.TrimSpace(id)).Take(&row).Error; err != nil {
		return requirementIteration{}, false, nil
	}
	var item requirementIteration
	if err := json.Unmarshal([]byte(row.Payload), &item); err != nil {
		return requirementIteration{}, false, err
	}
	return item, true, nil
}

func saveRequirementIteration(st *repo.Store, iteration requirementIteration) error {
	if err := ensureRequirementTables(st); err != nil {
		return err
	}
	raw, err := json.Marshal(iteration)
	if err != nil {
		return err
	}
	return st.DB.Exec(
		`REPLACE INTO requirement_iterations (id, project_id, updated_at, payload) VALUES (?, ?, ?, ?)`,
		iteration.ID, iteration.ProjectID, iteration.UpdatedAt.UTC(), string(raw),
	).Error
}

func requirementContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func requirementShortHash(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}

func requirementActor(h *requirementHandlers, c *gin.Context) int64 {
	if user, ok := h.requestUser(c.Request, true); ok && user != nil {
		return user.ID
	}
	return 0
}

// Project documents follow project membership. Documents without a project
// belong to their creator and are never readable by other signed-in users.
func (h *requirementHandlers) canReadRequirementDoc(c *gin.Context, projectID string, createdBy int64) bool {
	if strings.TrimSpace(projectID) != "" {
		return h.requireProjectReader(c, projectID)
	}
	if !authRequired() || h.isPlatformAdmin(c.Request) {
		return true
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok || user == nil || user.ID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
		return false
	}
	if createdBy > 0 && createdBy == user.ID {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "无权查看该需求文档"})
	return false
}

func (h *requirementHandlers) canWriteRequirementDoc(c *gin.Context, projectID string, createdBy int64) bool {
	if strings.TrimSpace(projectID) != "" {
		return h.requireProjectWriter(c, projectID)
	}
	if !authRequired() || h.isPlatformAdmin(c.Request) {
		return true
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok || user == nil || user.ID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
		return false
	}
	if createdBy > 0 && createdBy == user.ID {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "无权修改该需求文档"})
	return false
}

func (h *requirementHandlers) docs(c *gin.Context) {
	projectID := strings.TrimSpace(c.Query("projectId"))
	if projectID != "" && !h.requireProjectReader(c, projectID) {
		return
	}
	docs, err := loadRequirementDocs(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取需求文档失败：" + err.Error()})
		return
	}
	if projectID == "" {
		allowed := map[string]bool{}
		for _, project := range h.filterVisibleProjects(c.Request, h.repo.Projects()) {
			allowed[project.ID] = true
		}
		userID := int64(0)
		if user, ok := h.requestUser(c.Request, true); ok && user != nil {
			userID = user.ID
		}
		admin := h.isPlatformAdmin(c.Request)
		visible := make([]requirementDoc, 0, len(docs))
		for _, doc := range docs {
			if strings.TrimSpace(doc.ProjectID) == "" {
				if !authRequired() || admin || (userID > 0 && doc.CreatedBy == userID) {
					visible = append(visible, doc)
				}
				continue
			}
			if allowed[doc.ProjectID] {
				visible = append(visible, doc)
			}
		}
		docs = visible
	}
	c.JSON(http.StatusOK, gin.H{"documents": docs})
}

func (h *requirementHandlers) doc(c *gin.Context) {
	doc, ok, err := loadRequirementDoc(h.repo, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "需求文档不存在"})
		return
	}
	if !h.canReadRequirementDoc(c, doc.ProjectID, doc.CreatedBy) {
		return
	}
	versions, _ := loadRequirementVersions(h.repo, doc.ID)
	c.JSON(http.StatusOK, gin.H{"document": doc, "versions": versions})
}

func (h *requirementHandlers) saveDoc(c *gin.Context) {
	var body requirementDoc
	if !decode(c, &body) {
		return
	}
	body.ID = strings.TrimSpace(body.ID)
	body.ProjectID = strings.TrimSpace(body.ProjectID)
	body.CategoryPath = normalizeRequirementCategoryPath(body.CategoryPath)
	body.Title = strings.TrimSpace(body.Title)
	body.Status = strings.ToLower(strings.TrimSpace(body.Status))
	if body.Title == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写需求文档标题"})
		return
	}
	existing, found, err := loadRequirementDoc(h.repo, body.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if found {
		if existing.ProjectID != "" && body.ProjectID != "" && existing.ProjectID != body.ProjectID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "不能修改需求文档所属项目"})
			return
		}
		if !h.canWriteRequirementDoc(c, existing.ProjectID, existing.CreatedBy) {
			return
		}
		body.ProjectID = existing.ProjectID
		body.CreatedBy = existing.CreatedBy
		body.CreatedAt = existing.CreatedAt
		body.Version = existing.Version
		if strings.TrimSpace(body.ChangeNote) == "" {
			body.ChangeNote = existing.ChangeNote
		}
		if len(body.Tags) == 0 {
			body.Tags = existing.Tags
		}
		if body.SortOrder == 0 {
			body.SortOrder = existing.SortOrder
		}
		contentChanged := strings.TrimSpace(existing.Content) != strings.TrimSpace(body.Content)
		if contentChanged {
			body.Status = "draft"
		} else if body.Status == "" {
			body.Status = existing.Status
		}
	} else {
		if body.ProjectID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请选择项目"})
			return
		}
		if !h.requireProjectWriter(c, body.ProjectID) {
			return
		}
		if body.ID == "" {
			body.ID = fmt.Sprintf("reqdoc-%d", time.Now().UnixNano())
		}
		body.Version = 0
		if body.Status == "" {
			body.Status = "draft"
		}
		body.CreatedAt = time.Now().UTC()
		body.CreatedBy = requirementActor(h, c)
	}
	if body.Status == "" {
		body.Status = "draft"
	}
	body.UpdatedAt = time.Now().UTC()
	body.UpdatedBy = requirementActor(h, c)
	if err := saveRequirementDoc(h.repo, body); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存需求文档失败：" + err.Error()})
		return
	}
	body.Dirty = requirementDocDirty(h.repo, body)
	c.JSON(http.StatusOK, body)
}

// updateDocMeta renames or moves a document without changing its content or
// published version, so metadata edits never create accidental draft versions.
func (h *requirementHandlers) updateDocMeta(c *gin.Context) {
	doc, found, err := loadRequirementDoc(h.repo, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "需求文档不存在"})
		return
	}
	if !h.canWriteRequirementDoc(c, doc.ProjectID, doc.CreatedBy) {
		return
	}
	var body struct {
		Title        *string `json:"title"`
		CategoryPath *string `json:"categoryPath"`
		SortOrder    *int    `json:"sortOrder"`
	}
	if !decode(c, &body) {
		return
	}
	if body.Title != nil {
		title := strings.TrimSpace(*body.Title)
		if title == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请填写需求文档标题"})
			return
		}
		doc.Title = title
	}
	if body.CategoryPath != nil {
		doc.CategoryPath = normalizeRequirementCategoryPath(*body.CategoryPath)
	}
	if body.SortOrder != nil {
		if *body.SortOrder < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "排序值不能为负数"})
			return
		}
		doc.SortOrder = *body.SortOrder
	}
	doc.UpdatedAt = time.Now().UTC()
	doc.UpdatedBy = requirementActor(h, c)
	if err := saveRequirementDoc(h.repo, doc); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存需求文档失败：" + err.Error()})
		return
	}
	doc.Dirty = requirementDocDirty(h.repo, doc)
	c.JSON(http.StatusOK, doc)
}

func (h *requirementHandlers) deleteDoc(c *gin.Context) {
	doc, found, err := loadRequirementDoc(h.repo, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "需求文档不存在"})
		return
	}
	if !h.canWriteRequirementDoc(c, doc.ProjectID, doc.CreatedBy) {
		return
	}
	if iterations, err := loadRequirementIterations(h.repo, doc.ProjectID); err == nil {
		for _, iteration := range iterations {
			for _, item := range iteration.Items {
				if item.DocID == doc.ID {
					c.JSON(http.StatusConflict, gin.H{"error": "该需求文档已被本期需求「" + iteration.Name + "」引用，请先在本期需求中移除后再删除"})
					return
				}
			}
		}
	}
	for _, issue := range h.repo.ProjectIssues(doc.ProjectID) {
		if strings.TrimSpace(issue.RequirementDocID) == doc.ID &&
			!strings.EqualFold(strings.TrimSpace(issue.Status), "cancelled") &&
			!strings.EqualFold(strings.TrimSpace(issue.Status), "closed") {
			c.JSON(http.StatusConflict, gin.H{"error": "该需求文档已被需求「" + issue.Title + "」引用，不能删除"})
			return
		}
	}
	if err := ensureRequirementTables(h.repo); err == nil {
		_ = h.repo.DB.Exec("DELETE FROM requirement_doc_versions WHERE doc_id = ?", doc.ID).Error
		_ = h.repo.DB.Exec("DELETE FROM requirement_doc_images WHERE doc_id = ?", doc.ID).Error
		_ = h.repo.DB.Exec("DELETE FROM requirement_docs WHERE id = ?", doc.ID).Error
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *requirementHandlers) categories(c *gin.Context) {
	projectID := strings.TrimSpace(c.Query("projectId"))
	if projectID != "" && !h.requireProjectReader(c, projectID) {
		return
	}
	items, err := loadRequirementCategories(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取需求分类失败：" + err.Error()})
		return
	}
	if projectID == "" {
		allowed := map[string]bool{}
		for _, project := range h.filterVisibleProjects(c.Request, h.repo.Projects()) {
			allowed[project.ID] = true
		}
		visible := make([]requirementCategory, 0, len(items))
		for _, item := range items {
			if allowed[item.ProjectID] {
				visible = append(visible, item)
			}
		}
		items = visible
	}
	c.JSON(http.StatusOK, gin.H{"categories": items})
}

func (h *requirementHandlers) saveCategory(c *gin.Context) {
	var body struct {
		ProjectID string `json:"projectId"`
		Path      string `json:"path"`
		Parent    string `json:"parentPath"`
		Name      string `json:"name"`
	}
	if !decode(c, &body) {
		return
	}
	projectID := strings.TrimSpace(body.ProjectID)
	if projectID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择项目"})
		return
	}
	if !h.requireProjectWriter(c, projectID) {
		return
	}
	var path string
	if strings.TrimSpace(body.Name) != "" {
		name, err := validateRequirementCategoryName(body.Name)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		parent := ""
		if strings.TrimSpace(body.Parent) != "" {
			parent = normalizeRequirementCategoryPath(body.Parent)
		}
		if parent != "" {
			path = parent + "/" + name
		} else {
			path = name
		}
	} else {
		raw := normalizeRequirementCategoryPath(body.Path)
		parts := strings.Split(raw, "/")
		for _, part := range parts {
			if _, err := validateRequirementCategoryName(part); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
		}
		path = raw
	}
	categories, err := loadRequirementCategories(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, category := range categories {
		if category.Path == path {
			c.JSON(http.StatusOK, category)
			return
		}
	}
	now := time.Now().UTC()
	category := requirementCategory{
		ID:        fmt.Sprintf("reqcat-%d", time.Now().UnixNano()),
		ProjectID: projectID,
		Path:      path,
		CreatedBy: requirementActor(h, c),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := saveRequirementCategory(h.repo, category); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存需求分类失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, category)
}

func (h *requirementHandlers) renameCategory(c *gin.Context) {
	var body struct {
		ProjectID string `json:"projectId"`
		Path      string `json:"path"`
		Name      string `json:"name"`
	}
	if !decode(c, &body) {
		return
	}
	projectID := strings.TrimSpace(body.ProjectID)
	if projectID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择项目"})
		return
	}
	if !h.requireProjectWriter(c, projectID) {
		return
	}
	oldPath := normalizeRequirementCategoryPath(body.Path)
	name, err := validateRequirementCategoryName(body.Name)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	parent := requirementCategoryParent(oldPath)
	newPath := name
	if parent != "" {
		newPath = parent + "/" + name
	}
	if newPath == oldPath {
		c.JSON(http.StatusOK, gin.H{"path": newPath, "updatedDocs": 0, "updatedCategories": 0})
		return
	}
	docs, err := loadRequirementDocs(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	categories, err := loadRequirementCategories(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, doc := range docs {
		if requirementCategoryPathUnder(doc.CategoryPath, oldPath) {
			continue
		}
		if requirementCategoryPathUnder(doc.CategoryPath, newPath) {
			c.JSON(http.StatusConflict, gin.H{"error": "目标分类已存在：" + newPath})
			return
		}
	}
	for _, category := range categories {
		if requirementCategoryPathUnder(category.Path, oldPath) {
			continue
		}
		if requirementCategoryPathUnder(category.Path, newPath) {
			c.JSON(http.StatusConflict, gin.H{"error": "目标分类已存在：" + newPath})
			return
		}
	}
	now := time.Now().UTC()
	actor := requirementActor(h, c)
	movedDocs := 0
	for _, doc := range docs {
		if !requirementCategoryPathUnder(doc.CategoryPath, oldPath) {
			continue
		}
		doc.CategoryPath = newPath + strings.TrimPrefix(doc.CategoryPath, oldPath)
		doc.UpdatedAt = now
		doc.UpdatedBy = actor
		if err := saveRequirementDoc(h.repo, doc); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		movedDocs++
	}
	movedCategories := 0
	for _, category := range categories {
		if !requirementCategoryPathUnder(category.Path, oldPath) {
			continue
		}
		category.Path = newPath + strings.TrimPrefix(category.Path, oldPath)
		category.UpdatedAt = now
		if err := saveRequirementCategory(h.repo, category); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		movedCategories++
	}
	if movedDocs == 0 && movedCategories == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "分类不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"path": newPath, "updatedDocs": movedDocs, "updatedCategories": movedCategories})
}

// updateCategoryMeta moves a category subtree to a new parent and/or updates
// its sibling sort order. Paths of subcategories and documents move with it.
func (h *requirementHandlers) updateCategoryMeta(c *gin.Context) {
	var body struct {
		ProjectID  string  `json:"projectId"`
		Path       string  `json:"path"`
		ParentPath *string `json:"parentPath"`
		SortOrder  *int    `json:"sortOrder"`
	}
	if !decode(c, &body) {
		return
	}
	projectID := strings.TrimSpace(body.ProjectID)
	if projectID == "" || strings.TrimSpace(body.Path) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少项目或分类路径"})
		return
	}
	if !h.requireProjectWriter(c, projectID) {
		return
	}
	oldPath := normalizeRequirementCategoryPath(body.Path)
	parent := requirementCategoryParent(oldPath)
	movingParent := false
	if body.ParentPath != nil {
		movingParent = true
		parent = ""
		if strings.TrimSpace(*body.ParentPath) != "" {
			parent = normalizeRequirementCategoryPath(*body.ParentPath)
		}
	}
	leaf := requirementCategoryLeaf(oldPath)
	newPath := leaf
	if parent != "" {
		newPath = parent + "/" + leaf
	}
	if oldPath == "未分类" && newPath != oldPath {
		c.JSON(http.StatusBadRequest, gin.H{"error": "「未分类」不能移动到其他分类下"})
		return
	}
	moving := movingParent && newPath != oldPath
	if moving && requirementCategoryPathUnder(parent, oldPath) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "不能把分类移动到自身或子分类下"})
		return
	}
	docs, err := loadRequirementDocs(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	categories, err := loadRequirementCategories(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if moving {
		for _, doc := range docs {
			if requirementCategoryPathUnder(doc.CategoryPath, newPath) && !requirementCategoryPathUnder(doc.CategoryPath, oldPath) {
				c.JSON(http.StatusConflict, gin.H{"error": "目标分类已存在：" + newPath})
				return
			}
		}
		for _, category := range categories {
			if requirementCategoryPathUnder(category.Path, newPath) && !requirementCategoryPathUnder(category.Path, oldPath) {
				c.JSON(http.StatusConflict, gin.H{"error": "目标分类已存在：" + newPath})
				return
			}
		}
	}
	now := time.Now().UTC()
	actor := requirementActor(h, c)
	if moving {
		for i := range docs {
			if !requirementCategoryPathUnder(docs[i].CategoryPath, oldPath) {
				continue
			}
			docs[i].CategoryPath = newPath + strings.TrimPrefix(docs[i].CategoryPath, oldPath)
			docs[i].UpdatedAt = now
			docs[i].UpdatedBy = actor
			if err := saveRequirementDoc(h.repo, docs[i]); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
		for i := range categories {
			if !requirementCategoryPathUnder(categories[i].Path, oldPath) {
				continue
			}
			categories[i].Path = newPath + strings.TrimPrefix(categories[i].Path, oldPath)
			categories[i].UpdatedAt = now
			if err := saveRequirementCategory(h.repo, categories[i]); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
	}
	var root *requirementCategory
	for i := range categories {
		if categories[i].Path == newPath {
			root = &categories[i]
			break
		}
	}
	if root == nil {
		root = &requirementCategory{
			ID:        fmt.Sprintf("reqcat-%d", time.Now().UnixNano()),
			ProjectID: projectID,
			Path:      newPath,
			CreatedBy: actor,
			CreatedAt: now,
			UpdatedAt: now,
		}
	}
	if body.SortOrder != nil {
		if *body.SortOrder < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "排序值不能为负数"})
			return
		}
		root.SortOrder = *body.SortOrder
		root.UpdatedAt = now
	}
	if root != nil {
		if err := saveRequirementCategory(h.repo, *root); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "path": newPath, "category": root})
}

func (h *requirementHandlers) deleteCategory(c *gin.Context) {
	projectID := strings.TrimSpace(c.Query("projectId"))
	path := normalizeRequirementCategoryPath(c.Query("path"))
	if projectID == "" || strings.TrimSpace(c.Query("path")) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少项目或分类路径"})
		return
	}
	if !h.requireProjectWriter(c, projectID) {
		return
	}
	docs, err := loadRequirementDocs(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	categories, err := loadRequirementCategories(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	parent := requirementCategoryParent(path)
	target := parent
	if target == "" {
		target = "未分类"
	}
	now := time.Now().UTC()
	actor := requirementActor(h, c)
	movedDocs := 0
	for _, doc := range docs {
		if !requirementCategoryPathUnder(doc.CategoryPath, path) {
			continue
		}
		doc.CategoryPath = target
		doc.UpdatedAt = now
		doc.UpdatedBy = actor
		if err := saveRequirementDoc(h.repo, doc); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		movedDocs++
	}
	removedCategories := 0
	for _, category := range categories {
		if !requirementCategoryPathUnder(category.Path, path) {
			continue
		}
		if err := h.repo.DB.Exec("DELETE FROM requirement_doc_categories WHERE id = ?", category.ID).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		removedCategories++
	}
	if movedDocs == 0 && removedCategories == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "分类不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "movedDocs": movedDocs, "removedCategories": removedCategories, "targetPath": target})
}

func (h *requirementHandlers) uploadDocImage(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, requirementDocImageLimit+(1<<20))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) || errors.Is(err, multipart.ErrMessageTooLarge) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "图片大小不能超过 10 MB"})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无法读取上传的图片"})
		}
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	docID := strings.TrimSpace(c.Request.FormValue("docId"))
	projectID := strings.TrimSpace(c.Request.FormValue("projectId"))
	if docID != "" {
		doc, found, err := loadRequirementDoc(h.repo, docID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if !found {
			c.JSON(http.StatusNotFound, gin.H{"error": "需求文档不存在"})
			return
		}
		projectID = doc.ProjectID
	}
	if projectID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择项目"})
		return
	}
	if !h.requireProjectWriter(c, projectID) {
		return
	}
	var headers []*multipart.FileHeader
	for _, field := range []string{"file", "image", "images"} {
		headers = append(headers, c.Request.MultipartForm.File[field]...)
	}
	if len(headers) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要上传的图片"})
		return
	}
	header := headers[0]
	if header.Size > requirementDocImageLimit {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "图片大小不能超过 10 MB"})
		return
	}
	file, err := header.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无法打开上传的图片"})
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, requirementDocImageLimit+1))
	_ = file.Close()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取上传图片失败"})
		return
	}
	if len(data) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "不能上传空图片"})
		return
	}
	if len(data) > requirementDocImageLimit {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "图片大小不能超过 10 MB"})
		return
	}
	allowed := map[string]string{
		"image/png": "image/png", "image/jpeg": "image/jpeg", "image/webp": "image/webp", "image/gif": "image/gif",
	}
	mediaType := allowed[strings.ToLower(strings.TrimSpace(http.DetectContentType(data)))]
	if mediaType == "" {
		byExt := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif"}
		ext := strings.ToLower(filepath.Ext(header.Filename))
		if candidate := byExt[ext]; candidate != "" {
			mediaType = candidate
		}
	}
	if mediaType == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "仅支持 PNG、JPEG、WebP、GIF 图片"})
		return
	}
	name := sanitizeAttachmentFilename(header.Filename)
	if name == "" {
		name = "image"
	}
	now := time.Now().UTC()
	actor := requirementActor(h, c)
	id := fmt.Sprintf("reqimg-%d", time.Now().UnixNano())
	if err := saveRequirementDocImage(h.repo, requirementDocImageRecord{
		ID: id, ProjectID: projectID, DocID: docID, Name: name, MediaType: mediaType, Data: data, CreatedBy: actor, CreatedAt: now,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存图片失败：" + err.Error()})
		return
	}
	url := "/api/requirement-doc-images/" + id
	alt := strings.ReplaceAll(name, "]", "")
	c.JSON(http.StatusCreated, requirementDocImage{
		ID: id, ProjectID: projectID, DocID: docID, Name: name, MediaType: mediaType, Size: int64(len(data)),
		URL: url, Markdown: fmt.Sprintf("![%s](%s)", alt, url), CreatedBy: actor, CreatedAt: now,
	})
}

func (h *requirementHandlers) docImage(c *gin.Context) {
	record, found, err := loadRequirementDocImage(h.repo, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "图片不存在"})
		return
	}
	if !h.canReadRequirementDoc(c, record.ProjectID, record.CreatedBy) {
		return
	}
	c.Header("Cache-Control", "private, max-age=86400")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'")
	c.Data(http.StatusOK, record.MediaType, record.Data)
}

func (h *requirementHandlers) publishDoc(c *gin.Context) {
	doc, found, err := loadRequirementDoc(h.repo, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "需求文档不存在"})
		return
	}
	if !h.canWriteRequirementDoc(c, doc.ProjectID, doc.CreatedBy) {
		return
	}
	var body struct {
		Content    *string `json:"content"`
		ChangeNote string  `json:"changeNote"`
	}
	_ = decodeOptional(c, &body)
	if body.Content != nil {
		doc.Content = *body.Content
	}
	if strings.TrimSpace(doc.Content) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "需求文档内容不能为空"})
		return
	}
	versions, _ := loadRequirementVersions(h.repo, doc.ID)
	next := 1
	for _, v := range versions {
		if v.Version >= next {
			next = v.Version + 1
		}
	}
	if doc.Version >= next {
		next = doc.Version + 1
	}
	now := time.Now().UTC()
	version := requirementDocVersion{
		ID:          fmt.Sprintf("reqver-%d", time.Now().UnixNano()),
		DocID:       doc.ID,
		Version:     next,
		Content:     doc.Content,
		ChangeNote:  strings.TrimSpace(body.ChangeNote),
		ContentHash: requirementContentHash(doc.Content),
		CreatedBy:   requirementActor(h, c),
		CreatedAt:   now,
	}
	if err := saveRequirementVersion(h.repo, version); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存版本失败：" + err.Error()})
		return
	}
	doc.Version = next
	doc.Status = "published"
	doc.ChangeNote = version.ChangeNote
	doc.UpdatedAt = now
	doc.UpdatedBy = requirementActor(h, c)
	if err := saveRequirementDoc(h.repo, doc); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新需求文档失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"document": doc, "version": version})
}

func (h *requirementHandlers) versions(c *gin.Context) {
	doc, found, err := loadRequirementDoc(h.repo, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "需求文档不存在"})
		return
	}
	if !h.canReadRequirementDoc(c, doc.ProjectID, doc.CreatedBy) {
		return
	}
	versions, err := loadRequirementVersions(h.repo, doc.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"versions": versions})
}

func (h *requirementHandlers) restoreVersion(c *gin.Context) {
	doc, found, err := loadRequirementDoc(h.repo, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "需求文档不存在"})
		return
	}
	if !h.canWriteRequirementDoc(c, doc.ProjectID, doc.CreatedBy) {
		return
	}
	var body struct {
		Version int `json:"version"`
	}
	if !decode(c, &body) {
		return
	}
	source, err := loadRequirementVersion(h.repo, doc.ID, body.Version)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	versions, _ := loadRequirementVersions(h.repo, doc.ID)
	next := 1
	for _, v := range versions {
		if v.Version >= next {
			next = v.Version + 1
		}
	}
	if doc.Version >= next {
		next = doc.Version + 1
	}
	now := time.Now().UTC()
	version := requirementDocVersion{
		ID:          fmt.Sprintf("reqver-%d", time.Now().UnixNano()),
		DocID:       doc.ID,
		Version:     next,
		Content:     source.Content,
		ChangeNote:  fmt.Sprintf("回滚自 v%d", source.Version),
		ContentHash: requirementContentHash(source.Content),
		CreatedBy:   requirementActor(h, c),
		CreatedAt:   now,
	}
	if err := saveRequirementVersion(h.repo, version); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	doc.Content = source.Content
	doc.Version = next
	doc.Status = "published"
	doc.ChangeNote = version.ChangeNote
	doc.UpdatedAt = now
	doc.UpdatedBy = requirementActor(h, c)
	if err := saveRequirementDoc(h.repo, doc); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"document": doc, "version": version})
}

func (h *requirementHandlers) iterations(c *gin.Context) {
	projectID := strings.TrimSpace(c.Query("projectId"))
	if projectID != "" && !h.requireProjectReader(c, projectID) {
		return
	}
	items, err := loadRequirementIterations(h.repo, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取本期需求失败：" + err.Error()})
		return
	}
	if projectID == "" {
		allowed := map[string]bool{}
		for _, project := range h.filterVisibleProjects(c.Request, h.repo.Projects()) {
			allowed[project.ID] = true
		}
		visible := make([]requirementIteration, 0, len(items))
		for _, item := range items {
			if allowed[item.ProjectID] {
				visible = append(visible, item)
			}
		}
		items = visible
	}
	// Refresh display metadata from the referenced document versions and skip missing docs.
	for i := range items {
		kept := make([]requirementIterationItem, 0, len(items[i].Items))
		for _, item := range items[i].Items {
			doc, ok, _ := loadRequirementDoc(h.repo, item.DocID)
			if !ok {
				continue
			}
			item.DocTitle = doc.Title
			item.CategoryPath = doc.CategoryPath
			if item.Version == 0 {
				item.Version = doc.Version
			}
			kept = append(kept, item)
		}
		items[i].Items = kept
	}
	c.JSON(http.StatusOK, gin.H{"iterations": items})
}

func (h *requirementHandlers) saveIteration(c *gin.Context) {
	var body requirementIteration
	if !decode(c, &body) {
		return
	}
	body.ID = strings.TrimSpace(body.ID)
	body.ProjectID = strings.TrimSpace(body.ProjectID)
	body.Name = strings.TrimSpace(body.Name)
	body.Period = strings.TrimSpace(body.Period)
	body.Status = strings.ToLower(strings.TrimSpace(body.Status))
	if body.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写本期需求名称"})
		return
	}
	existing, found, err := loadRequirementIteration(h.repo, body.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if found {
		if !h.canWriteRequirementDoc(c, existing.ProjectID, existing.CreatedBy) {
			return
		}
		body.ProjectID = existing.ProjectID
		body.CreatedAt = existing.CreatedAt
		body.CreatedBy = existing.CreatedBy
	} else {
		if body.ProjectID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请选择项目"})
			return
		}
		if !h.requireProjectWriter(c, body.ProjectID) {
			return
		}
		if body.ID == "" {
			body.ID = fmt.Sprintf("reqiter-%d", time.Now().UnixNano())
		}
		body.CreatedAt = time.Now().UTC()
		body.CreatedBy = requirementActor(h, c)
	}
	if body.Status == "" {
		body.Status = "active"
	}
	seen := map[string]bool{}
	normalized := make([]requirementIterationItem, 0, len(body.Items))
	for _, item := range body.Items {
		item.DocID = strings.TrimSpace(item.DocID)
		if item.DocID == "" || seen[item.DocID] {
			continue
		}
		doc, ok, _ := loadRequirementDoc(h.repo, item.DocID)
		if !ok || doc.ProjectID != body.ProjectID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "本期需求引用了不存在或不属于当前项目的需求文档"})
			return
		}
		if item.Version <= 0 {
			item.Version = doc.Version
		}
		if item.Version <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("需求文档「%s」尚未发布版本，请先发布后再加入本期需求", doc.Title)})
			return
		}
		if _, err := loadRequirementVersion(h.repo, doc.ID, item.Version); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("需求文档「%s」的版本 v%d 不存在", doc.Title, item.Version)})
			return
		}
		item.DocTitle = doc.Title
		item.CategoryPath = doc.CategoryPath
		seen[item.DocID] = true
		normalized = append(normalized, item)
	}
	body.Items = normalized
	body.ScopeNotes = strings.TrimSpace(body.ScopeNotes)
	body.Acceptance = strings.TrimSpace(body.Acceptance)
	body.UpdatedAt = time.Now().UTC()
	body.UpdatedBy = requirementActor(h, c)
	if err := saveRequirementIteration(h.repo, body); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存本期需求失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, body)
}

func (h *requirementHandlers) deleteIteration(c *gin.Context) {
	item, found, err := loadRequirementIteration(h.repo, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "本期需求不存在"})
		return
	}
	if !h.requireProjectWriter(c, item.ProjectID) {
		return
	}
	for _, issue := range h.repo.ProjectIssues(item.ProjectID) {
		if strings.TrimSpace(issue.RequirementIterationID) == item.ID &&
			!strings.EqualFold(strings.TrimSpace(issue.Status), "cancelled") &&
			!strings.EqualFold(strings.TrimSpace(issue.Status), "closed") {
			c.JSON(http.StatusConflict, gin.H{"error": "该本期需求已被需求「" + issue.Title + "」引用，不能删除"})
			return
		}
	}
	if err := ensureRequirementTables(h.repo); err == nil {
		_ = h.repo.DB.Exec("DELETE FROM requirement_iterations WHERE id = ?", item.ID).Error
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// requirementSnapshotForIssue builds the immutable requirement snapshot for a
// run from the selected current iteration or a single document version.
func requirementSnapshotForIssue(st *repo.Store, issue domain.Issue) (*domain.RunRequirementSnapshot, error) {
	if st == nil {
		return nil, nil
	}
	var snap *domain.RunRequirementSnapshot
	var b strings.Builder
	if id := strings.TrimSpace(issue.RequirementIterationID); id != "" {
		iteration, ok, err := loadRequirementIteration(st, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("本期需求 %s 不存在", id)
		}
		if iteration.ProjectID != issue.ProjectID {
			return nil, fmt.Errorf("本期需求不属于当前项目")
		}
		snap = &domain.RunRequirementSnapshot{
			Title: iteration.Name, Period: iteration.Period,
			ScopeNotes: iteration.ScopeNotes, Acceptance: iteration.Acceptance,
		}
		fmt.Fprintf(&b, "## 本期需求：%s", iteration.Name)
		if iteration.Period != "" {
			fmt.Fprintf(&b, "（%s）", iteration.Period)
		}
		b.WriteString("\n")
		if iteration.ScopeNotes != "" {
			fmt.Fprintf(&b, "\n本期范围说明：\n%s\n", iteration.ScopeNotes)
		}
		if iteration.Acceptance != "" {
			fmt.Fprintf(&b, "\n本期验收标准：\n%s\n", iteration.Acceptance)
		}
		for _, item := range iteration.Items {
			doc, found, err := loadRequirementDoc(st, item.DocID)
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, fmt.Errorf("需求文档 %s 不存在", item.DocID)
			}
			version := item.Version
			if version <= 0 {
				version = doc.Version
			}
			if version <= 0 {
				return nil, fmt.Errorf("需求文档「%s」尚未发布版本", doc.Title)
			}
			ver, err := loadRequirementVersion(st, doc.ID, version)
			if err != nil {
				return nil, fmt.Errorf("需求文档「%s」版本 v%d 不存在", doc.Title, version)
			}
			snap.Documents = append(snap.Documents, domain.RequirementDocSnapshot{
				DocID: doc.ID, CategoryPath: doc.CategoryPath, Title: doc.Title,
				Version: ver.Version, ContentHash: ver.ContentHash,
			})
			fmt.Fprintf(&b, "\n### 需求文档：%s / %s（v%d，sha256:%s）\n\n%s\n", doc.CategoryPath, doc.Title, ver.Version, requirementShortHash(ver.ContentHash), ver.Content)
		}
		snap.Markdown = strings.TrimSpace(b.String())
		return snap, nil
	}
	if docID := strings.TrimSpace(issue.RequirementDocID); docID != "" {
		doc, found, err := loadRequirementDoc(st, docID)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("需求文档 %s 不存在", docID)
		}
		if doc.ProjectID != issue.ProjectID {
			return nil, fmt.Errorf("需求文档不属于当前项目")
		}
		version := issue.RequirementVersion
		if version <= 0 {
			version = doc.Version
		}
		if version <= 0 {
			return nil, fmt.Errorf("需求文档「%s」尚未发布版本", doc.Title)
		}
		ver, err := loadRequirementVersion(st, doc.ID, version)
		if err != nil {
			return nil, fmt.Errorf("需求文档「%s」版本 v%d 不存在", doc.Title, version)
		}
		snap = &domain.RunRequirementSnapshot{
			Title: doc.Title,
			Documents: []domain.RequirementDocSnapshot{{
				DocID: doc.ID, CategoryPath: doc.CategoryPath, Title: doc.Title,
				Version: ver.Version, ContentHash: ver.ContentHash,
			}},
		}
		fmt.Fprintf(&b, "### 需求文档：%s / %s（v%d，sha256:%s）\n\n%s\n", doc.CategoryPath, doc.Title, ver.Version, requirementShortHash(ver.ContentHash), ver.Content)
		snap.Markdown = strings.TrimSpace(b.String())
		return snap, nil
	}
	return nil, nil
}

func requirementVersionLabel(snap *domain.RunRequirementSnapshot) string {
	if snap == nil || len(snap.Documents) == 0 {
		return ""
	}
	parts := make([]string, 0, len(snap.Documents))
	for _, doc := range snap.Documents {
		label := doc.Title
		if strings.TrimSpace(label) == "" {
			label = doc.DocID
		}
		if doc.Version > 0 {
			label += fmt.Sprintf(" v%d", doc.Version)
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, "、")
}

func requirementPromptSummary(snap *domain.RunRequirementSnapshot, lang locale.Language) string {
	if snap == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(lang.Text(
		"以下是本次实现必须遵守的需求快照摘要。完整需求文档已写入工作区文件 "+domain.RequirementInputRelPath+"，开始修改前必须先读取该文件并逐条对照实现与验收标准；若实现与文档冲突，请指出冲突而不是擅自改需求：",
		"The following summarizes the requirement snapshot that governs this run. The full requirement document is written to "+domain.RequirementInputRelPath+" in the workspace; read it before editing and implement item by item against its acceptance criteria. If code conflicts with the document, report the conflict instead of changing the requirement:",
	))
	if snap.Title != "" {
		fmt.Fprintf(&b, "\n- 需求：%s", snap.Title)
		if snap.Period != "" {
			fmt.Fprintf(&b, "（%s）", snap.Period)
		}
	}
	if snap.ScopeNotes != "" {
		fmt.Fprintf(&b, "\n- 本期范围说明：%s", snap.ScopeNotes)
	}
	if snap.Acceptance != "" {
		fmt.Fprintf(&b, "\n- 本期验收标准：%s", snap.Acceptance)
	}
	if len(snap.Documents) > 0 {
		b.WriteString(lang.Text("\n- 冻结文档版本：", "\n- Frozen document versions:"))
		for _, doc := range snap.Documents {
			fmt.Fprintf(&b, "\n  - %s / %s v%d (sha256:%s)", doc.CategoryPath, doc.Title, doc.Version, requirementShortHash(doc.ContentHash))
		}
	}
	fmt.Fprintf(&b, "\n- 完整需求文件：%s", domain.RequirementInputRelPath)
	return b.String()
}

// requirementContextForIssue returns the full requirement context including
// the Markdown document body (used by tests and callers that need the full text).
func requirementContextForIssue(st *repo.Store, issue domain.Issue, lang locale.Language) (string, error) {
	snap, err := requirementSnapshotForIssue(st, issue)
	if err != nil || snap == nil {
		return "", err
	}
	header := lang.Text(
		"以下为本次实现必须遵守的需求文档（权威依据，逐条对照实现并满足验收标准；若实现与文档冲突，请指出冲突而不是擅自改需求）：",
		"The following requirement documents are authoritative for this run. Implement against them item by item and satisfy their acceptance criteria; if the code conflicts with a document, report the conflict instead of changing the requirement:",
	)
	return header + "\n\n" + snap.Markdown, nil
}
