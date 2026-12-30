package repo

import (
	"encoding/json"
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm/clause"
)

type browserQARow struct {
	ID          string     `gorm:"column:id;primaryKey;size:128"`
	RunID       string     `gorm:"column:run_id;index:idx_run_browser_qa_run_node;size:64"`
	NodeID      string     `gorm:"column:node_id;index:idx_run_browser_qa_run_node;size:128"`
	ProjectID   string     `gorm:"column:project_id;index:idx_run_browser_qa_project;size:64"`
	IssueID     string     `gorm:"column:issue_id;index:idx_run_browser_qa_issue;size:64"`
	Attempt     int        `gorm:"column:attempt"`
	ReworkCount int        `gorm:"column:rework_count"`
	Status      string     `gorm:"column:status;index:idx_run_browser_qa_status;size:32"`
	Payload     []byte     `gorm:"column:payload;type:longtext"`
	Created     *time.Time `gorm:"column:created_at"`
	Updated     *time.Time `gorm:"column:updated_at"`
}

func (browserQARow) TableName() string { return "run_browser_qa" }

func browserQAFromRow(row browserQARow) domain.BrowserQAReport {
	var report domain.BrowserQAReport
	_ = json.Unmarshal(row.Payload, &report)
	if report.ID == "" {
		report.ID = row.ID
	}
	if report.RunID == "" {
		report.RunID = row.RunID
	}
	if report.NodeID == "" {
		report.NodeID = row.NodeID
	}
	if report.ProjectID == "" {
		report.ProjectID = row.ProjectID
	}
	if report.IssueID == "" {
		report.IssueID = row.IssueID
	}
	if report.Status == "" {
		report.Status = row.Status
	}
	if report.StartedAt.IsZero() && row.Created != nil {
		report.StartedAt = *row.Created
	}
	return report
}

func (r *RunsRepo) PutBrowserQAReport(report domain.BrowserQAReport) error {
	report.ID = strings.TrimSpace(report.ID)
	if report.ID == "" {
		return nil
	}
	payload, err := json.Marshal(report)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	created := report.StartedAt.UTC()
	if created.IsZero() {
		created = now
	}
	row := browserQARow{
		ID: report.ID, RunID: report.RunID, NodeID: report.NodeID,
		ProjectID: report.ProjectID, IssueID: report.IssueID,
		Attempt: report.Attempt, ReworkCount: report.ReworkCount,
		Status: report.Status, Payload: payload, Created: &created, Updated: &now,
	}
	return r.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "payload", "updated_at"}),
	}).Create(&row).Error
}

func (r *RunsRepo) BrowserQAReport(id string) (domain.BrowserQAReport, bool) {
	var row browserQARow
	if err := r.DB.Where("id = ?", strings.TrimSpace(id)).Take(&row).Error; err != nil {
		return domain.BrowserQAReport{}, false
	}
	return browserQAFromRow(row), true
}

func (r *RunsRepo) BrowserQAReportsForRunNode(runID, nodeID string) []domain.BrowserQAReport {
	var rows []browserQARow
	q := r.DB.Where("run_id = ?", strings.TrimSpace(runID))
	if strings.TrimSpace(nodeID) != "" {
		q = q.Where("node_id = ?", strings.TrimSpace(nodeID))
	}
	if err := q.Order("created_at desc").Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]domain.BrowserQAReport, 0, len(rows))
	for _, row := range rows {
		out = append(out, browserQAFromRow(row))
	}
	return out
}

// BrowserQABaseline returns the newest completed QA report for visual
// regression comparison, preferring the same issue and then the same project.
func (r *RunsRepo) BrowserQABaseline(projectID, issueID, excludeID string) (domain.BrowserQAReport, bool) {
	excludeID = strings.TrimSpace(excludeID)
	query := func(column, value string) (domain.BrowserQAReport, bool) {
		if strings.TrimSpace(value) == "" {
			return domain.BrowserQAReport{}, false
		}
		var row browserQARow
		q := r.DB.Where(column+" = ? AND status IN ?", strings.TrimSpace(value), []string{domain.BrowserQAPassed, domain.BrowserQAFailed})
		if excludeID != "" {
			q = q.Where("id <> ?", excludeID)
		}
		if err := q.Order("created_at desc").Take(&row).Error; err != nil {
			return domain.BrowserQAReport{}, false
		}
		return browserQAFromRow(row), true
	}
	if report, ok := query("issue_id", issueID); ok {
		return report, true
	}
	return query("project_id", projectID)
}
