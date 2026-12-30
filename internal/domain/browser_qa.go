package domain

import "time"

const (
	BrowserQAPending     = "pending"
	BrowserQARunning     = "running"
	BrowserQAPassed      = "passed"
	BrowserQAFailed      = "failed"
	BrowserQAUnavailable = "unavailable"

	BrowserQACheckPassed  = "passed"
	BrowserQACheckFailed  = "failed"
	BrowserQACheckWarning = "warning"
	BrowserQACheckSkipped = "skipped"
)

type BrowserQACheck struct {
	ID     string `json:"id"`
	Group  string `json:"group"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type BrowserQAScreenshot struct {
	Name          string  `json:"name"`
	Label         string  `json:"label"`
	Viewport      string  `json:"viewport"`
	Route         string  `json:"route,omitempty"`
	ScreenshotKey string  `json:"screenshotKey"`
	BaselineKey   string  `json:"baselineKey,omitempty"`
	DiffPercent   float64 `json:"diffPercent,omitempty"`
	VisualStatus  string  `json:"visualStatus,omitempty"` // baseline, passed, failed
}

type BrowserQAStep struct {
	At            time.Time `json:"at"`
	Phase         string    `json:"phase"`
	Action        string    `json:"action"`
	Detail        string    `json:"detail,omitempty"`
	Status        string    `json:"status,omitempty"`
	ScreenshotKey string    `json:"screenshotKey,omitempty"`
	DurationMs    int64     `json:"durationMs,omitempty"`
}

type BrowserQAReport struct {
	ID             string                `json:"id"`
	RunID          string                `json:"runId"`
	NodeID         string                `json:"nodeId"`
	ProjectID      string                `json:"projectId,omitempty"`
	IssueID        string                `json:"issueId,omitempty"`
	Attempt        int                   `json:"attempt"`
	ReworkCount    int                   `json:"reworkCount"`
	Status         string                `json:"status"`
	StartedAt      time.Time             `json:"startedAt"`
	FinishedAt     time.Time             `json:"finishedAt,omitzero"`
	DurationMs     int64                 `json:"durationMs,omitempty"`
	BrowserVersion string                `json:"browserVersion,omitempty"`
	Checks         []BrowserQACheck      `json:"checks"`
	Screenshots    []BrowserQAScreenshot `json:"screenshots"`
	Steps          []BrowserQAStep       `json:"steps"`
	FailedRequests []string              `json:"failedRequests,omitempty"`
	ConsoleErrors  []string              `json:"consoleErrors,omitempty"`
	ErrorText      string                `json:"errorText,omitempty"`
}
