package repo

import (
	"fmt"
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

type reviewCommentRow struct {
	ID             string     `gorm:"column:id;primaryKey;size:64"`
	RunID          string     `gorm:"column:run_id;index:idx_run_review_comments_run;size:64"`
	ReviewNodeID   string     `gorm:"column:review_node_id;size:128"`
	TargetNodeID   string     `gorm:"column:target_node_id;size:128"`
	File           string     `gorm:"column:file;size:1024"`
	Side           string     `gorm:"column:side;size:16"`
	StartLine      int        `gorm:"column:start_line"`
	EndLine        int        `gorm:"column:end_line"`
	AnchorLine     int        `gorm:"column:anchor_line"`
	AnchorSide     string     `gorm:"column:anchor_side;size:16"`
	Code           string     `gorm:"column:code;type:text"`
	Text           string     `gorm:"column:text;type:text"`
	Status         string     `gorm:"column:status;index:idx_run_review_comments_status;size:32"`
	ReworkRound    int        `gorm:"column:rework_round"`
	CreatedBy      int64      `gorm:"column:created_by"`
	CreatedByName  string     `gorm:"column:created_by_name;size:255"`
	ResolvedBy     int64      `gorm:"column:resolved_by"`
	ResolvedByName string     `gorm:"column:resolved_by_name;size:255"`
	ResolvedAt     *time.Time `gorm:"column:resolved_at"`
	Created        *time.Time `gorm:"column:created_at;index:idx_run_review_comments_created;size:3"`
	Updated        *time.Time `gorm:"column:updated_at"`
}

func (reviewCommentRow) TableName() string { return "run_review_comments" }

func reviewCommentFromRow(row reviewCommentRow) domain.ReviewComment {
	c := domain.ReviewComment{
		ID: row.ID, RunID: row.RunID, ReviewNodeID: row.ReviewNodeID, TargetNodeID: row.TargetNodeID,
		File: row.File, Side: row.Side, StartLine: row.StartLine, EndLine: row.EndLine,
		AnchorLine: row.AnchorLine, AnchorSide: row.AnchorSide, Code: row.Code, Text: row.Text,
		Status: row.Status, ReworkRound: row.ReworkRound,
		CreatedBy: row.CreatedBy, CreatedByName: row.CreatedByName,
		ResolvedBy: row.ResolvedBy, ResolvedByName: row.ResolvedByName,
	}
	if row.ResolvedAt != nil {
		c.ResolvedAt = *row.ResolvedAt
	}
	if row.Created != nil {
		c.CreatedAt = *row.Created
	}
	if row.Updated != nil {
		c.UpdatedAt = *row.Updated
	}
	return c
}

func normalizeReviewCommentInput(input domain.ReviewCommentInput) (domain.ReviewCommentInput, error) {
	input.File = strings.TrimSpace(strings.ReplaceAll(input.File, "\\", "/"))
	input.Text = strings.TrimSpace(input.Text)
	input.Side = strings.ToLower(strings.TrimSpace(input.Side))
	if input.Side != "old" && input.Side != "new" {
		input.Side = "new"
	}
	input.AnchorSide = strings.ToLower(strings.TrimSpace(input.AnchorSide))
	if input.AnchorSide != "old" && input.AnchorSide != "new" {
		input.AnchorSide = input.Side
	}
	if input.StartLine <= 0 {
		input.StartLine = input.AnchorLine
	}
	if input.EndLine <= 0 {
		input.EndLine = input.StartLine
	}
	if input.AnchorLine <= 0 {
		input.AnchorLine = input.EndLine
	}
	if input.StartLine > input.EndLine {
		input.StartLine, input.EndLine = input.EndLine, input.StartLine
	}
	if input.File == "" || len(input.File) > 1024 {
		return input, fmt.Errorf("review comment file is required")
	}
	if input.Text == "" || len(input.Text) > 4000 {
		return input, fmt.Errorf("review comment text is required and must be under 4000 characters")
	}
	if len(input.Code) > 8000 {
		input.Code = input.Code[:8000]
	}
	return input, nil
}

func (r *RunsRepo) CreateReviewComments(runID, reviewNodeID, targetNodeID string, reworkRound int, inputs []domain.ReviewCommentInput, actorID int64, actorName string) ([]domain.ReviewComment, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	now := time.Now().UTC()
	rows := make([]reviewCommentRow, 0, len(inputs))
	for i, input := range inputs {
		normalized, err := normalizeReviewCommentInput(input)
		if err != nil {
			return nil, err
		}
		rows = append(rows, reviewCommentRow{
			ID:            fmt.Sprintf("review-%d-%d", now.UnixNano(), i),
			RunID:         runID,
			ReviewNodeID:  strings.TrimSpace(reviewNodeID),
			TargetNodeID:  strings.TrimSpace(targetNodeID),
			File:          normalized.File,
			Side:          normalized.Side,
			StartLine:     normalized.StartLine,
			EndLine:       normalized.EndLine,
			AnchorLine:    normalized.AnchorLine,
			AnchorSide:    normalized.AnchorSide,
			Code:          normalized.Code,
			Text:          normalized.Text,
			Status:        domain.ReviewCommentReworking,
			ReworkRound:   reworkRound,
			CreatedBy:     actorID,
			CreatedByName: actorName,
			Created:       &now,
			Updated:       &now,
		})
	}
	if err := r.DB.Create(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.ReviewComment, 0, len(rows))
	for _, row := range rows {
		out = append(out, reviewCommentFromRow(row))
	}
	return out, nil
}

func (r *RunsRepo) ReviewComments(runID string) []domain.ReviewComment {
	var rows []reviewCommentRow
	if err := r.DB.Where("run_id = ?", runID).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]domain.ReviewComment, 0, len(rows))
	for _, row := range rows {
		out = append(out, reviewCommentFromRow(row))
	}
	return out
}

func (r *RunsRepo) UnresolvedReviewCommentsForNode(runID, reviewNodeID string) []domain.ReviewComment {
	var rows []reviewCommentRow
	query := r.DB.Where("run_id = ? AND status = ?", runID, domain.ReviewCommentReworking)
	if node := strings.TrimSpace(reviewNodeID); node != "" {
		query = query.Where("review_node_id = ?", node)
	}
	if err := query.Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]domain.ReviewComment, 0, len(rows))
	for _, row := range rows {
		out = append(out, reviewCommentFromRow(row))
	}
	return out
}

func (r *RunsRepo) UpdateReviewCommentStatus(runID, id, status string, actorID int64, actorName string) (domain.ReviewComment, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	switch status {
	case domain.ReviewCommentReworking, domain.ReviewCommentResolved, domain.ReviewCommentDismissed:
	default:
		return domain.ReviewComment{}, fmt.Errorf("invalid review comment status")
	}
	var row reviewCommentRow
	if err := r.DB.Where("id = ? AND run_id = ?", id, runID).Take(&row).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return domain.ReviewComment{}, fmt.Errorf("review comment not found")
		}
		return domain.ReviewComment{}, err
	}
	now := time.Now().UTC()
	updates := map[string]any{
		"status":     status,
		"updated_at": now,
	}
	if status == domain.ReviewCommentResolved || status == domain.ReviewCommentDismissed {
		updates["resolved_by"] = actorID
		updates["resolved_by_name"] = actorName
		updates["resolved_at"] = now
	} else {
		updates["resolved_by"] = int64(0)
		updates["resolved_by_name"] = ""
		updates["resolved_at"] = nil
	}
	if err := r.DB.Model(&reviewCommentRow{}).Where("id = ? AND run_id = ?", id, runID).Updates(updates).Error; err != nil {
		return domain.ReviewComment{}, err
	}
	if err := r.DB.Where("id = ? AND run_id = ?", id, runID).Take(&row).Error; err != nil {
		return domain.ReviewComment{}, err
	}
	return reviewCommentFromRow(row), nil
}
