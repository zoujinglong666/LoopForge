package domain

import "time"

const (
	ReviewCommentOpen      = "open"
	ReviewCommentReworking = "reworking"
	ReviewCommentResolved  = "resolved"
	ReviewCommentDismissed = "dismissed"
)

// ReviewComment is a structured code-review item attached to a run. Comments
// created by rejecting a human gate stay in "reworking" until the reviewer
// confirms them resolved or dismisses them on the review node.
type ReviewComment struct {
	ID             string    `json:"id"`
	RunID          string    `json:"runId"`
	ReviewNodeID   string    `json:"reviewNodeId,omitempty"`
	TargetNodeID   string    `json:"targetNodeId,omitempty"`
	File           string    `json:"file"`
	Side           string    `json:"side,omitempty"`
	StartLine      int       `json:"startLine"`
	EndLine        int       `json:"endLine"`
	AnchorLine     int       `json:"anchorLine,omitempty"`
	AnchorSide     string    `json:"anchorSide,omitempty"`
	Code           string    `json:"code,omitempty"`
	Text           string    `json:"text"`
	Status         string    `json:"status"`
	ReworkRound    int       `json:"reworkRound,omitempty"`
	CreatedBy      int64     `json:"createdBy,omitempty"`
	CreatedByName  string    `json:"createdByName,omitempty"`
	ResolvedBy     int64     `json:"resolvedBy,omitempty"`
	ResolvedByName string    `json:"resolvedByName,omitempty"`
	ResolvedAt     time.Time `json:"resolvedAt,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// ReviewCommentInput is submitted with a reject decision or added directly.
type ReviewCommentInput struct {
	File       string `json:"file"`
	Side       string `json:"side,omitempty"`
	StartLine  int    `json:"startLine"`
	EndLine    int    `json:"endLine"`
	AnchorLine int    `json:"anchorLine,omitempty"`
	AnchorSide string `json:"anchorSide,omitempty"`
	Code       string `json:"code,omitempty"`
	Text       string `json:"text"`
}
